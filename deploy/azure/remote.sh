#!/bin/sh
# Operations on the Spindle gateway VM. CI and the owner run this through
# `az vm run-command invoke` (there is no SSH). It runs as root on the VM, from
# the repository checkout at /opt/spindle.
#
#   remote.sh first-setup HOST [EMAIL] get the certificate, create .env (once)
#   remote.sh migrate SHA             back up /data, upgrade the database, exit
#   remote.sh deploy SHA              pull images for SHA, start them, run smoke.sh
#   remote.sh rotate-token            replace the owner token (not printed)
#   remote.sh show-token              print the owner token. Owner only, never CI
#   remote.sh list-backups
#   remote.sh restore NAME            put a backup back (NAME from list-backups)
#   remote.sh rotate-internal-ca      reissue the 120-day internal CA
#
# Output is limited to fixed, non-secret lines because run-command output ends
# up in CI logs. Other command output goes to a private temporary file. The one
# exception is show-token.
set -eu
umask 077

# The defaults are the VM's paths; the overrides exist for testing.
REPO=${SPINDLE_REPO_DIR:-/opt/spindle}
J=$REPO/deploy/judge
DATA=${SPINDLE_DATA_DIR:-/data/spindle}
BACKUPS=${SPINDLE_BACKUP_DIR:-/data/backups}
PROVISIONED=${SPINDLE_PROVISIONED_FILE:-/var/lib/spindle-provisioned}
IMAGE=ghcr.io/decionis/spindle
KEEP=5

say() { printf '%s\n' "$*"; }
die() { say "$1"; exit 1; }
dc() { (cd "$J" && docker compose -f compose.yml -f ../azure/compose.azure.yml "$@"); }
need_sha() {
  case "${1:-}" in
    *[!0-9a-f]* | "") die "FAIL: argument must be a lowercase hex commit SHA" ;;
  esac
  [ "${#1}" -eq 40 ] || die "FAIL: argument must be a 40-character commit SHA"
}
need_env() { [ -f "$J/.env" ] || die "FAIL: $J/.env is missing; run first-setup first"; }
# set_env KEY VALUE: replace or add one line in .env without printing it.
set_env() {
  tmp=$(mktemp "$J/.env.XXXXXX")
  grep -v "^$1=" "$J/.env" > "$tmp" || true
  printf '%s=%s\n' "$1" "$2" >> "$tmp"
  chmod 600 "$tmp"
  mv "$tmp" "$J/.env"
}
# quiet CMD...: run, keep output in a private file, show it only on failure as
# a line count (never the content).
quiet() {
  log=$(mktemp)
  if "$@" > "$log" 2>&1; then
    rm -f "$log"
  else
    rc=$?
    say "FAIL: command failed (exit $rc): $1 (output withheld, $(wc -l < "$log") lines, kept in $log)"
    return "$rc"
  fi
}

cmd=${1:-}
[ -n "$cmd" ] && shift

case "$cmd" in
first-setup)
  host=${1:?usage: first-setup HOST [EMAIL]}
  email=${2:-}
  case "$host" in *[!A-Za-z0-9.-]*) die "FAIL: invalid host name" ;; esac
  case "$email" in *[!A-Za-z0-9.@+_-]*) die "FAIL: invalid email" ;; esac
  [ -f "$PROVISIONED" ] || die "FAIL: cloud-init has not finished; see /var/log/spindle-provision.log"
  # IMDS can return an empty publicIpAddress even with a public IP on the NIC.
  # Prefer the address the caller read from Azure's public-IP resource.
  mine=${SPINDLE_PUBLIC_IP:-}
  if [ -z "$mine" ]; then
    mine=$(curl -fsS --max-time 5 -H Metadata:true "http://169.254.169.254/metadata/instance/network/interface/0/ipv4/ipAddress/0/publicIpAddress?api-version=2021-02-01&format=text") || die "FAIL: cannot read this VM's public IP; set SPINDLE_PUBLIC_IP from az network public-ip show"
  fi
  [ -n "$mine" ] || die "FAIL: Azure metadata has no public IP; set SPINDLE_PUBLIC_IP from az network public-ip show"
  dns=$(getent ahostsv4 "$host" | awk 'NR==1{print $1}')
  [ "$dns" = "$mine" ] || die "FAIL: $host resolves to '${dns:-nothing}', this VM is $mine. Point the A record here first."
  say "ok   DNS $host -> $mine"
  if [ -n "$email" ]; then set -- --email "$email"; else set -- --register-unsafely-without-email; fi
  # The renewal hook needs the certificate copies and .env created below.
  # Skip directory hooks only for this initial issuance.
  quiet certbot certonly --standalone -d "$host" --agree-tos --no-eff-email --non-interactive --no-directory-hooks "$@"
  say "ok   certificate present for $host"
  quiet sh "$J/setup.sh" "$host" "/etc/letsencrypt/live/$host"
  quiet systemctl enable --now certbot.timer
  say "FIRST_SETUP_OK"
  ;;

