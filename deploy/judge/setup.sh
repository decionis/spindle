#!/bin/sh
# Prepare secrets and certificates for the judge deployment. Run on the host,
# in this directory, before `docker compose up`. Safe to re-run: it never
# overwrites an existing .env or internal CA.
#
#   ./setup.sh judge.example.com /etc/letsencrypt/live/judge.example.com
#
# Argument 1: the public DNS name judges will open (must resolve to this host).
# Argument 2: a directory holding fullchain.pem and privkey.pem for that name.
set -eu
cd "$(dirname "$0")"
host="${1:?usage: ./setup.sh HOSTNAME CERT_DIR}"
certdir="${2:?usage: ./setup.sh HOSTNAME CERT_DIR}"
case "$host" in *[!A-Za-z0-9.-]*) echo "invalid hostname: $host" >&2; exit 1 ;; esac
umask 077

if [ ! -f .env ]; then
  {
    echo "SPINDLE_HOST=$host"
    echo "SPINDLE_OWNER_TOKEN=$(openssl rand -hex 32)"
    echo "SPINDLE_NNTP_PASSWORD=$(openssl rand -hex 24)"
  } > .env
  echo "Wrote .env (mode 600). The owner token in it is the judges' sign-in secret."
else
  echo ".env exists; keeping it."
fi

mkdir -p certs/internal certs/public
# umask 077 above makes these folders root-only. The containers run as other
# users and must be able to enter them; file modes below still guard the keys.
chmod 755 certs certs/internal certs/public
if [ ! -f certs/internal/ca.pem ]; then
  openssl req -x509 -newkey rsa:3072 -nodes -days 120 -subj /CN=spindle-judge-internal-ca \
    -keyout certs/internal/ca.key -out certs/internal/ca.pem 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -subj /CN=spindle-protocols \
    -keyout certs/internal/server.key -out certs/internal/server.csr 2>/dev/null
  printf 'subjectAltName=DNS:ergo,DNS:inn\nextendedKeyUsage=serverAuth\n' > certs/internal/ext.cnf
  openssl x509 -req -in certs/internal/server.csr -CA certs/internal/ca.pem -CAkey certs/internal/ca.key \
    -CAcreateserial -days 120 -extfile certs/internal/ext.cnf -out certs/internal/server.pem 2>/dev/null
  rm -f certs/internal/server.csr certs/internal/ext.cnf certs/internal/ca.srl
  # Only the CA certificate and the server pair are mounted. The CA key stays
  # on the host; delete it if you never need to reissue.
  chmod 644 certs/internal/ca.pem certs/internal/server.pem
  # Ergo and INN read this key as their own users inside the containers. It is
  # valid only for the internal names "ergo" and "inn".
  chmod 644 certs/internal/server.key
  mv certs/internal/ca.key ./internal-ca.key
  echo "Created the internal CA and the ergo/inn certificate (valid 120 days)."
fi

cp "$certdir/fullchain.pem" certs/public/fullchain.pem
cp "$certdir/privkey.pem" certs/public/privkey.pem
chmod 644 certs/public/fullchain.pem
# The gateway runs as uid 65532 (distroless nonroot) and must read the key.
if [ "$(id -u)" = 0 ]; then
  chown 65532:65532 certs/public/privkey.pem certs/public/fullchain.pem
  chmod 600 certs/public/privkey.pem
else
  chmod 644 certs/public/privkey.pem
  echo "Not root: privkey.pem is world-readable on this host. Re-run as root to restrict it to the gateway user."
fi
echo "Public certificate copied. Next: docker compose up -d --build"
