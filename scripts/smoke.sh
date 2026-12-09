#!/usr/bin/env bash
# End-to-end smoke test against a running Hackbot server.
#
#   HACKBOT_BASE_URL=http://127.0.0.1:8080 \
#   HACKBOT_SMOKE_USER=admin HACKBOT_SMOKE_PASSWORD=... ./scripts/smoke.sh
#
# Creates an engagement + asset + task + session, exercises the scope gate
# (auto-approve, pause, human approve, out-of-scope deny), evidence, findings,
# bulk status, coverage and report export, then deletes the engagement.
set -euo pipefail

BASE="${HACKBOT_BASE_URL:-http://127.0.0.1:8080}"
BASE_PORT="$(python3 -c 'import sys,urllib.parse; u=urllib.parse.urlparse(sys.argv[1]); print(u.port or 80)' "$BASE")"
USER_NAME="${HACKBOT_SMOKE_USER:-${HACKBOT_AUTH_USERNAME:-admin}}"
PASSWORD="${HACKBOT_SMOKE_PASSWORD:-${HACKBOT_AUTH_PASSWORD:-}}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

if [[ -z "$PASSWORD" ]]; then
  echo "HACKBOT_SMOKE_PASSWORD (or HACKBOT_AUTH_PASSWORD) is required" >&2
  exit 2
fi
for bin in curl python3; do
  command -v "$bin" >/dev/null || { echo "missing dependency: $bin" >&2; exit 2; }
done

PASS=0
ok()   { PASS=$((PASS+1)); printf '  \033[32m✓\033[0m %s\n' "$1"; }
fail() { printf '  \033[31m✗\033[0m %s\n' "$1"; exit 1; }

# get <file> <dotted.path>
get() {
  python3 - "$1" "$2" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
for part in sys.argv[2].split('.'):
    d = d[int(part)] if part.isdigit() else d[part]
print(d)
PY
}

LAST="$TMP/last.json"
api() { # api METHOD PATH [BODY] [EXPECTED]
  local method="$1" path="$2" body="${3:-}" want="${4:-}"
  local code
  if [[ -n "$body" ]]; then
    code=$(curl -sS -o "$LAST" -w '%{http_code}' -X "$method" "$BASE$path" \
      -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d "$body")
  else
    code=$(curl -sS -o "$LAST" -w '%{http_code}' -X "$method" "$BASE$path" \
      -H "Authorization: Bearer $TOKEN")
  fi
  if [[ -n "$want" && "$code" != "$want" ]]; then
    echo "FAIL: $method $path -> HTTP $code (expected $want)" >&2
    head -c 2000 "$LAST" >&2; echo >&2
    exit 1
  fi
  LAST_CODE="$code"
}

echo "Hackbot smoke test → $BASE"

# ── auth ─────────────────────────────────────────────────────────────────────
code=$(curl -sS -o "$LAST" -w '%{http_code}' -X POST "$BASE/api/auth/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER_NAME\",\"password\":\"$PASSWORD\"}")
[[ "$code" == "200" ]] || { echo "login failed (HTTP $code)"; cat "$LAST"; exit 1; }
TOKEN=$(get "$LAST" token)
[[ -n "$TOKEN" ]] || fail "empty token"
ok "login as $USER_NAME"

api GET /api/engagements "" 200
ok "JWT accepted"

# ── engagement + asset ───────────────────────────────────────────────────────
STAMP=$(date +%s)
api POST /api/engagements "{
  \"name\": \"smoke-$STAMP\",
  \"scope_rules\": {
    \"allowed_domains\": [\"app.example.com\", \"*.example.com\"],
    \"allowed_cidrs\": [\"10.20.0.0/16\", \"127.0.0.1/32\"],
    \"allowed_ports\": [80, 443, $BASE_PORT],
    \"denied_domains\": [\"admin.example.com\"],
    \"allowed_schemes\": [\"http\", \"https\"]
  }
}" 201
ENG=$(get "$LAST" id)
ok "engagement created ($ENG)"

api POST "/api/engagements/$ENG/assets" '{"type":"domain","value":"app.example.com"}' 201
ASSET=$(get "$LAST" id)
ok "asset created"

api POST "/api/engagements/$ENG/scope-check" '{"target":"https://evil.net/"}' 200
[[ "$(get "$LAST" allowed)" == "False" ]] || fail "out-of-scope target allowed"
ok "scope-check denies out-of-scope host"

# ── llm profile (local relay, no key) ────────────────────────────────────────
api POST /api/llm-profiles "{
  \"name\": \"smoke-profile-$STAMP\", \"format\": \"openai-compatible\",
  \"base_url\": \"http://127.0.0.1:11434/v1\", \"model\": \"local-model\"
}" 201
PROFILE=$(get "$LAST" id)
ok "llm profile created (no secret in response)"
if grep -q 'api_key_encrypted' "$LAST"; then fail "profile response leaked encrypted key"; fi

