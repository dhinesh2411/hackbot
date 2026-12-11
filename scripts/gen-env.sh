#!/usr/bin/env bash
# Generate a .env with strong secrets. Refuses to overwrite unless --force.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ -f .env && "${1:-}" != "--force" ]]; then
  echo ".env already exists (use --force to overwrite)" >&2
  exit 1
fi
command -v openssl >/dev/null || { echo "openssl is required" >&2; exit 2; }

JWT="$(openssl rand -base64 48 | tr -d '\n')"
ENC="$(openssl rand -base64 32 | tr -d '\n')"
AUTH_PW="$(openssl rand -hex 12)"
DB_PW="$(openssl rand -hex 16)"
BROWSER_TOKEN="$(openssl rand -hex 20)"

sed \
  -e "s|^HACKBOT_JWT_SECRET=.*|HACKBOT_JWT_SECRET=${JWT}|" \
  -e "s|^HACKBOT_ENCRYPTION_KEY=.*|HACKBOT_ENCRYPTION_KEY=${ENC}|" \
  -e "s|^HACKBOT_AUTH_PASSWORD=.*|HACKBOT_AUTH_PASSWORD=${AUTH_PW}|" \
  -e "s|^HACKBOT_DATABASE_URL=.*|HACKBOT_DATABASE_URL=postgres://hackbot:${DB_PW}@127.0.0.1:5432/hackbot?sslmode=disable|" \
  -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=${DB_PW}|" \
  -e "s|^HACKBOT_BROWSER_TOKEN=.*|HACKBOT_BROWSER_TOKEN=${BROWSER_TOKEN}|" \
  .env.example > .env
chmod 600 .env

cat <<MSG
Wrote .env (mode 0600).
  login user:     admin
  login password: ${AUTH_PW}
Generate a fresh one with: rm .env && ./scripts/gen-env.sh
MSG