migrate)
  sha=${1:-}; need_sha "$sha"; need_env
  # Compose resolves every image even for ps/stop/start. First setup has no
  # saved tag yet. This override does not recreate the old containers or
  # change .env; start below still restarts the existing gateway image.
  export SPINDLE_IMAGE_TAG="$sha"
  img=$IMAGE:$sha
  quiet docker pull -q "$img"
  say "ok   pulled image for $sha"
  was_running=$(dc ps --status running -q spindle 2>/dev/null) || die "FAIL: cannot inspect the gateway before migration"
  # The gateway holds a lock on /data. Stop it, so the copy is consistent and
  # migrate can open the database. Bring the old one back on any failure.
  restart_old() { [ -n "$was_running" ] && quiet dc start spindle || true; }
  trap restart_old EXIT
  if [ -n "$was_running" ]; then quiet dc stop spindle; say "ok   gateway stopped"; fi
  stamp=$(date -u +%Y%m%dT%H%M%SZ)
  mkdir -p "$BACKUPS/data-$stamp"
  cp -a "$DATA/." "$BACKUPS/data-$stamp/"
  say "backup: data-$stamp ($(find "$BACKUPS/data-$stamp" -type f | wc -l) files)"
  # Keep the newest $KEEP data-* backups.
  find "$BACKUPS" -maxdepth 1 -type d -name 'data-*' | sort | awk -v keep="$KEEP" '{a[NR]=$0} END{for(i=1;i<=NR-keep;i++)print a[i]}' | while read -r old; do rm -rf "$old"; done
  say "backup: keeping at most $KEEP"
  out=$(mktemp)
  if docker run --rm --network none --cap-drop ALL --security-opt no-new-privileges \
      -v "$DATA:/data" "$img" migrate --data /data > "$out" 2>&1; then
    grep -E '^migrate: ' "$out" || true
    rm -f "$out"
    say "MIGRATE_OK"
  else
    grep -E '^migrate: ' "$out" || true
    say "MIGRATE_FAIL (backup data-$stamp is untouched; old gateway restarted)"
    rm -f "$out"
    exit 1
  fi
  ;;

deploy)
  sha=${1:-}; need_sha "$sha"; need_env
  export SPINDLE_IMAGE_TAG="$sha"
  quiet dc pull -q spindle inn ergo
  say "ok   images pulled for $sha"
  # Ergo and INN are only created when missing. Recreating INN empties its news
  # spool (see deploy/judge/README.md), so a gateway deploy must not do that.
  quiet dc up -d --no-recreate ergo inn
  quiet dc up -d --no-deps spindle
  set_env SPINDLE_IMAGE_TAG "$sha"
  say "ok   gateway started on $sha"
  docker image prune -f > /dev/null 2>&1 || true
  out=$(mktemp)
  smoke_status=0
  (cd "$J" && sh ./smoke.sh) > "$out" 2>&1 || smoke_status=$?
  grep -E '^(ok   |PASS$|FAIL: )' "$out" || true
  if [ "$smoke_status" -eq 0 ] && grep -qx PASS "$out"; then rm -f "$out"; say "DEPLOY_OK $sha"; else rm -f "$out"; say "DEPLOY_FAIL $sha"; exit 1; fi
  ;;

rotate-token)
  need_env
  set_env SPINDLE_OWNER_TOKEN "$(openssl rand -hex 32)"
  quiet dc up -d --no-deps spindle
  say "ROTATE_OK: new token set, all old sessions and device links ended"
  ;;

show-token)
  need_env
  # Deliberate: this is how the owner reads the token without SSH.
  # shellcheck disable=SC1091
  (. "$J/.env" && printf 'SPINDLE_OWNER_TOKEN=%s\n' "$SPINDLE_OWNER_TOKEN")
  ;;

list-backups)
  find "$BACKUPS" -maxdepth 1 -type d \( -name 'data-*' -o -name 'pre-restore-*' \) | sort | sed 's|.*/||'
  ;;

restore)
  name=${1:?usage: restore NAME}
  case "$name" in data-[0-9]*Z) ;; *) die "FAIL: NAME must look like data-20260101T120000Z" ;; esac
  case "$name" in *[!0-9A-Za-z-]*) die "FAIL: invalid NAME" ;; esac
  [ -d "$BACKUPS/$name" ] || die "FAIL: no such backup"
  need_env
  quiet dc stop spindle || true
  stamp=$(date -u +%Y%m%dT%H%M%SZ)
  mv "$DATA" "$BACKUPS/pre-restore-$stamp"
  mkdir "$DATA"
  cp -a "$BACKUPS/$name/." "$DATA/"
  chown -R 65532:65532 "$DATA"
  chmod 700 "$DATA"
  quiet dc up -d --no-deps spindle
  say "RESTORE_OK: restored $name; the data it replaced is in pre-restore-$stamp"
  ;;

rotate-internal-ca)
  need_env
  # shellcheck disable=SC1091
  host=$(. "$J/.env" && printf '%s' "$SPINDLE_HOST")
  stamp=$(date -u +%Y%m%dT%H%M%SZ)
  mv "$J/certs/internal" "$J/certs/internal.old-$stamp"
  [ ! -f "$J/internal-ca.key" ] || mv "$J/internal-ca.key" "$J/internal-ca.key.old-$stamp"
  quiet sh "$J/setup.sh" "$host" "/etc/letsencrypt/live/$host"
  # INN is recreated, so its news spool starts empty; Spindle keeps its copy.
  quiet dc up -d --force-recreate ergo inn spindle
  say "ROTATE_CA_OK"
  ;;

*)
  die "usage: remote.sh first-setup|migrate|deploy|rotate-token|show-token|list-backups|restore|rotate-internal-ca"
  ;;
esac
