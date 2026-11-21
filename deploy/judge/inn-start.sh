#!/bin/sh
# INN2 for the judge deployment: TLS only, one authenticated reader/poster
# account, one group. The password comes from NNTP_PASSWORD (set by setup.sh
# in .env) and is stored only as a SHA-512 crypt hash.
set -eu
: "${NNTP_PASSWORD:?NNTP_PASSWORD is required}"
sed -i -E '/^(pathhost|domain|organization|tlscertfile|tlskeyfile|nnrpdloadlimit):/d' /etc/news/inn.conf
cat >> /etc/news/inn.conf <<'EOF'
pathhost: inn
domain: spindle.judge
organization: "Spindle judge demo"
tlscertfile: /etc/news/judge.pem
tlskeyfile: /etc/news/judge.key
nnrpdloadlimit: 0
EOF
cp /certs/server.key /etc/news/judge.key
cp /certs/server.pem /etc/news/judge.pem
chown news:news /etc/news/judge.key
chmod 640 /etc/news/judge.key
cat > /etc/news/readers.conf <<'EOF'
auth authenticated {
    hosts: "*"
    auth: "ckpasswd -f /etc/news/judge.passwd"
    require_encryption: true
}
access authenticated {
    users: "spindle"
    newsgroups: "spindle.decisions"
    access: "RP"
}
EOF
printf 'spindle:%s\n' "$(printf '%s' "$NNTP_PASSWORD" | openssl passwd -6 -stdin)" > /etc/news/judge.passwd
unset NNTP_PASSWORD
chown news:news /etc/news/judge.passwd
chmod 640 /etc/news/judge.passwd
chown -R news:news /var/spool/news /var/lib/news
mkdir -p /run/news
chown news:news /run/news
runuser -u news -- /usr/lib/news/bin/rc.news start
for attempt in 1 2 3 4 5 6 7 8 9 10; do
  if runuser -u news -- /usr/lib/news/bin/ctlinnd newgroup spindle.decisions y; then break; fi
  sleep 1
done
exec /usr/lib/news/bin/nnrpd -D -f -S -p 563
