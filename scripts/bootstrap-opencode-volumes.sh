#!/usr/bin/env bash
# Seed/resync the named opencode volumes used by deploy/docker-compose.yml
# from the host opencode data in this WSL distro.
#
# Why volumes for these three dirs: deploy/docker-compose.yml bind-mounts the
# host opencode binary/config/skills/tools via \\wsl.localhost UNC paths
# (POSIX /home/... sources are mistranslated by Docker Desktop into empty
# overlays), but the mutable runtime state — .local/share/opencode (sqlite
# DB), .local/state/opencode, .cache/opencode — lives in named volumes so the
# container and the host opencode never open the same sqlite file through two
# kernels. The volumes survive `docker compose` recreates; this script is the
# explicit host -> volume sync point.
#
# The share DB is copied with sqlite3 .backup (consistent snapshot even while
# the host opencode is running); log/ and the -wal/-shm sidecars are not
# copied. Files keep the host uid/gid (1000) via tar --numeric-owner.
#
# Usage: scripts/bootstrap-opencode-volumes.sh [--force]
#   (no flag)  seed each volume only if it is still empty
#   --force    wipe and reseed every volume (stop the hackbot service first:
#              ./scripts/compose.sh stop hackbot)
#
# Run from inside the WSL distro (it drives the Windows docker.exe; the
# in-distro docker CLI usually cannot reach the Docker Desktop engine).
# From PowerShell: scripts/bootstrap-opencode-volumes.ps1
set -euo pipefail

FORCE=0
for arg in "$@"; do
  case "$arg" in
    --force) FORCE=1 ;;
    -h|--help) sed -n '2,30p' "$0"; exit 0 ;;
    *) echo "unknown argument: $arg (try --force / --help)" >&2; exit 2 ;;
  esac
done

DOCKER_EXE="${DOCKER_EXE:-/mnt/c/Program Files/Docker/Docker/resources/bin/docker.exe}"
[ -x "$DOCKER_EXE" ] || { echo "docker.exe not found at $DOCKER_EXE" >&2; exit 1; }
HOST_HOME="${HACKBOT_HOST_HOME:-$HOME}"
PREFIX="${HACKBOT_VOLUME_PREFIX:-hackbot}"
SEED_IMAGE="debian:bookworm-slim"

docker_cmd() { "$DOCKER_EXE" "$@"; }

volume_is_empty() { # $1 = volume name
  [ -z "$(docker_cmd run --rm -v "$1:/target" "$SEED_IMAGE" \
      sh -c 'ls -A /target 2>/dev/null' | head -n 1)" ]
}

wipe_volume() { # $1 = volume name
  docker_cmd run --rm -v "$1:/target" "$SEED_IMAGE" \
    sh -c 'find /target -mindepth 1 -delete'
}

seed_dir() { # $1 = source dir (host), $2 = volume name, $3 = label
  local src="$1" vol="$2" label="$3"
  [ -d "$src" ] || { echo "SKIP $label: $src not found" >&2; return 0; }
  # Compose labels so `docker compose` recognises the pre-seeded volumes as
  # project-managed instead of warning on every run.
  docker_cmd volume create \
    --label "com.docker.compose.project=$PREFIX" \
    --label "com.docker.compose.volume=${vol#${PREFIX}_}" \
    "$vol" >/dev/null
  if [ "$FORCE" != 1 ] && ! volume_is_empty "$vol"; then
    echo "SKIP $label: volume $vol already seeded (use --force to reseed)"
    return 0
  fi
  if [ "$FORCE" = 1 ]; then
    echo "WIPE $label volume $vol"
    wipe_volume "$vol"
  fi
  echo "SEED $label: $src -> $vol"
  tar --numeric-owner -C "$src" -cf - . \
    | docker_cmd run --rm -i -v "$vol:/target" "$SEED_IMAGE" \
        tar -xf - -C /target --numeric-owner --same-owner
  docker_cmd run --rm -v "$vol:/target" "$SEED_IMAGE" \
    sh -c 'du -sh /target; ls /target | head -n 12'
}

if [ "$FORCE" = 1 ] && docker_cmd ps --format '{{.Names}}' 2>/dev/null | grep -qx 'hackbot-hackbot-1'; then
  echo "WARNING: hackbot-hackbot-1 is running; overwriting its opencode DB volume under it." >&2
  echo "         Recommended: ./scripts/compose.sh stop hackbot   (then start it again afterwards)" >&2
fi

# --- .local/share/opencode (sqlite DB snapshot, minus log/ and sidecars) ---
share_vol="${PREFIX}_opencode-share"
share_src="$HOST_HOME/.local/share/opencode"
docker_cmd volume create \
  --label "com.docker.compose.project=$PREFIX" \
  --label "com.docker.compose.volume=opencode-share" \
  "$share_vol" >/dev/null
if [ "$FORCE" != 1 ] && ! volume_is_empty "$share_vol"; then
  echo "SKIP share: volume $share_vol already seeded (use --force to reseed)"
else
  stage="$(mktemp -d /tmp/hackbot-seed-share.XXXXXX)"
  trap 'rm -rf "$stage"' EXIT
  tar -C "$share_src" \
    --exclude='./log' --exclude='./opencode.db' \
    --exclude='./opencode.db-wal' --exclude='./opencode.db-shm' \
    -cf - . | tar -xf - -C "$stage"
  sqlite3 "$share_src/opencode.db" ".backup '$stage/opencode.db'"
  chmod 600 "$stage/opencode.db"
  if [ "$FORCE" = 1 ]; then
    echo "WIPE share volume $share_vol"
    wipe_volume "$share_vol"
  fi
  echo "SEED share (sqlite snapshot): $share_src -> $share_vol"
  tar --numeric-owner -C "$stage" -cf - . \
    | docker_cmd run --rm -i -v "$share_vol:/target" "$SEED_IMAGE" \
        tar -xf - -C /target --numeric-owner --same-owner
  docker_cmd run --rm -v "$share_vol:/target" "$SEED_IMAGE" \
    sh -c 'du -sh /target; ls -lh /target/opencode.db'
  rm -rf "$stage"
  trap - EXIT
fi

# --- .local/state/opencode and .cache/opencode (small, seeded as-is) ---
seed_dir "$HOST_HOME/.local/state/opencode" "${PREFIX}_opencode-state" state
seed_dir "$HOST_HOME/.cache/opencode" "${PREFIX}_opencode-cache" cache

echo "bootstrap done. Start/restart the service with: ./scripts/compose.sh up -d"
