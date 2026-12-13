#!/usr/bin/env bash
# Install the Hackbot skills catalog from a GitHub release asset.
#
#   ./scripts/install-skills.sh v2.3.13
#
# The asset is a tar.gz with agents-skills/ and config-skills/ directories.
# Existing skills are merged, not deleted.
set -euo pipefail

VERSION="${1:-}"
if [[ -z "$VERSION" ]]; then
  echo "usage: $0 <release-tag>   e.g. $0 v2.3.13" >&2
  exit 2
fi

REPO="${HACKBOT_REPO:-dhinesh2411/hackbot}"
ASSET="hackbot-skills-${VERSION}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${VERSION}/${ASSET}"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "downloading ${URL}"
curl -fL --retry 3 --retry-delay 2 -o "${TMP}/${ASSET}" "$URL"

echo "extracting"
tar -xzf "${TMP}/${ASSET}" -C "$TMP"

mkdir -p "${HOME}/.agents/skills" "${HOME}/.config/opencode/skills"

if command -v rsync >/dev/null 2>&1; then
  rsync -a "${TMP}/agents-skills/" "${HOME}/.agents/skills/"
  rsync -a "${TMP}/config-skills/" "${HOME}/.config/opencode/skills/"
else
  cp -a "${TMP}/agents-skills/." "${HOME}/.agents/skills/"
  cp -a "${TMP}/config-skills/." "${HOME}/.config/opencode/skills/"
fi

echo "installed:"
echo "  ${HOME}/.agents/skills"
echo "  ${HOME}/.config/opencode/skills"
echo
echo "Import a skill into Hackbot with:"
echo "  curl -X POST http://127.0.0.1:8080/api/skills/import \\"
echo "    -H \"Authorization: Bearer \$TOKEN\" -H 'Content-Type: application/json' \\"
echo "    -d '{\"dir\":\"/skills/beh-65-retest\"}'"
