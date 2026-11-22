#!/bin/sh
# Run a deployment operation through Azure without exposing private VM output.
# Azure run-command can exit successfully even when the guest script fails,
# so require the operation's exact success marker as well.
set -eu

operation=${1:-}
sha=${2:-}
case "$operation" in
  migrate) expected=MIGRATE_OK ;;
  deploy) expected="DEPLOY_OK $sha" ;;
  *) echo "usage: $0 migrate|deploy SHA" >&2; exit 2 ;;
esac
case "$sha" in
  *[!0-9a-f]* | "") echo "expected a lowercase hex commit SHA" >&2; exit 2 ;;
esac
[ "${#sha}" -eq 40 ] || { echo "expected a 40-character commit SHA" >&2; exit 2; }

# A successful ARM deployment only means the VM is running. cloud-init can
# still be installing Docker or cloning /opt/spindle. Wait before using it.
script="set -eu
timeout 600 cloud-init status --wait >/dev/null 2>&1 || { echo 'FAIL: cloud-init did not complete successfully; see /var/log/cloud-init-output.log'; exit 1; }
[ -f /var/lib/spindle-provisioned ] || { echo 'FAIL: Spindle provisioning did not complete; see /var/log/spindle-provision.log'; exit 1; }
cd /opt/spindle
git fetch --quiet origin $sha
git checkout --quiet --detach $sha
sh deploy/azure/remote.sh $operation $sha"

msg=$(az vm run-command invoke \
  --resource-group "${AZURE_RESOURCE_GROUP:?}" --name "${AZURE_VM_NAME:?}" \
  --command-id RunShellScript --scripts "$script" --query 'value[0].message' -o tsv)
# No unfiltered stdout/stderr from the VM reaches the Actions log.
printf '%s\n' "$msg" | grep -E '^(ok   |backup: |migrate: |PASS$|MIGRATE_|DEPLOY_|FAIL: )' || true
if ! printf '%s\n' "$msg" | grep -Fxq "$expected"; then
  echo "::error::VM $operation did not report $expected. Check the VM provisioning and private command logs."
  exit 1
fi
