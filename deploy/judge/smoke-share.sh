#!/bin/sh
# Check one live terminal share with two viewers against a running judge
# deployment, through the hosted gateway (HTTPS, owner sign-in, CSRF, Secure
# cookies). Run it after smoke.sh.
#
#   ./smoke-share.sh                        # uses SPINDLE_HOST and SPINDLE_OWNER_TOKEN from .env
#   ./smoke-share.sh /path/to/env           # read them from another env file
#   SMOKE_CACERT=ca.pem ./smoke-share.sh    # trust a private CA for the public certificate (CI)
#
# The owner token goes to curl on stdin. Viewer link codes are written only to
# files in a private temporary directory (mode 600), never to argv or output.
set -eu
umask 077
envfile=${1:-"$(dirname "$0")/.env"}
[ -f "$envfile" ] || { echo "no env file at $envfile; run ./setup.sh first" >&2; exit 1; }
# shellcheck disable=SC1090
. "$envfile"
base="https://$SPINDLE_HOST"
tmp=$(mktemp -d)
pids=""
share=""
csrf=""
stopped=""

fail() { echo "FAIL: $*" >&2; exit 1; }
cleanup() {
  for p in $pids; do kill "$p" 2>/dev/null || true; done
  # Free the gateway's one share slot if a check failed before the stop step.
  if [ -n "$share" ] && [ -z "$stopped" ] && [ -n "$csrf" ]; then
    c -c "$tmp/owner" -b "$tmp/owner" -X POST -H "X-Spindle-CSRF: $csrf" -o /dev/null "$base/api/shares/$share/stop" 2>/dev/null || true
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 1' INT TERM HUP

# c: curl with the hosted-mode headers; extra arguments follow.
c() { curl -sS --max-time 15 ${SMOKE_CACERT:+--cacert "$SMOKE_CACERT"} -H "Origin: $base" -H "X-Spindle-Client: 1" "$@"; }
oc() { c -c "$tmp/owner" -b "$tmp/owner" -H "X-Spindle-CSRF: $csrf" "$@"; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }

# have FILE KIND SECONDS [TEXT]: wait until the SSE file holds a frame whose
# text contains TEXT (KIND frame), or an ended event (KIND ended, which prints
# its reason).
have() {
  python3 - "$@" <<'PY'
import json, sys, time
path, kind, secs = sys.argv[1], sys.argv[2], float(sys.argv[3])
text = sys.argv[4] if len(sys.argv) > 4 else ""
end = time.time() + secs
while True:
    try:
        lines = open(path, encoding="utf-8", errors="replace").read().splitlines()
    except OSError:
        lines = []
    for ln in lines:
        if not ln.startswith("data: "):
            continue
        try:
            ev = json.loads(ln[6:])
        except ValueError:
            continue
        if kind == "frame" and ev.get("frame") and text in json.dumps(ev["frame"]):
            sys.exit(0)
        if kind == "ended" and ev.get("ended"):
            print(ev["ended"]["reason"])
            sys.exit(0)
    if time.time() > end:
        sys.exit(1)
    time.sleep(0.05)
PY
}

# Wait for the gateway, then sign in. The token is read from the env file and
# piped to curl; the CSRF value is kept in a shell variable only.
i=0
until c -o /dev/null -f "$base/api/health" 2>/dev/null; do
  i=$((i + 1)); [ $i -lt 90 ] || fail "gateway not reachable at $base after 90 s"; sleep 1
done
csrf=$(printf '{"token":"%s"}' "$SPINDLE_OWNER_TOKEN" | c -c "$tmp/owner" -b "$tmp/owner" -X POST -H 'Content-Type: application/json' --data-binary @- "$base/api/login" | json 'd["csrf"]')
[ -n "$csrf" ] || fail "owner sign-in failed"
echo "ok   owner signed in"

before=$(oc "$base/api/recordings" | json 'len(d["recordings"])')

# Create the share and two one-use links.
share=$(oc -X POST -H 'Content-Type: application/json' -d '{"cols":80,"rows":24}' "$base/api/shares" | json 'd["id"]')
[ -n "$share" ] || fail "share was not created"
echo "ok   share created"
newlink() { # newlink FILE: write a fresh code to FILE
  oc -X POST "$base/api/shares/$share/links" | json 'd["url"].split("code=",1)[1]' > "$1"
  [ -s "$1" ] || fail "no viewing link was issued"
}
newlink "$tmp/code1"
newlink "$tmp/code2"
echo "ok   two one-use links issued"

# redeem N CODEFILE: exchange a code with the viewer jar N; sets $status and
# leaves the reply in $tmp/reply.
redeem() {
  status=$(python3 -c 'import json,sys; print(json.dumps({"code": open(sys.argv[1]).read().strip()}))' "$2" |
    c -c "$tmp/jar$1" -b "$tmp/jar$1" -X POST -H 'Content-Type: application/json' --data-binary @- -o "$tmp/reply" -w '%{http_code}' "$base/api/share-session")
}

for n in 1 2; do
  redeem "$n" "$tmp/code$n"
  [ "$status" = 200 ] || fail "viewer $n could not exchange its link (HTTP $status)"
  : > "$tmp/watch$n"
  curl -sSN --max-time 30 ${SMOKE_CACERT:+--cacert "$SMOKE_CACERT"} -b "$tmp/jar$n" -H "Origin: $base" -o "$tmp/watch$n" "$base/api/shares/$share/watch" 2>/dev/null &
  pids="$pids $!"
done
echo "ok   two viewers exchanged their links and are watching"

# Post output with a unique marker; both viewers must receive a frame with it.
marker="SMOKE-$(python3 -c 'import secrets; print(secrets.token_hex(6))')"
code=$(printf 'judge share check\r\n%s\r\n' "$marker" | oc -X POST --data-binary @- -o /dev/null -w '%{http_code}' "$base/api/shares/$share/output")
[ "$code" = 204 ] || fail "output was refused (HTTP $code)"
for n in 1 2; do
  have "$tmp/watch$n" frame 10 "$marker" || fail "viewer $n did not receive a frame with the marker"
done
echo "ok   both viewers received the marker in a rendered frame"

# S14: a used code is refused with its reason, a fresh link still works.
for n in 1 2; do
  redeem "$n" "$tmp/code$n"
  [ "$status" = 410 ] && [ "$(json 'd["reason"]' < "$tmp/reply")" = used ] || fail "reused code $n gave HTTP $status, want 410 with reason used"
done
echo "ok   reused codes refused as already used"
newlink "$tmp/code3"
redeem 3 "$tmp/code3"
[ "$status" = 200 ] || fail "a third viewer was refused (HTTP $status) with two watching"
echo "ok   third viewer accepted while two are watching"

# S15 from outside: the viewer jar's cookie is scoped to the watch path, and
# even when the cookie is forced onto owner routes the gateway refuses it.
python3 - "$tmp/jar1" "/api/shares/$share/watch" <<'PY' || fail "viewer cookie is not limited to the watch path"
import sys
rows = [l.split("\t") for l in open(sys.argv[1]).read().splitlines() if l.strip() and (not l.startswith("#") or l.startswith("#HttpOnly_"))]
paths = {r[2] for r in rows if len(r) >= 7}
sys.exit(0 if paths == {sys.argv[2]} and all(r[3] == "TRUE" for r in rows if len(r) >= 7) else 1)
PY
echo "ok   viewer cookie is Secure and limited to the watch path"
for route in "POST /api/shares/$share/output" "GET /api/state"; do
  method=${route% *}; path=${route#* }; body=""
  [ "$method" = POST ] && body=x
  code=$(c -b "$tmp/jar1" -X "$method" ${body:+-d "$body"} -o /dev/null -w '%{http_code}' "$base$path")
  case $code in 401|403) ;; *) fail "$route with the viewer jar gave HTTP $code, want 401 or 403" ;; esac
  # Force the cookie onto the route through a curl config on stdin.
  code=$(python3 -c '
import sys
for l in open(sys.argv[1]).read().splitlines():
    f = l.replace("#HttpOnly_", "", 1).split("\t")
    if len(f) >= 7:
        print("header = \"Cookie: %s=%s\"" % (f[5], f[6]))' "$tmp/jar1" |
    c -K - -X "$method" ${body:+-d "$body"} -o /dev/null -w '%{http_code}' "$base$path")
  case $code in 401|403) ;; *) fail "$route with the viewer cookie forced on gave HTTP $code, want 401 or 403" ;; esac
done
echo "ok   viewer refused on owner output and /api/state"

# Stop with the "exited" reason; both viewers must end with its fixed text.
oc -X POST -H 'Content-Type: application/json' -d '{"reason":"exited"}' -o /dev/null -f "$base/api/shares/$share/stop" || fail "stop was refused"
stopped=1
for n in 1 2; do
  reason=$(have "$tmp/watch$n" ended 2) || fail "viewer $n got no ended event within 2 s"
  [ "$reason" = "The command exited." ] || fail "viewer $n ended with \"$reason\", want \"The command exited.\""
done
echo "ok   both viewers ended with \"The command exited.\" within 2 s"

# S18: a live share is not recorded.
after=$(oc "$base/api/recordings" | json 'len(d["recordings"])')
[ "$after" = "$before" ] || fail "recordings went from $before to $after"
echo "ok   nothing was recorded"

oc -X POST -o /dev/null "$base/api/logout"
echo "PASS"
