#!/bin/sh
# One-time owner setup for GitHub -> Azure deployment without a stored secret.
# Run it from YOUR logged-in `az` session (az login), with rights to create app
# registrations and to assign roles on the resource group. CI never runs it.
#
#   ./bootstrap.sh            # shows the plan, asks, then creates
#   ./bootstrap.sh --yes      # skip the question (still prints the plan)
#
# It creates, or reuses when they already exist:
#   - an Entra app registration and service principal "spindle-github-deploy"
#   - federated credentials for GitHub OIDC: the "production" environment and
#     refs/heads/master of the repository
#   - a Contributor role assignment scoped to the resource group only
# It prints the gh commands to run next. It prints no token or secret: none is
# created. Safe to re-run.
set -eu

REPO=${SPINDLE_REPO:-decionis/spindle}
RG=${SPINDLE_RG:-decionis-rg}
APP=${SPINDLE_APP_NAME:-spindle-github-deploy}
ROLE=${SPINDLE_ROLE:-Contributor}
ISSUER=https://token.actions.githubusercontent.com
AUDIENCE=api://AzureADTokenExchange

assume_yes=
case "${1:-}" in
  --yes | -y) assume_yes=1 ;;
  "") ;;
  *) echo "usage: $0 [--yes]" >&2; exit 2 ;;
esac

command -v az >/dev/null || { echo "az CLI not found" >&2; exit 1; }
az account show >/dev/null 2>&1 || { echo "not logged in: run 'az login' first" >&2; exit 1; }

# The subject GitHub puts in its OIDC token starts with a prefix that depends
# on the repository's settings: "repo:OWNER/REPO" by default, or the immutable
# form "repo:OWNER@OWNER_ID/REPO@REPO_ID". Read the real one, because Azure
# matches the subject exactly. SPINDLE_OIDC_PREFIX overrides it.
prefix=${SPINDLE_OIDC_PREFIX:-}
if [ -z "$prefix" ] && command -v gh >/dev/null; then
  prefix=$(gh api "repos/$REPO/actions/oidc/customization/sub" --jq '.sub_claim_prefix // empty' 2>/dev/null || true)
fi
if [ -z "$prefix" ]; then
  prefix="repo:$REPO"
  echo "note: could not read the OIDC subject prefix with gh; assuming $prefix" >&2
fi
case "$prefix" in
  repo:*) ;;
  *) echo "unexpected OIDC subject prefix: $prefix" >&2; exit 1 ;;
esac

sub=$(az account show --query id -o tsv)
tenant=$(az account show --query tenantId -o tsv)
subname=$(az account show --query name -o tsv)
az group show --name "$RG" --query id -o tsv >/dev/null 2>&1 || { echo "resource group $RG does not exist in subscription $subname" >&2; exit 1; }
scope="/subscriptions/$sub/resourceGroups/$RG"

cat <<EOF
Subscription:   $subname ($sub)
Tenant:         $tenant
Resource group: $RG (exists)

This will create, or reuse if present:
  1. Entra app registration + service principal   "$APP"
  2. Federated credential "github-production"     $prefix:environment:production
  3. Federated credential "github-master"         $prefix:ref:refs/heads/master
  4. Role assignment "$ROLE" for that principal    scope $scope
     (nothing outside $RG)
No client secret or certificate is created.
EOF
if [ -z "$assume_yes" ]; then
  printf 'Create these now? [y/N] '
  read -r answer
  case "$answer" in y | Y | yes | YES) ;; *) echo "Nothing created."; exit 0 ;; esac
fi

# 1. App registration and service principal.
app_id=$(az ad app list --display-name "$APP" --query "[0].appId" -o tsv)
if [ -z "$app_id" ]; then
  app_id=$(az ad app create --display-name "$APP" --query appId -o tsv)
  echo "created app registration $APP"
else
  echo "reusing app registration $APP"
fi
sp_id=$(az ad sp list --filter "appId eq '$app_id'" --query "[0].id" -o tsv)
if [ -z "$sp_id" ]; then
  sp_id=$(az ad sp create --id "$app_id" --query id -o tsv)
  echo "created service principal"
else
  echo "reusing service principal"
fi

# 2 and 3. Federated credentials (no secret involved).
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
ensure_credential() {
  name=$1
  subject=$2
  cat > "$tmp" <<JSON
{"name":"$name","issuer":"$ISSUER","subject":"$subject","audiences":["$AUDIENCE"]}
JSON
  have=$(az ad app federated-credential list --id "$app_id" --query "[?name=='$name'].subject" -o tsv)
  if [ "$have" = "$subject" ]; then
    echo "reusing federated credential $name"
  elif [ -n "$have" ]; then
    # An earlier run registered another subject (for example before the
    # repository used the immutable form). Correct it in place.
    # "name" cannot be changed by update, so it is left out here.
    cat > "$tmp" <<JSON
{"issuer":"$ISSUER","subject":"$subject","audiences":["$AUDIENCE"]}
JSON
    az ad app federated-credential update --id "$app_id" --federated-credential-id "$name" --parameters "$tmp" -o none
    echo "updated federated credential $name: $have -> $subject"
  else
    az ad app federated-credential create --id "$app_id" --parameters "$tmp" -o none
    echo "created federated credential $name"
  fi
}
ensure_credential github-production "$prefix:environment:production"
ensure_credential github-master "$prefix:ref:refs/heads/master"

# 4. Role, scoped to the resource group.
have=$(az role assignment list --assignee "$sp_id" --role "$ROLE" --scope "$scope" --query "[0].id" -o tsv)
if [ -z "$have" ]; then
  az role assignment create --assignee-object-id "$sp_id" --assignee-principal-type ServicePrincipal \
    --role "$ROLE" --scope "$scope" -o none
  echo "assigned $ROLE on $RG"
else
  echo "role already assigned"
fi

cat <<EOF

Done. Next, in a shell where 'gh' is logged in with admin rights on $REPO.
These identifiers are not secrets (that is why they are variables).

gh variable set AZURE_CLIENT_ID       --repo $REPO --body $app_id
gh variable set AZURE_TENANT_ID       --repo $REPO --body $tenant
gh variable set AZURE_SUBSCRIPTION_ID --repo $REPO --body $sub

# The VM needs an SSH public key because Azure requires one. Port 22 stays
# closed, so this key pair is never used. Make one, set the PUBLIC half, and
# delete the private half:
#   ssh-keygen -t ed25519 -N '' -C spindle-unused -f ./spindle-unused
#   gh variable set AZURE_ADMIN_SSH_PUBLIC_KEY --repo $REPO < ./spindle-unused.pub
#   rm ./spindle-unused ./spindle-unused.pub

# Optional: let CI create the DNS record when decionis.com is an Azure DNS zone
# in $RG. Skip this if DNS is elsewhere.
#   gh variable set AZURE_DNS_ZONE_NAME --repo $REPO --body decionis.com

# The production environment, limited to master:
printf '{"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}' \\
  | gh api --method PUT repos/$REPO/environments/production --input -
gh api --method POST repos/$REPO/environments/production/deployment-branch-policies -f name=master -f type=branch
# (the second call answers 422 "already exists" if you run it twice; that is fine)
EOF
