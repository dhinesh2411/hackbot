#!/usr/bin/env bash
# Run Docker Compose with the repo-root .env (the compose file lives in deploy/).
#
# On WSL2 + Docker Desktop the in-distro `docker` CLI often cannot reach the
# engine (npipe: "protocol not available"); fall back to the Windows
# docker.exe, addressing the repo via its \\wsl.localhost\<distro> UNC path,
# which Docker Desktop shares correctly (POSIX /home/... bind sources are
# mistranslated to empty overlays — see deploy/docker-compose.yml).
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"
if [ ! -f .env ]; then
  echo "missing .env; run ./scripts/gen-env.sh first" >&2
  exit 1
fi
# Probe the daemon, not the client: `docker compose version` succeeds even
# when the engine pipe is broken ("protocol not available" on real commands).
if docker ps >/dev/null 2>&1; then
  exec docker compose --env-file .env -f deploy/docker-compose.yml "$@"
fi
DOCKER_EXE="${DOCKER_EXE:-/mnt/c/Program Files/Docker/Docker/resources/bin/docker.exe}"
if [ -x "$DOCKER_EXE" ]; then
  distro="${HACKBOT_WSL_DISTRO:-${WSL_DISTRO_NAME:-kali-linux}}"
  unc_root="\\\\wsl.localhost\\${distro}$(printf '%s' "$root" | sed 's|/|\\|g')"
  echo "compose.sh: linux docker unavailable, using $DOCKER_EXE via $unc_root" >&2
  exec "$DOCKER_EXE" compose --env-file .env \
    -f "$unc_root\\deploy\\docker-compose.yml" \
    --project-directory "$unc_root\\deploy" "$@"
fi
echo "no working docker CLI (linux docker failed and docker.exe not found at $DOCKER_EXE)" >&2
exit 1
