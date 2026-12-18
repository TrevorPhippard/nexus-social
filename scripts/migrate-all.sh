#!/bin/sh
set -eu

PGHOST="${PGHOST:-postgres}"
PGPORT="${PGPORT:-5432}"
PGUSER="${PGUSER:-nexus}"
export PGPASSWORD="${PGPASSWORD:-nexus}"

SERVICES_DIR="${SERVICES_DIR:-/work/services}"
SEED_FILE="${SEED_FILE:-/work/scripts/seed-all.sql}"

echo "Ensuring databases exist..."
for db in auth_db profile_db social_db feed_db; do
  exists="$(psql -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname='${db}'")"
  if [ "$exists" != "1" ]; then
    echo "Creating database ${db}..."
    psql -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE ${db};" >/dev/null
  fi
done

apply_dir() {
  db="$1"
  dir="$2"
  for f in "$dir"/*.sql; do
    [ -e "$f" ] || continue
    echo "Applying $(basename "$f") to ${db}..."
    psql -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d "$db" -v ON_ERROR_STOP=1 -f "$f" >/dev/null
  done
}

apply_dir auth_db "${SERVICES_DIR}/auth-service/db/migrations"
apply_dir profile_db "${SERVICES_DIR}/profile-service/db/migrations"
apply_dir social_db "${SERVICES_DIR}/social-service/db/migrations"
apply_dir feed_db "${SERVICES_DIR}/feed-service/db/migrations"

if [ -f "$SEED_FILE" ]; then
  echo "Seeding database records via ${SEED_FILE}..."
  psql -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d postgres -v ON_ERROR_STOP=1 -f "$SEED_FILE" >/dev/null
fi

echo "All database migrations complete."
