#!/usr/bin/env bash
# Time a clean install to the first saved decision (requirement R16).
#
# Usage:
#   bash scripts/measure-install.sh                  # clone this repo's HEAD and build with empty Go caches
#   bash scripts/measure-install.sh --source URL     # clone and build another repository or tag
#   bash scripts/measure-install.sh --binary PATH    # time an already installed binary (Homebrew, .deb, ...)
#
# The script measures machine time only: install, gateway start, and one
# decision saved through the HTTP API. It does not measure a person reading
# the README or finding the controls. Record that separately in an observed
# session (docs/evidence/README.md). Results go to stdout as key=value lines.

set -euo pipefail

MODE=source
SOURCE="$(cd "$(dirname "$0")/.." && pwd)"
BINARY=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --source) SOURCE="$2"; shift 2 ;;
    --binary) MODE=binary; BINARY="$2"; shift 2 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

WORK="$(mktemp -d)"
PID=""
cleanup() {
  if [[ -n "$PID" ]]; then kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; fi
  chmod -R u+w "$WORK" 2>/dev/null || true
  rm -rf "$WORK"
}
trap cleanup EXIT

now() { python3 -c 'import time; print(time.monotonic())'; }
ms() { python3 -c "print(round(($2 - $1) * 1000))"; }
fail() { echo "result=FAIL" ; echo "error=$*"; exit 1; }

echo "date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "machine=$(uname -sm)"
echo "mode=$MODE"

T0=$(now)
if [[ "$MODE" == source ]]; then
  command -v go >/dev/null || fail "Go is not installed"
  echo "go=$(go env GOVERSION)"
  git clone -q --depth 1 "file://$SOURCE" "$WORK/src" 2>/dev/null || git clone -q --depth 1 "$SOURCE" "$WORK/src" || fail "clone failed"
  # Empty caches so dependency download and compilation are both counted.
  ( cd "$WORK/src" && GOMODCACHE="$WORK/gomod" GOCACHE="$WORK/gocache" CGO_ENABLED=0 go build -o "$WORK/spindle" ./cmd/spindle ) || fail "build failed"
  BINARY="$WORK/spindle"
fi
[[ -x "$BINARY" ]] || fail "binary not found: $BINARY"
T1=$(now)
echo "version=$("$BINARY" version)"
echo "install_ms=$(ms "$T0" "$T1")"

"$BINARY" demo --addr 127.0.0.1:0 --data "$WORK/data" > "$WORK/gateway.log" 2>&1 &
PID=$!
BASE=""
for _ in $(seq 1 100); do
  sleep 0.1
  kill -0 "$PID" 2>/dev/null || fail "gateway exited: $(tail -3 "$WORK/gateway.log")"
  BASE=$(python3 -c 'import re,sys; m=re.search(r"\"workspace\":\s*\"([^\"]+)/app\"", open(sys.argv[1]).read()); print(m.group(1) if m else "")' "$WORK/gateway.log")
  if [[ -n "$BASE" ]] && curl -sf "$BASE/api/health" >/dev/null; then break; fi
  BASE=""
done
[[ -n "$BASE" ]] || fail "gateway not ready within 10 s"
T2=$(now)
echo "start_ms=$(ms "$T1" "$T2")"

MSG=""
for _ in $(seq 1 50); do
  # The demo seeds three sample messages over IRC; wait until all have arrived.
  MSG=$(curl -sf "$BASE/api/state" -H "X-Spindle-Client: 1" | python3 -c 'import sys,json; m=json.load(sys.stdin).get("messages") or []; print(m[-1]["id"] if len(m) >= 3 else "")' 2>/dev/null || true)
  [[ -n "$MSG" ]] && break
  sleep 0.1
done
[[ -n "$MSG" ]] || fail "no sample messages"
OP="install$(python3 -c 'import secrets; print(secrets.token_hex(8))')"
BODY=$(python3 -c 'import json,sys; print(json.dumps({"operation_id":sys.argv[1],"message_ids":[sys.argv[2]],"title":"First decision","summary":"Saved by the install timing script."}))' "$OP" "$MSG")
ART=$(curl -sf -X POST "$BASE/api/resurrect" -H "Content-Type: application/json" -H "X-Spindle-Client: 1" -d "$BODY" | python3 -c 'import sys,json; print(json.load(sys.stdin).get("id",""))' || true)
[[ -n "$ART" ]] || fail "decision was not saved"
T3=$(now)
echo "first_decision_ms=$(ms "$T2" "$T3")"
echo "total_ms=$(ms "$T0" "$T3")"
echo "result=PASS"
