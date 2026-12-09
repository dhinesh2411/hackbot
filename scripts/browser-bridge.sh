#!/usr/bin/env bash
# Start/stop the host Playwright browser bridge used by hackbot_browser.
#
#   ./scripts/browser-bridge.sh start|stop|restart|status
#
# The token comes from .env (HACKBOT_BROWSER_TOKEN); CHROME_PATH defaults to
# /usr/bin/chromium. The bridge listens on HACKBOT_BROWSER_PORT (19120).
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"
port="${HACKBOT_BROWSER_PORT:-19120}"
pidfile=".cache/browser-bridge.pid"
logfile=".cache/browser-bridge.log"
chrome="${CHROME_PATH:-/usr/bin/chromium}"

if [[ -f .env ]]; then
  set -a
  # shellcheck disable=SC1091
  . ./.env
  set +a
fi
port="${HACKBOT_BROWSER_PORT:-$port}"
token="${HACKBOT_BROWSER_TOKEN:-}"

listening() { ss -ltn 2>/dev/null | grep -q ":$port "; }
running_pid() {
  [[ -f "$pidfile" ]] || return 1
  local pid; pid="$(cat "$pidfile" 2>/dev/null || true)"
  [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null
}

start() {
  if listening; then
    echo "browser bridge already listening on :$port"
    return 0
  fi
  if [[ -z "$token" ]]; then
    echo "HACKBOT_BROWSER_TOKEN is required" >&2
    exit 2
  fi
  if [[ ! -x "$chrome" ]]; then
    echo "chromium not found at $chrome (set CHROME_PATH)" >&2
    exit 2
  fi
  mkdir -p .cache
  (
    cd browser-bridge
    setsid nohup env HACKBOT_BROWSER_TOKEN="$token" PORT="$port" CHROME_PATH="$chrome" \
      node server.js > "../$logfile" 2>&1 < /dev/null &
    echo $! > "../$pidfile"
  )
  for _ in $(seq 1 20); do
    listening && { echo "browser bridge started on :$port (pid $(cat "$pidfile"))"; return 0; }
    sleep 0.5
  done
  echo "browser bridge did not start; see $logfile" >&2
  tail -20 "$logfile" >&2 || true
  exit 1
}

stop() {
  if running_pid; then
    kill "$(cat "$pidfile")" 2>/dev/null || true
    rm -f "$pidfile"
  fi
  sleep 1
  if listening; then
    echo "warning: another process is still listening on :$port" >&2
    ss -ltnp 2>/dev/null | grep ":$port " >&2 || true
    exit 1
  fi
  echo "browser bridge stopped"
}

status() {
  if listening; then
    echo "browser bridge listening on :$port${token:+ (token set)}"
  else
    echo "browser bridge is not listening on :$port"
    exit 1
  fi
}

case "${1:-status}" in
  start) start ;;
  stop) stop ;;
  restart) stop; sleep 1; start ;;
  status) status ;;
  *) echo "usage: $0 start|stop|restart|status" >&2; exit 2 ;;
esac
