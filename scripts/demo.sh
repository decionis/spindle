#!/usr/bin/env bash
# Spindle demo script — Kiroween 2026
#
# Usage:
#   bash scripts/demo.sh           — interactive (requires a TTY)
#   bash scripts/demo.sh --headless — non-interactive smoke test (CI-safe)
#
# This script verifies that the demo path works before recording.
# It is NOT the recording itself. Run asciinema separately if capturing.
#
# Exit codes: 0 = all checks passed, 1 = a step failed.

set -euo pipefail

HEADLESS=false
[[ "${1:-}" == "--headless" ]] && HEADLESS=true

BINARY="./spindle"
DATA_DIR="$(mktemp -d)"
PORT="17331"
BASE="http://127.0.0.1:${PORT}"
PID=""

cleanup() {
  [[ -n "$PID" ]] && kill "$PID" 2>/dev/null || true
  rm -rf "$DATA_DIR"
}
trap cleanup EXIT

step() { printf '\n\033[1;32m[step]\033[0m %s\n' "$*"; }
ok()   { printf '\033[0;32m  ✓\033[0m %s\n' "$*"; }
fail() { printf '\033[0;31m  ✗\033[0m %s\n' "$*"; exit 1; }

# ── 0. Build ──────────────────────────────────────────────────────────────────
step "Build"
go build -o "$BINARY" ./cmd/spindle || fail "build failed"
ok "spindle binary built"
"$BINARY" version | grep -q "Spindle" || fail "version check failed"
ok "$("$BINARY" version)"

# ── 1. Start demo server ──────────────────────────────────────────────────────
step "Start demo server (local protocol lab)"
"$BINARY" demo --addr "127.0.0.1:${PORT}" --data "$DATA_DIR" &
PID=$!
# Wait for the server to become ready.
for i in $(seq 1 20); do
  sleep 0.3
  if curl -sf "${BASE}/api/health" > /dev/null 2>&1; then break; fi
  if [[ $i -eq 20 ]]; then fail "server did not start within 6 s"; fi
done
ok "server listening on ${BASE}"

# ── 2. Health check ───────────────────────────────────────────────────────────
step "Health check"
HEALTH=$(curl -sf "${BASE}/api/health" -H "X-Spindle-Client: 1")
echo "$HEALTH" | grep -q '"status":"ok"' || fail "health check: $HEALTH"
ok "health OK: $HEALTH"

# ── 3. Wait for IRC + NNTP to connect and seed messages ───────────────────────
step "Wait for seeded messages (up to 5 s)"
for i in $(seq 1 25); do
  sleep 0.2
  COUNT=$(curl -sf "${BASE}/api/state" -H "X-Spindle-Client: 1" \
    | python3 -c "import sys,json; d=json.load(sys.stdin); print(len(d.get('messages',[])))" 2>/dev/null || echo 0)
  if [[ "$COUNT" -ge 3 ]]; then break; fi
  if [[ $i -eq 25 ]]; then fail "no seeded messages after 5 s (got $COUNT)"; fi
done
ok "messages present: $COUNT"

# ── 4. Send a message ─────────────────────────────────────────────────────────
step "Send a message via API"
REQUEST_ID="demo$(date +%s%N | head -c 16)"
SEND_RESULT=$(curl -sf -X POST "${BASE}/api/messages" \
  -H "Content-Type: application/json" \
  -H "X-Spindle-Client: 1" \
  -d "{\"text\":\"Demo: reuse the idempotency key on every retry.\",\"request_id\":\"${REQUEST_ID}\"}")
MSG_ID=$(echo "$SEND_RESULT" | python3 -c "import sys,json; print(json.load(sys.stdin)['id'])" 2>/dev/null)
[[ -n "$MSG_ID" ]] || fail "send failed: $SEND_RESULT"
ok "sent message: $MSG_ID"

# ── 5. Resurrect a decision ───────────────────────────────────────────────────
step "Resurrect a decision"
OP_ID="op$(date +%s%N | head -c 16)"
RESURRECT=$(curl -sf -X POST "${BASE}/api/resurrect" \
  -H "Content-Type: application/json" \
  -H "X-Spindle-Client: 1" \
  -d "{\"operation_id\":\"${OP_ID}\",\"message_ids\":[\"${MSG_ID}\"],\"title\":\"Reuse idempotency key\",\"summary\":\"Always retry with the original key to prevent duplicate deploys.\"}")
ART_ID=$(echo "$RESURRECT" | python3 -c "import sys,json; print(json.load(sys.stdin)['id'])" 2>/dev/null)
[[ -n "$ART_ID" ]] || fail "resurrect failed: $RESURRECT"
ok "decision saved: $ART_ID"

# ── 6. Retry resurrect (idempotency check) ────────────────────────────────────
step "Retry resurrect with same operation_id (idempotency)"
RESURRECT2=$(curl -sf -X POST "${BASE}/api/resurrect" \
  -H "Content-Type: application/json" \
  -H "X-Spindle-Client: 1" \
  -d "{\"operation_id\":\"${OP_ID}\",\"message_ids\":[\"${MSG_ID}\"],\"title\":\"Reuse idempotency key\",\"summary\":\"Always retry with the original key to prevent duplicate deploys.\"}")
ART_ID2=$(echo "$RESURRECT2" | python3 -c "import sys,json; print(json.load(sys.stdin)['id'])" 2>/dev/null)
[[ "$ART_ID" == "$ART_ID2" ]] || fail "retry returned different ID: $ART_ID vs $ART_ID2"
ok "idempotent: same article ID returned"

