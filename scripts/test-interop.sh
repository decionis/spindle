#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
SPINDLE_INTEROP_DIR=$(mktemp -d)
export SPINDLE_INTEROP_DIR
project="spindle-interop-$$"
compose=(docker compose -p "$project" -f integration_tests/interop/compose.yml)
cleanup() {
  "${compose[@]}" down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$SPINDLE_INTEROP_DIR"
}
trap cleanup EXIT
openssl req -x509 -newkey rsa:2048 -nodes -days 1 \
  -keyout "$SPINDLE_INTEROP_DIR/server.key" -out "$SPINDLE_INTEROP_DIR/server.pem" \
  -subj /CN=spindle-integration \
  -addext 'subjectAltName=IP:127.0.0.1' >/dev/null 2>&1
"${compose[@]}" up --build -d
export SPINDLE_TEST_IRC="ircs://$("${compose[@]}" port ergo 6697)"
export SPINDLE_TEST_NNTP="nntps://$("${compose[@]}" port inn 563)"
export SPINDLE_TEST_CA="$SPINDLE_INTEROP_DIR/server.pem"
if ! go test -tags=interop ./integration_tests -run TestIndependentServers -count=1 -v -timeout 90s; then
  "${compose[@]}" logs --tail 60
  exit 1
fi
