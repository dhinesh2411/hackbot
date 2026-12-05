#!/usr/bin/env bash
# Seed a clearly-labelled DEMO engagement into a clean Hackbot database.
# Safe to re-run: it deletes/recreates only rows whose name starts "DEMO - ".
set -euo pipefail
: "${HACKBOT_DATABASE_URL:?set HACKBOT_DATABASE_URL to the Postgres DSN}"
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if command -v psql >/dev/null 2>&1; then
  if [ "$(psql "$HACKBOT_DATABASE_URL" -tAc "SELECT to_regclass('public.tasks')")" != "tasks" ]; then
    echo "Hackbot schema not found. Start the server/migrations first (make migrate or ./bin/hackbot)." >&2
    exit 1
  fi
  psql "$HACKBOT_DATABASE_URL" -v ON_ERROR_STOP=1 -f "$here/seed_demo.sql"
else
  repo="$(cd "$here/.." && pwd)"
  (cd "$repo" && go run ./cmd/seed-demo -file "$here/seed_demo.sql")
fi
echo
echo "Seeded DEMO data. Sign in and select the engagement named 'DEMO - Northwind Portal'."
echo "The engagement is intentionally prefixed DEMO - and must never be treated as competition evidence."
