#!/bin/sh
# Check a running judge deployment end to end:
#   anonymous access is refused, the owner can sign in, IRC and NNTP are
#   online, and one message becomes one saved NNTP decision.
#
#   ./smoke.sh                       # uses SPINDLE_HOST and SPINDLE_OWNER_TOKEN from .env
#   SMOKE_CACERT=ca.pem ./smoke.sh   # trust a private CA for the public certificate (CI)
#
# The token is read from .env and passed to curl on stdin, never on the
# command line, so it does not appear in the process list or logs.
set -eu
cd "$(dirname "$0")"
[ -f .env ] || { echo "no .env; run ./setup.sh first" >&2; exit 1; }
# shellcheck disable=SC1091
. ./.env
base="https://$SPINDLE_HOST"
jar=$(mktemp)
trap 'rm -f "$jar"' EXIT
set -- -sS --max-time 15 -c "$jar" -b "$jar" -H "Origin: $base" -H "X-Spindle-Client: 1"
[ -n "${SMOKE_CACERT:-}" ] && set -- "$@" --cacert "$SMOKE_CACERT"
fail() { echo "FAIL: $*" >&2; exit 1; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }

# The gateway opens HTTPS only after it has connected to IRC and NNTP. Docker
# accepts connections before that and drops them, so wait for /api/health.
i=0
until curl "$@" -o /dev/null -f "$base/api/health" 2>/dev/null; do
  i=$((i + 1)); [ $i -lt 90 ] || fail "gateway not reachable at $base after 90 s"; sleep 1
done
echo "ok   gateway reachable"

code=$(curl "$@" -o /dev/null -w '%{http_code}' "$base/api/state")
[ "$code" = 401 ] || fail "anonymous /api/state returned $code, want 401"
echo "ok   anonymous access refused"

csrf=$(printf '{"token":"%s"}' "$SPINDLE_OWNER_TOKEN" | curl "$@" -X POST -H 'Content-Type: application/json' --data-binary @- "$base/api/login" | json 'd["csrf"]')
[ -n "$csrf" ] || fail "owner sign-in failed"
echo "ok   owner signed in"

i=0
until curl "$@" "$base/api/state" | json 'd["irc_online"] and d["nntp_online"]' | grep -qx True; do
  i=$((i + 1)); [ $i -lt 60 ] || fail "IRC and NNTP not both online after 60 s"; sleep 1
done
echo "ok   IRC and NNTP online"

rid=$(python3 -c 'import secrets; print(secrets.token_hex(8))')
msg=$(curl "$@" -X POST -H 'Content-Type: application/json' -H "X-Spindle-CSRF: $csrf" \
  -d "{\"text\":\"Judge smoke test: keep the retry key.\",\"request_id\":\"$rid\"}" "$base/api/messages" | json 'd["id"]')
[ -n "$msg" ] || fail "message was not sent"
echo "ok   message sent with server ID $msg"

body=$(python3 -c 'import json,sys,secrets; print(json.dumps({"operation_id":"smoke"+secrets.token_hex(8),"message_ids":[sys.argv[1]],"title":"Judge smoke decision","summary":"Saved through the deployed gateway."}))' "$msg")
article=$(curl "$@" -X POST -H 'Content-Type: application/json' -H "X-Spindle-CSRF: $csrf" -d "$body" "$base/api/resurrect" | json 'd["id"]')
[ -n "$article" ] || fail "decision was not saved"
echo "ok   decision saved as $article"

curl "$@" -X POST -H "X-Spindle-CSRF: $csrf" -o /dev/null "$base/api/logout"
echo "PASS"