# ── 7. Conflict check ─────────────────────────────────────────────────────────
step "Conflict: same operation_id, different title → 409"
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" -X POST "${BASE}/api/resurrect" \
  -H "Content-Type: application/json" \
  -H "X-Spindle-Client: 1" \
  -d "{\"operation_id\":\"${OP_ID}\",\"message_ids\":[\"${MSG_ID}\"],\"title\":\"Changed title\",\"summary\":\"Always retry with the original key to prevent duplicate deploys.\"}")
[[ "$HTTP_CODE" == "409" ]] || fail "expected 409 conflict, got $HTTP_CODE"
ok "conflict correctly returned 409"

# ── 8. Export ─────────────────────────────────────────────────────────────────
step "Export decision as Markdown"
EXPORT=$(curl -sf "${BASE}/api/export?id=$(python3 -c "import urllib.parse; print(urllib.parse.quote('${ART_ID}'))")" \
  -H "X-Spindle-Client: 1")
echo "$EXPORT" | grep -q "Message-ID" || fail "export missing Message-ID"
echo "$EXPORT" | grep -q "Reuse idempotency key" || fail "export missing subject"
ok "export contains Message-ID and subject"

# ── 9. Handoff + phone reply ───────────────────────────────────────────────────
step "Handoff + phone simulator reply"
HANDOFF=$(curl -sf -X POST "${BASE}/api/handoff" \
  -H "Content-Type: application/json" \
  -H "X-Spindle-Client: 1" \
  -d "{\"thread_id\":\"${ART_ID}\"}")
TICKET=$(echo "$HANDOFF" | python3 -c "import sys,json; print(json.load(sys.stdin)['id'])" 2>/dev/null)
[[ -n "$TICKET" ]] || fail "handoff failed: $HANDOFF"
ok "handoff ticket: $TICKET"

REPLY_ID="rpl$(date +%s%N | head -c 16)"
PHONE_REPLY=$(curl -sf -X POST "${BASE}/api/handoff/reply" \
  -H "Content-Type: application/json" \
  -H "X-Spindle-Client: 1" \
  -d "{\"ticket_id\":\"${TICKET}\",\"text\":\"Also handle the delayed-success receipt case.\",\"request_id\":\"${REPLY_ID}\"}")
REPLY_ART=$(echo "$PHONE_REPLY" | python3 -c "import sys,json; d=json.load(sys.stdin); print(d.get('id',''))" 2>/dev/null)
[[ -n "$REPLY_ART" ]] || fail "phone reply failed: $PHONE_REPLY"
ok "phone reply article: $REPLY_ART"

# ── 10. Revoke ────────────────────────────────────────────────────────────────
step "Revoke handoff ticket"
REVOKE=$(curl -sf -X POST "${BASE}/api/handoff/revoke" \
  -H "Content-Type: application/json" \
  -H "X-Spindle-Client: 1" \
  -d "{\"ticket_id\":\"${TICKET}\"}")
echo "$REVOKE" | grep -q '"revoked":true' || fail "revoke failed: $REVOKE"
ok "ticket revoked"

# ── 11. Verify archive still readable after revoke ───────────────────────────
step "Verify decision remains in archive after revoke"
STATE=$(curl -sf "${BASE}/api/state" -H "X-Spindle-Client: 1")
THREAD_COUNT=$(echo "$STATE" | python3 -c "import sys,json; print(len(json.load(sys.stdin).get('threads',[])))" 2>/dev/null)
[[ "$THREAD_COUNT" -ge 1 ]] || fail "no threads in state after revoke (got $THREAD_COUNT)"
ok "archive intact: $THREAD_COUNT thread(s)"

# ── 12. Restart recovery ──────────────────────────────────────────────────────
step "Restart recovery: kill server, restart, verify cache"
kill "$PID" 2>/dev/null; PID=""
sleep 0.5

"$BINARY" demo --addr "127.0.0.1:${PORT}" --data "$DATA_DIR" &
PID=$!
for i in $(seq 1 20); do
  sleep 0.3
  if curl -sf "${BASE}/api/health" > /dev/null 2>&1; then break; fi
  if [[ $i -eq 20 ]]; then fail "server did not restart within 6 s"; fi
done
ok "server restarted"

STATE2=$(curl -sf "${BASE}/api/state" -H "X-Spindle-Client: 1")
THREAD_COUNT2=$(echo "$STATE2" | python3 -c "import sys,json; print(len(json.load(sys.stdin).get('threads',[])))" 2>/dev/null)
[[ "$THREAD_COUNT2" -ge 1 ]] || fail "decision lost after restart (got $THREAD_COUNT2 threads)"
ok "decision survived restart: $THREAD_COUNT2 thread(s)"

# ── Summary ────────────────────────────────────────────────────────────────────
printf '\n\033[1;32m✓ All demo checks passed.\033[0m\n'
printf 'Article ID: %s\n' "$ART_ID"
printf 'Data dir:   %s (removed on exit)\n' "$DATA_DIR"

if ! $HEADLESS; then
  printf '\nTo run interactively:\n'
  printf '  spindle demo --tui\n'
  printf '\nTo record:\n'
  printf '  asciinema rec demo.cast -c "spindle demo --tui --data .spindle-demo"\n'
fi
