#!/bin/sh
# TASK B3 — disaster drill.  Run with:  make drill
set -eu

# Muat .env jika skrip dijalankan langsung tanpa Makefile.
if [ -z "${DB_USER:-}" ] && [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi

BACKUP_DIR="${BACKUP_DIR:-backups}"
BACKUP_DIR="${BACKUP_DIR%/}"

RPO_H="$(go run ./cmd/policy rpo_hours)"
RTO_M="$(go run ./cmd/policy rto_minutes)"
RPO_SEC=$((RPO_H * 3600))
RTO_SEC=$((RTO_M * 60))

FAILS=0
BAD=""
pass() { echo "PASS  $1"; }
fail() { echo "FAIL  $1"; FAILS=$((FAILS + 1)); }
mtime() { stat -c '%Y' "$1" 2>/dev/null || stat -f '%m' "$1" 2>/dev/null; }
sql() { docker compose exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -t -A -c "$1"' sh "$1"; }

# Pastikan salinan backup rusak selalu terhapus bila skrip terhenti di tengah jalan.
cleanup() {
  if [ -n "$BAD" ]; then
    rm -f "$BAD" "${BAD}.sha256"
  fi
}
trap cleanup EXIT INT TERM

# 1. Cek RPO: bandingkan usia backup terbaru di BACKUP_DIR terhadap rpo_hours.
EXISTING_BACKUP="$(ls -1t "$BACKUP_DIR"/backup_*.sql.gz 2>/dev/null | head -n 1 || true)"
BACKUP_AGE_DISPLAY="none"
if [ -n "$EXISTING_BACKUP" ] && [ -f "$EXISTING_BACKUP" ]; then
  NOW_TS="$(date +%s)"
  FILE_TS="$(mtime "$EXISTING_BACKUP")"
  BACKUP_AGE=$((NOW_TS - FILE_TS))
  BACKUP_AGE_DISPLAY="${BACKUP_AGE}s"
  if [ "$BACKUP_AGE" -le "$RPO_SEC" ]; then
    pass "RPO check: newest backup age ${BACKUP_AGE}s <= ${RPO_SEC}s (${RPO_H}h)"
  else
    fail "RPO check: newest backup age ${BACKUP_AGE}s > ${RPO_SEC}s (${RPO_H}h)"
  fi
else
  fail "RPO check: no existing backup found in $BACKUP_DIR"
fi

# 2. Ambil backup baru dan catat jumlah baris sebelum bencana.
if sh scripts/backup.sh; then
  pass "fresh backup created"
else
  fail "fresh backup failed"
fi

NEWEST="$(ls -1t "$BACKUP_DIR"/backup_*.sql.gz 2>/dev/null | head -n 1 || true)"
BEFORE_PARTICIPANTS="$(sql 'SELECT COUNT(*) FROM participants' 2>/dev/null || echo "")"
BEFORE_USERS="$(sql 'SELECT COUNT(*) FROM users' 2>/dev/null || echo "")"
if [ -n "$BEFORE_PARTICIPANTS" ] && [ -n "$BEFORE_USERS" ]; then
  pass "row counts before disaster (participants=$BEFORE_PARTICIPANTS, users=$BEFORE_USERS)"
else
  fail "failed to count rows before disaster"
fi

# 3. Simulasi bencana: hapus seluruh isi schema public.
if sql 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;' >/dev/null; then
  pass "disaster simulated: wiped schema public"
else
  fail "failed to wipe schema public"
fi

# 4. Catat waktu mulai, jalankan restore dari backup terbaru, lalu catat waktu selesai.
START_TS="$(date +%s)"
if [ -n "$NEWEST" ] && sh scripts/restore.sh "$NEWEST" >/dev/null; then
  END_TS="$(date +%s)"
  ELAPSED=$((END_TS - START_TS))
  pass "restored backup $(basename "$NEWEST") in ${ELAPSED}s"
else
  END_TS="$(date +%s)"
  ELAPSED=$((END_TS - START_TS))
  fail "restore failed for ${NEWEST:-<none>}"
fi

# 5. Hitung ulang baris setelah restore dan pastikan sama dengan langkah 2.
AFTER_PARTICIPANTS="$(sql 'SELECT COUNT(*) FROM participants' 2>/dev/null || echo "")"
AFTER_USERS="$(sql 'SELECT COUNT(*) FROM users' 2>/dev/null || echo "")"
if [ -n "$BEFORE_PARTICIPANTS" ] && [ "$BEFORE_PARTICIPANTS" = "$AFTER_PARTICIPANTS" ] && [ "$BEFORE_USERS" = "$AFTER_USERS" ]; then
  pass "row counts match after restore (participants=$AFTER_PARTICIPANTS, users=$AFTER_USERS)"
else
  fail "row counts mismatch (before: ${BEFORE_PARTICIPANTS:-?}/${BEFORE_USERS:-?}, after: ${AFTER_PARTICIPANTS:-?}/${AFTER_USERS:-?})"
fi

# 6. Bandingkan durasi restore terhadap RTO (rto_minutes).
if [ "$ELAPSED" -le "$RTO_SEC" ]; then
  pass "RTO check: restore took ${ELAPSED}s <= ${RTO_SEC}s (${RTO_M}m)"
else
  fail "RTO check: restore took ${ELAPSED}s > ${RTO_SEC}s (${RTO_M}m)"
fi

# 7. Uji penolakan backup rusak oleh restore.sh, lalu hapus salinan rusaknya.
if [ -n "$NEWEST" ] && [ -f "$NEWEST" ]; then
  BAD="$BACKUP_DIR/backup_corrupt_drill.sql.gz"
  HALF_BYTES=$(( $(wc -c < "$NEWEST" | tr -d ' ') / 2 ))
  head -c "$HALF_BYTES" "$NEWEST" > "$BAD"
  cp "${NEWEST}.sha256" "${BAD}.sha256"
  if sh scripts/restore.sh "$BAD" >/dev/null 2>&1; then
    fail "corrupted backup check: restore.sh accepted a corrupted file"
  else
    pass "corrupted backup check: restore.sh refused the corrupted file"
  fi
  rm -f "$BAD" "${BAD}.sha256"
  BAD=""
else
  fail "corrupted backup check: no backup file available to test"
fi

# Ringkasan akhir untuk slide 9 dan lampiran laporan.
echo
echo "=== Disaster Drill Summary ==="
echo "Rows before : participants=${BEFORE_PARTICIPANTS:-?}, users=${BEFORE_USERS:-?}"
echo "Rows after  : participants=${AFTER_PARTICIPANTS:-?}, users=${AFTER_USERS:-?}"
echo "Restore time: ${ELAPSED}s (RTO: ${RTO_SEC}s / ${RTO_M}m)"
echo "Backup age  : ${BACKUP_AGE_DISPLAY} (RPO: ${RPO_SEC}s / ${RPO_H}h)"
echo "Result      : $FAILS failure(s)"

if [ "$FAILS" -ne 0 ]; then
  exit 1
fi
