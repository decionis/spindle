#!/bin/sh
set -eu
ln -s /ircd-bin/languages /ircd/languages
cp /ircd-bin/default.yaml /ircd/ircd.yaml
sed -i 's|cert: fullchain.pem|cert: /certs/server.pem|; s|key: privkey.pem|key: /certs/server.key|' /ircd/ircd.yaml
sed -i '/^        ":6667":/d' /ircd/ircd.yaml
/ircd-bin/ergo initdb --conf /ircd/ircd.yaml
exec /ircd-bin/ergo run --conf /ircd/ircd.yaml
