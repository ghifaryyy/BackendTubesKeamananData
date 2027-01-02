#!/bin/sh
# TASK B2 — restore a backup.  Run with:  make restore FILE=backups/backup_XXXX.sql.gz
set -eu

# Mengambil konfigurasi database dari .env jika belum tersedia.
if [ -z "${DB_USER:-}" ] && [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi

FILE="${1:-}"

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

# 1. Memastikan file backup dan checksum tersedia.
if [ -z "$FILE" ]; then
  echo "usage: $0 <backup_file.sql.gz>" >&2
  exit 1
fi
if [ ! -f "$FILE" ]; then
  echo "error: backup file not found: $FILE" >&2
  exit 1
fi
if [ ! -f "${FILE}.sha256" ]; then
  echo "error: checksum file not found: ${FILE}.sha256" >&2
  exit 1
fi

# 2. Memeriksa checksum dan memastikan file backup tidak rusak. sebelum menyentuh database.
EXPECTED_HASH="$(awk '{print $1; exit}' "${FILE}.sha256")"
ACTUAL_HASH="$(sum256 "$FILE" | awk '{print $1; exit}')"
if [ -z "$EXPECTED_HASH" ] || [ "$ACTUAL_HASH" != "$EXPECTED_HASH" ]; then
  echo "error: SHA-256 checksum mismatch for $FILE (expected $EXPECTED_HASH, got $ACTUAL_HASH)" >&2
  exit 1
fi
if [ ! -s "$FILE" ] || ! gzip -t "$FILE" 2>/dev/null; then
  echo "error: corrupted or invalid gzip archive: $FILE" >&2
  exit 1
fi

# 3. Mengembalikan data ke PostgreSQL dalam satu transaksi. Jika terjadi error, perubahan transaksi dibatalkan.
gunzip -c "$FILE" | docker compose exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 --single-transaction'

echo "Restore completed: $FILE"
