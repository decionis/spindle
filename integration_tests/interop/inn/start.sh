#!/bin/sh
set -eu
# Ephemeral integration server, with a test-only password. The only published
# listener is TLS and is bound to loopback by Compose.
sed -i -E '/^(pathhost|domain|organization|tlscertfile|tlskeyfile|nnrpdloadlimit):/d' /etc/news/inn.conf
cat >> /etc/news/inn.conf <<'EOF'
pathhost: inn.spindle.test
domain: spindle.test
organization: "Spindle interoperability test"
tlscertfile: /etc/news/integration.pem
tlskeyfile: /etc/news/integration.key
nnrpdloadlimit: 0
EOF
cp /certs/server.key /etc/news/integration.key
cp /certs/server.pem /etc/news/integration.pem
chown news:news /etc/news/integration.key
chmod 640 /etc/news/integration.key
cat > /etc/news/readers.conf <<'EOF'
auth authenticated {
    hosts: "*"
    auth: "ckpasswd -f /etc/news/test.passwd"
    require_encryption: true
}
access authenticated {
    users: "spindle"
    newsgroups: "spindle.decisions"
    access: "RP"
}
EOF
printf 'spindle:%s\n' "$(openssl passwd -6 spindle-integration-only)" > /etc/news/test.passwd
chown news:news /etc/news/test.passwd
chmod 640 /etc/news/test.passwd
mkdir -p /run/news
chown news:news /run/news
runuser -u news -- /usr/lib/news/bin/rc.news start
for attempt in 1 2 3 4 5 6 7 8 9 10; do
    if runuser -u news -- /usr/lib/news/bin/ctlinnd newgroup spindle.decisions y; then break; fi
    sleep 1
done
exec /usr/lib/news/bin/nnrpd -D -f -S -p 563
