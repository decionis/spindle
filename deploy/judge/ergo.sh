#!/bin/sh
# Ergo with its default configuration, the TLS listener only, and the private
# internal certificate. No plaintext listener is opened.
set -eu
ln -sf /ircd-bin/languages /ircd/languages
if [ ! -f /ircd/ircd.yaml ]; then
  cp /ircd-bin/default.yaml /ircd/ircd.yaml
  sed -i 's|cert: fullchain.pem|cert: /certs/server.pem|; s|key: privkey.pem|key: /certs/server.key|' /ircd/ircd.yaml
  sed -i '/^        ":6667":/d' /ircd/ircd.yaml
fi
[ -f /ircd/ircd.db ] || /ircd-bin/ergo initdb --conf /ircd/ircd.yaml
exec /ircd-bin/ergo run --conf /ircd/ircd.yaml
