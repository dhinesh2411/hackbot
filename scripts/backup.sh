#!/usr/bin/env bash
# Back up the Hackbot PostgreSQL database (custom-format dump + sha256).
#
#   ./scripts/backup.sh [output-dir]
#
# The named opencode volumes are runtime state, not evidence; back them up only
# during maintenance with scripts/bootstrap-opencode-volumes.sh in reverse.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"
dir="${1:-backups}"
mkdir -p "$dir"
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
file="$dir/hackbot-$stamp.dump"

if [[ ! -f .env ]]; then
  echo "missing .env" >&2
  exit 2
fi
echo "dumping database to $file"
./scripts/compose.sh exec -T postgres sh -c \
  'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom --compress=6' > "$file"
if [[ ! -s "$file" ]]; then
  echo "dump is empty" >&2
  rm -f "$file"
  exit 1
fi
sha256sum "$file" > "$file.sha256"
echo "wrote $file ($(du -h "$file" | cut -f1))"
