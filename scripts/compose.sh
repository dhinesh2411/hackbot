#!/usr/bin/env bash
# Run Docker Compose with the repo-root .env (the compose file lives in deploy/).
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"
if [ ! -f .env ]; then
  echo "missing .env; run ./scripts/gen-env.sh first" >&2
  exit 1
fi
exec docker compose --env-file .env -f deploy/docker-compose.yml "$@"
