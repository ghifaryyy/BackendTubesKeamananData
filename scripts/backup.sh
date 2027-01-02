#!/bin/sh
# TASK B1 — take a backup of the database.  Run with:  make backup
set -eu
umask 077

# Muat .env jika skrip dijalankan langsung tanpa Makefile.
if [ -z "${DB_USER:-}" ] && [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi

# Menentukan folder penyimpanan backup.
BACKUP_DIR="${BACKUP_DIR:-backups}"
BACKUP_DIR="${BACKUP_DIR%/}"

# Menghitung checksum SHA-256 untuk memeriksa integritas file.
sum256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1"
  else
    echo "error: sha256sum or shasum not found" >&2
    exit 1
  fi
}

# 1. Buat folder backup dengan permission 700 (owner-only).
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

# 2. Dump database ke file sementara (.part) lalu kompres dengan gzip.
STAMP="$(date +%Y%m%d_%H%M%S)"
TARGET="$BACKUP_DIR/backup_${STAMP}.sql.gz"
TMP_FILE="${TARGET}.part"

# Menghapus file sementara jika proses berhenti.
cleanup() {
  rm -f "$TMP_FILE"
}
trap cleanup EXIT INT TERM

# Mengambil database PostgreSQL menggunakan pg_dump, mengompres hasilnya dengan gzip.
docker compose exec -T db sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists --no-owner --no-privileges' \
  | gzip > "$TMP_FILE"

# 3. Validasi file non-empty, integritas gzip, dan keberadaan CREATE TABLE.
if [ ! -s "$TMP_FILE" ] || ! gzip -t "$TMP_FILE" 2>/dev/null; then
  echo "error: backup archive is empty or failed gzip integrity check" >&2
  exit 1
fi
if ! gunzip -c "$TMP_FILE" | grep -q "CREATE TABLE"; then
  echo "error: backup dump does not contain CREATE TABLE" >&2
  exit 1
fi

# Memindahkan file sementara menjadi file backup akhir.
mv "$TMP_FILE" "$TARGET"

# 4. Tulis checksum SHA-256 dengan format "<hex>  <nama_file>".
HASH="$(sum256 "$TARGET" | awk '{print $1}')"
printf '%s  %s\n' "$HASH" "$(basename "$TARGET")" > "${TARGET}.sha256"

# 5. Set permission 600 pada file backup dan file checksum.
chmod 600 "$TARGET" "${TARGET}.sha256"

# 6. Simpan hanya N backup terbaru sesuai retention_count di policy.json.
KEEP="$(go run ./cmd/policy retention_count | tr -d '[:space:]')"
ls -1t "$BACKUP_DIR"/backup_*.sql.gz 2>/dev/null | tail -n +"$((KEEP + 1))" | while IFS= read -r OLD; do
  [ -n "$OLD" ] || continue
  rm -f "$OLD" "${OLD}.sha256"
done

echo "Backup created: $TARGET"