# ── task + session ───────────────────────────────────────────────────────────
api POST /api/tasks "{
  \"engagement_id\": \"$ENG\", \"goal\": \"smoke: prove the gate works\",
  \"llm_profile_id\": \"$PROFILE\", \"budget_tokens\": 1000, \"budget_turns\": 5,
  \"role_profiles\": {\"worker\": \"$PROFILE\"}
}" 201
TASK=$(get "$LAST" id)
ok "task created"

api POST "/api/tasks/$TASK/sessions" '{"agent_role":"worker","model_profile":"local-model"}' 201
SESSION=$(get "$LAST" id)
ok "session created"

# ── gate: auto-approved in-scope GET ─────────────────────────────────────────
api POST "/api/tasks/$TASK/tool-calls" "{
  \"session_id\": \"$SESSION\", \"tool_name\": \"http_request\",
  \"input\": {\"method\":\"GET\",\"url\":\"https://app.example.com/api/users\"}
}" 200
[[ "$(get "$LAST" decision)" == "auto_approved" ]] || fail "GET was not auto-approved"
CALL_AUTO=$(get "$LAST" tool_call_id)
ok "in-scope GET auto-approved"

api PATCH "/api/tool-calls/$CALL_AUTO" '{"status":"completed","output":{"status":200}}' 200
ok "tool call result recorded"

# ── gate: out-of-scope deny ──────────────────────────────────────────────────
api POST "/api/tasks/$TASK/tool-calls" "{
  \"session_id\": \"$SESSION\", \"tool_name\": \"http_request\",
  \"input\": {\"method\":\"POST\",\"url\":\"https://evil.net/exfil\"}
}" 403
[[ "$(get "$LAST" error.code)" == "scope_denied" ]] || fail "expected scope_denied"
ok "out-of-scope POST denied (403 scope_denied)"

# ── gate: pause + human approval ─────────────────────────────────────────────
api POST "/api/tasks/$TASK/tool-calls" "{
  \"session_id\": \"$SESSION\", \"tool_name\": \"http_request\",
  \"input\": {\"method\":\"POST\",\"url\":\"https://app.example.com/api/users\"}
}" 202
[[ "$(get "$LAST" decision)" == "pending" ]] || fail "write was not paused"
APPROVAL=$(get "$LAST" approval_id)
ok "in-scope write paused for human"

api GET "/api/approvals?status=pending&task_id=$TASK" "" 200
[[ "$(get "$LAST" total)" == "1" ]] || fail "pending approval not in queue"
ok "approval queue shows the pending call"

api POST "/api/approvals/$APPROVAL/decision" '{"decision":"approved","reason":"smoke test"}' 200
ok "approval decided"

# ── destructive shell deny ───────────────────────────────────────────────────
api POST "/api/tasks/$TASK/tool-calls" "{
  \"session_id\": \"$SESSION\", \"tool_name\": \"bash\",
  \"input\": {\"command\":\"rm -rf /tmp/smoke\"}
}" 403
[[ "$(get "$LAST" error.code)" == "rule_denied" ]] || fail "destructive command not denied"
ok "destructive shell denied by rule"

# ── evidence + finding + bulk status ─────────────────────────────────────────
api POST /api/evidence '{
  "request": {"method":"GET","url":"https://app.example.com/api/users"},
  "response": {"status":200,"body":"[{\"id\":1}]"},
  "method":"GET","url":"https://app.example.com/api/users","status_code":200,"source":"tool"
}' 201
EVIDENCE=$(get "$LAST" id)
ok "evidence captured ($(get "$LAST" sha256 | cut -c1-12)…)"

api POST "/api/tasks/$TASK/nodes" '{"type":"fact","content":{"claim":"users endpoint is unauth"}}' 201
NODE=$(get "$LAST" id)
api POST "/api/tasks/$TASK/anchors" "{\"node_id\":\"$NODE\",\"asset_id\":\"$ASSET\"}" 201
ok "graph node anchored to asset"

api POST /api/findings "{
  \"task_id\": \"$TASK\", \"node_id\": \"$NODE\", \"title\": \"Unauthenticated user list\",
  \"severity\": \"high\", \"poc\": {\"curl\":\"curl -s https://app.example.com/api/users\"},
  \"evidence_id\": \"$EVIDENCE\"
}" 201
FINDING=$(get "$LAST" id)
ok "finding created"

api GET "/api/assets/$ASSET" "" 200
[[ "$(get "$LAST" tested)" == "True" ]] || fail "asset not marked tested"
ok "asset coverage shows tested"

api POST /api/findings/bulk-status "{\"ids\":[\"$FINDING\"],\"status\":\"verified\"}" 200
[[ "$(get "$LAST" updated)" == "1" ]] || fail "bulk update failed"
ok "bulk finding status update"

# ── report + coverage ────────────────────────────────────────────────────────
curl -sS -o "$TMP/report.md" -H "Authorization: Bearer $TOKEN" "$BASE/api/tasks/$TASK/report.md"
grep -q "Unauthenticated user list" "$TMP/report.md" || fail "report missing finding"
grep -q "Findings summary" "$TMP/report.md" || fail "report missing summary"
ok "markdown report exported ($(wc -c <"$TMP/report.md") bytes)"

