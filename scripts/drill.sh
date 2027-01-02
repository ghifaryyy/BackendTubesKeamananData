#!/bin/sh
# TASK B3 — disaster drill.  Run with:  make drill
set -eu

# Mengambil konfigurasi database dari .env jika belum tersedia.
if [ -z "${DB_USER:-}" ] && [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi

BACKUP_DIR="${BACKUP_DIR:-backups}"
BACKUP_DIR="${BACKUP_DIR%/}"
FAILS=0
CORRUPT=""

# Fungsi untuk mencatat hasil pemeriksaan dan menghitung kegagalan.
pass() { echo "PASS  $1"; }
fail() { echo "FAIL  $1"; FAILS=$((FAILS + 1)); }

# Mengambil waktu modifikasi file dan menjalankan query SQL.
mtime() { stat -c '%Y' "$1" 2>/dev/null || stat -f '%m' "$1" 2>/dev/null; }
sql() { docker compose exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -t -A -c "$1"' sh "$1"; }

# Pastikan salinan backup rusak selalu terhapus bila skrip terhenti di tengah jalan.
cleanup() {
  if [ -n "$CORRUPT" ]; then
    rm -f "$CORRUPT" "${CORRUPT}.sha256"
  fi
}
trap cleanup EXIT INT TERM

# Mengambil target RPO dan RTO dari konfigurasi kebijakan.
RPO_HOURS="$(go run ./cmd/policy rpo_hours | tr -d '[:space:]')"
RPO_SEC=$((RPO_HOURS * 3600))
RTO_MINUTES="$(go run ./cmd/policy rto_minutes | tr -d '[:space:]')"
RTO_SEC=$((RTO_MINUTES * 60))

# 1. Cek RPO: bandingkan usia backup terbaru di BACKUP_DIR terhadap rpo_hours.
EXISTING="$(ls -1t "$BACKUP_DIR"/backup_*.sql.gz 2>/dev/null | head -n 1 || true)"
AGE_TEXT="N/A"
if [ -n "$EXISTING" ] && [ -f "$EXISTING" ]; then
  NOW="$(date +%s)"
  FILE_MTIME="$(mtime "$EXISTING")"
  AGE_SEC=$((NOW - FILE_MTIME))
  AGE_TEXT="${AGE_SEC}s / ${RPO_SEC}s (${RPO_HOURS}h)"
  if [ "$AGE_SEC" -le "$RPO_SEC" ]; then
    pass "1. RPO check: newest backup ($EXISTING) age ${AGE_SEC}s <= ${RPO_SEC}s (${RPO_HOURS}h)"
  else
    fail "1. RPO check: newest backup ($EXISTING) age ${AGE_SEC}s > ${RPO_SEC}s (${RPO_HOURS}h)"
  fi
else
  fail "1. RPO check: no existing backup found in $BACKUP_DIR"
fi

# 2. Membuat backup baru dan mencatat jumlah data sebelum simulasi.
if sh scripts/backup.sh >/dev/null; then
  FRESH="$(ls -1t "$BACKUP_DIR"/backup_*.sql.gz 2>/dev/null | head -n 1 || true)"
  P_BEFORE="$(sql 'SELECT COUNT(*) FROM participants' | tr -d '[:space:]')"
  U_BEFORE="$(sql 'SELECT COUNT(*) FROM users' | tr -d '[:space:]')"
  pass "2. Fresh backup ($FRESH): participants=$P_BEFORE, users=$U_BEFORE"
else
  fail "2. Fresh backup failed"
  exit 1
fi

# 3. Simulasi bencana: hapus seluruh isi schema public.
if sql 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;' >/dev/null; then
  pass "3. Disaster simulated: dropped and recreated public schema"
else
  fail "3. Failed to wipe public schema"
  exit 1
fi

# 4. Catat waktu mulai, restore backup terbaru, lalu catat waktu selesai.
START="$(date +%s)"
if [ -n "$FRESH" ] && sh scripts/restore.sh "$FRESH" >/dev/null; then
  END="$(date +%s)"
  ELAPSED=$((END - START))
  pass "4. Restore completed in ${ELAPSED}s ($FRESH)"
else
  END="$(date +%s)"
  ELAPSED=$((END - START))
  fail "4. Restore failed after ${ELAPSED}s"
fi

# 5. Membandingkan jumlah data sebelum dan sesudah restore.
P_AFTER="$(sql 'SELECT COUNT(*) FROM participants' | tr -d '[:space:]' || echo "ERR")"
U_AFTER="$(sql 'SELECT COUNT(*) FROM users' | tr -d '[:space:]' || echo "ERR")"
if [ "$P_BEFORE" = "$P_AFTER" ] && [ "$U_BEFORE" = "$U_AFTER" ]; then
  pass "5. Row counts restored: participants=$P_AFTER, users=$U_AFTER"
else
  fail "5. Row count mismatch: before=($P_BEFORE/$U_BEFORE), after=($P_AFTER/$U_AFTER)"
fi

# 6. Bandingkan durasi restore terhadap RTO (rto_minutes).
if [ "$ELAPSED" -le "$RTO_SEC" ]; then
  pass "6. RTO check: elapsed ${ELAPSED}s <= ${RTO_SEC}s (${RTO_MINUTES}m)"
else
  fail "6. RTO check: elapsed ${ELAPSED}s > ${RTO_SEC}s (${RTO_MINUTES}m)"
fi

# 7. Uji penolakan backup rusak oleh restore.sh dan pastikan data tidak berubah.
CORRUPT="$BACKUP_DIR/backup_corrupt_drill.sql.gz"
HALF_BYTES=$(( $(wc -c < "$FRESH" | tr -d '[:space:]') / 2 ))
head -c "$HALF_BYTES" "$FRESH" > "$CORRUPT"
cp "${FRESH}.sha256" "${CORRUPT}.sha256"

CORRUPT_STATUS="ACCEPTED (FAIL)"
if sh scripts/restore.sh "$CORRUPT" >/dev/null 2>&1; then
  fail "7. Corrupted backup was accepted by restore.sh"
else
  P_CHECK="$(sql 'SELECT COUNT(*) FROM participants' | tr -d '[:space:]' || echo "ERR")"
  U_CHECK="$(sql 'SELECT COUNT(*) FROM users' | tr -d '[:space:]' || echo "ERR")"
  if [ "$P_CHECK" = "$P_AFTER" ] && [ "$U_CHECK" = "$U_AFTER" ]; then
    CORRUPT_STATUS="REFUSED (data intact)"
    pass "7. Corrupted backup refused; data intact (participants=$P_CHECK, users=$U_CHECK)"
  else
    CORRUPT_STATUS="REFUSED (data changed!)"
    fail "7. Corrupted backup altered database"
  fi
fi

# Menghapus file backup rusak setelah pengujian selesai.
rm -f "$CORRUPT" "${CORRUPT}.sha256"
CORRUPT=""

# Ringkasan akhir
echo
echo "=== Drill Summary ==="
echo "Date              : $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "Backup file       : $FRESH"
echo "Rows before       : participants=$P_BEFORE, users=$U_BEFORE"
echo "Rows after        : participants=$P_AFTER, users=$U_AFTER"
echo "Restore time / RTO: ${ELAPSED}s / ${RTO_SEC}s (${RTO_MINUTES}m)"
echo "Backup age / RPO  : $AGE_TEXT"
echo "Corrupted backup  : $CORRUPT_STATUS"

# Menentukan hasil akhir berdasarkan jumlah pemeriksaan yang gagal.
if [ "$FAILS" -gt 0 ]; then
  echo "Result            : FAIL ($FAILS check(s) failed)"
  exit 1
fi
echo "Result            : PASS"
