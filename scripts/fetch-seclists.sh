#!/usr/bin/env bash
# Fetch the full SecLists corpus for the opt-in wordlist overlay.
#
#   ./scripts/fetch-seclists.sh [dir]     # default: ~/seclists-full
#   HACKBOT_SECLISTS_DIR=~/seclists-full \
#     ./scripts/compose.sh -f deploy/docker-compose.wordlists.yml up -d
#
# The default image ships only the pinned common.txt/raft-small-words.txt.
set -euo pipefail
dir="${1:-$HOME/seclists-full}"
if [[ -d "$dir/.git" ]]; then
  echo "updating $dir"
  git -C "$dir" pull --ff-only
else
  echo "cloning SecLists into $dir (shallow)"
  git clone --depth 1 https://github.com/danielmiessler/SecLists.git "$dir"
fi
echo "set HACKBOT_SECLISTS_DIR=$dir and use deploy/docker-compose.wordlists.yml"