api GET "/api/engagements/$ENG/coverage" "" 200
[[ "$(get "$LAST" tested)" == "1" ]] || fail "coverage summary wrong"
ok "coverage summary"

# ── Phase 8c: principal, endpoint import, finding/verifier ───────────────────
api POST "/api/engagements/$ENG/principals" "{
  \"name\": \"smoke-user-$STAMP\", \"role_label\": \"user\", \"auth_method\": \"cookie\",
  \"login_macro\": [], \"headers\": {\"Authorization\":\"Bearer SMOKE-HEADER\"},
  \"token_storage_key\": \"access_token\"
}" 201
PRINCIPAL=$(get "$LAST" id)
ok "principal created"

api GET "/api/principals/$PRINCIPAL" "" 200
python3 - "$LAST" <<'PYEOF'
import json,sys
d=json.load(open(sys.argv[1])); s=json.dumps(d)
assert "SMOKE-HEADER" not in s, s
assert "Authorization" in d.get("header_names", []), d
PYEOF
ok "principal static header values redacted"

api POST "/api/principals/$PRINCIPAL/session" '{
  "state": {"cookies":[{"name":"sid","value":"SMOKE-COOKIE"}],
            "headers":{"X-Smoke":"1"},
            "storage":{"origins":[]}}
}' 201
ok "principal session saved"

api GET "/api/principals/$PRINCIPAL/session" "" 200
[[ "$(get "$LAST" state.cookies.0.value)" == "SMOKE-COOKIE" ]] || fail "admin session redacted"
ok "admin sees full principal session"

api POST /api/users "{\"username\":\"smoke-dfir-$STAMP\",\"password\":\"smoke-pass-123\",\"role\":\"dfir\"}" 201
DFIR_USER=$(get "$LAST" id)
TOKEN_DFIR=$(curl -sS -X POST "$BASE/api/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"smoke-dfir-$STAMP\",\"password\":\"smoke-pass-123\"}" | \
  python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
curl -sS -o "$TMP/sess-dfir.json" -H "Authorization: Bearer $TOKEN_DFIR" \
  "$BASE/api/principals/$PRINCIPAL/session"
python3 - "$TMP/sess-dfir.json" <<'PYEOF'
import json,sys
d=json.load(open(sys.argv[1])); s=json.dumps(d)
assert "SMOKE-COOKIE" not in s and "state" not in d, s
assert "cookie_names" in d, d
PYEOF
ok "dfir principal session redacted"

api POST "/api/engagements/$ENG/endpoints/import" \
  '{"source":"httpx","records":[{"url":"https://app.example.com/login","method":"GET"}]}' 200
[[ "$(get "$LAST" accepted)" == "1" ]] || fail "engagement endpoint import failed"
ok "engagement endpoint imported"

api POST "/api/tasks/$TASK/endpoints/import" \
  '{"source":"httpx","records":[{"url":"https://app.example.com/api/users","method":"GET"}]}' 200
ok "task-scoped endpoint import"

VERIFY_URL="$BASE/api/version"
VERIFY_BODY=$(curl -sS "$VERIFY_URL")
python3 - "$TASK" "$PRINCIPAL" "$VERIFY_URL" "$VERIFY_BODY" > "$TMP/ev-verify.json" <<'PYEOF'
import json,sys
task,pid,url,body=sys.argv[1:5]
print(json.dumps({
  "task_id": task, "principal_id": pid,
  "request": {"method":"GET","url":url,"headers":{"Content-Type":"application/json"},"body":None},
  "response": {"status":200,"body":body},
  "method":"GET","url":url,"status_code":200,"source":"tool"}))
PYEOF
api POST /api/evidence "$(cat "$TMP/ev-verify.json")" 201
VERIFY_EV=$(get "$LAST" id)
api POST /api/findings "{\"task_id\":\"$TASK\",\"title\":\"IDOR smoke verify\",\"severity\":\"high\",\"poc\":{},\"evidence_id\":\"$VERIFY_EV\"}" 201
VERIFY_FINDING=$(get "$LAST" id)
[[ "$(get "$LAST" principal_id)" == "$PRINCIPAL" ]] || fail "finding principal missing"
[[ -n "$(get "$LAST" fingerprint)" ]] || fail "finding fingerprint missing"
ok "finding principal/fingerprint"

api POST "/api/findings/$VERIFY_FINDING/verify" '{}' 200
[[ "$(get "$LAST" verification_status)" == "eligible" ]] || fail "verify not eligible: $(cat "$LAST")"
ok "2-of-2 verification eligible"

api DELETE "/api/users/$DFIR_USER" "" 204

# ── cleanup ──────────────────────────────────────────────────────────────────
api DELETE "/api/engagements/$ENG?confirm=true" "" 204
ok "engagement deleted (cascade)"

echo "SMOKE PASS ($PASS checks)"
