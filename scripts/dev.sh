#!/usr/bin/env bash
# Load .env (if present) and run the server with hot Go rebuilds.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ -f .env ]]; then
  set -a
  # shellcheck disable=SC1091
  . ./.env
  set +a
fi
exec go run ./cmd/hackbot "$@"
