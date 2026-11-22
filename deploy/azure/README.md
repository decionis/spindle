# Host Spindle on Azure

This runs the [judge stack](../judge/README.md) (gateway, Ergo, INN2) on one Azure VM at `https://spindle.decionis.com`. GitHub Actions deploys every push to `master`. Nothing here has been run against a real Azure subscription yet; see [What was not tested](#what-was-not-tested).

## Architecture

| Part | What | Why |
| --- | --- | --- |
| VM `spindle-vm` | Ubuntu 24.04 LTS, `Standard_B2als_v2` (2 vCPU, 4 GiB; parameter `vmSize`, or repository variable `AZURE_VM_SIZE`), Docker + compose plugin | The gateway keeps SQLite. Azure Files (Container Apps, ACI, App Service) is an SMB share, where SQLite locking is unsafe. |
| Data disk `spindle-data` | 32 GiB Standard SSD, mounted at `/data`, a separate resource | Delete and rebuild the VM without losing `/data`. The gateway's database is `/data/spindle`, backups are `/data/backups`. |
| Public IP `spindle-ip` | Standard SKU, static | The DNS record points here. |
| NSG `spindle-nsg` | Inbound 443 and 80 from anywhere. No rule for 22. | 80 is used only by certbot for issue and renewal. Nobody can SSH in; the owner and CI use `az vm run-command`. |
| Images | `ghcr.io/decionis/spindle` and `ghcr.io/decionis/spindle-inn`, tagged with the commit SHA and `master` | Built in CI. `compose.azure.yml` uses them, pinned by `SPINDLE_IMAGE_TAG`. |
| Certificate | Let's Encrypt via certbot (standalone, port 80), renewed by certbot's timer | The renewal hook copies the files into `deploy/judge/certs/public` and restarts the gateway. |
| CI login | GitHub OIDC to an Entra app, no client secret | Variables `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID`. Environment `production`, limited to `master`. |
| Secrets | `deploy/judge/.env` on the VM, mode 600 | `setup.sh` creates the owner token and NNTP password there. CI never sees them. |

Files: `main.bicep`, `main.parameters.json` (no secrets), `cloud-init.yaml`, `compose.azure.yml`, `remote.sh` (everything that runs on the VM), `bootstrap.sh` (one-time owner setup). The workflow is `.github/workflows/deploy.yml`, separate from `test.yml` so a deploy problem cannot block a release.

## When a VM size is not available

`infra` can fail with `SkuNotAvailable`: the region has no capacity for that size (on 22 November 2026, `Standard_B2s` in Central US). Nothing is created when this happens. List the sizes your subscription can use there, then set a repository variable and re-run Deploy:

```sh
az vm list-skus --location centralus --size Standard_B2 --resource-type virtualMachines \
  --query "[?length(restrictions)==\`0\`].name" -o tsv
gh variable set AZURE_VM_SIZE -R decionis/spindle --body Standard_B2als_v2
# or another region for the VM (the resource group stays where it is):
gh variable set AZURE_LOCATION -R decionis/spindle --body eastus2
```

Pick a size with at least 2 vCPU and 4 GiB that supports Generation 2 images. Changing the size of an existing VM restarts it; changing the region of an existing VM is not supported by this template, so delete the VM and its OS disk first and keep the data disk only if it is in the new region.

## Monthly cost (an estimate)

Pay-as-you-go list prices from the [Azure Retail Prices API](https://prices.azure.com/api/retail/prices), read on 2026-11-22. The VM price is for Central US, the region of `decionis-rg`; the other rows are East US. Prices differ by region and change; your bill and any agreement discounts will differ.

| Item | Price | Per month (730 h) |
| --- | --- | --- |
| `Standard_B2als_v2` Linux, Central US | $0.0425 / h | $31.03 |
| Standard static public IP | $0.006 / h | $4.38 |
| OS disk, Standard SSD E4 (32 GiB) | $2.40 / month | $2.40 |
| Data disk, Standard SSD E4 (32 GiB) | $2.40 / month | $2.40 |
| Azure DNS zone, only if you use one | about $0.50 / month | $0.50 |
| **Total** | | **about $40** |

Outbound traffic and disk operations are extra and small for this use. Stopping the VM (deallocating) stops the VM charge; the IP and disks still bill.

## One-time setup, in order

You need: `az` logged in (`az login`) with rights to create app registrations and role assignments on `decionis-rg`, and `gh` logged in with admin rights on `decionis/spindle`.

1. **Create the GitHub-to-Azure trust.** From a checkout:

   ```sh
   deploy/azure/bootstrap.sh
   ```

   It prints what it will create, asks, then creates the app registration `spindle-github-deploy`, federated credentials for `environment:production` and `refs/heads/master` (it reads the repository's OIDC subject prefix with `gh`, because this repository uses GitHub's immutable form `repo:decionis@289489188/spindle@1455018176`, and it corrects a credential registered with another subject), and a **Contributor** role on `decionis-rg` only. It can be run again; it reuses what exists and creates no secret. At the end it prints the commands for step 2.

   Contributor is broader than needed. A custom role limited to `Microsoft.Resources/deployments/*`, `Microsoft.Compute/{virtualMachines,disks}/*` including `virtualMachines/runCommand/action`, `Microsoft.Network/{virtualNetworks,networkSecurityGroups,publicIPAddresses,networkInterfaces}/*`, `Microsoft.Network/dnsZones/A/*` and `Microsoft.Resources/subscriptions/resourceGroups/read` should work. It has not been tried here, so the default stays Contributor.

2. **Set the repository variables and the environment.** Run the `gh` commands that `bootstrap.sh` printed: the three `AZURE_*` ids, `AZURE_ADMIN_SSH_PUBLIC_KEY` (a throwaway public key; port 22 stays closed, so delete the private half), optionally `AZURE_DNS_ZONE_NAME`, and the two `gh api` calls that create the `production` environment with a `master`-only branch policy. Until `AZURE_CLIENT_ID` exists, every Azure job in the workflow ends with a notice and passes.

3. **Make the images public.** The first run that builds images creates two ghcr packages, private by default. In GitHub, open each package (`spindle`, `spindle-inn`), then Package settings, and set visibility to public so the VM pulls without a credential. The images contain no secrets. (The alternative is a read-only token on the VM; this design avoids storing one.)

4. **First deploy of the VM.** Merge to `master`. `infra` creates the VM, disk, IP and NSG. `build-image` pushes the images. `run-migrations` and `deploy-cloud` then fail, which is expected: the VM has no certificate or `.env` yet. Read the `infra` log for the public IP.

5. **DNS.** Make `spindle.decionis.com` resolve to that IP.
   - If `decionis.com` is an Azure DNS zone in `decionis-rg`, set `AZURE_DNS_ZONE_NAME=decionis.com` and re-run `infra`. It creates the A record `spindle`.
   - Otherwise add an **A** record at your DNS provider: `spindle` → `<public IP>`, TTL 300. Check with `dig +short spindle.decionis.com`.

6. **Certificate and secrets on the VM.** cloud-init takes a few minutes after the first boot (progress: `/var/log/spindle-provision.log`). Once DNS points at the IP, run this from your own `az` session. Use a real address for Let's Encrypt expiry notices.

   ```sh
   az vm run-command invoke -g decionis-rg -n spindle-vm --command-id RunShellScript \
     --scripts "cd /opt/spindle && sh deploy/azure/remote.sh first-setup spindle.decionis.com you@example.com" \
     --query 'value[0].message' -o tsv
   ```

   `first-setup` checks that DNS matches the VM, runs `certbot certonly --standalone`, then runs `deploy/judge/setup.sh spindle.decionis.com /etc/letsencrypt/live/spindle.decionis.com`. That creates `.env` (owner token and NNTP password, generated on the VM) and the internal CA. It prints `FIRST_SETUP_OK`.

7. **Deploy.** Re-run the failed `Deploy` workflow on `master`, or merge anything. `run-migrations` then `deploy-cloud` run, and `smoke.sh` must print `PASS`.

8. **Read the owner token** (yours to give to judges or to use yourself):

   ```sh
   az vm run-command invoke -g decionis-rg -n spindle-vm --command-id RunShellScript \
     --scripts "sh /opt/spindle/deploy/azure/remote.sh show-token" --query 'value[0].message' -o tsv
   ```

   This is the only command that prints the token. Run it yourself, never in CI. Open `https://spindle.decionis.com/app` and sign in with it.

## Every deploy

`infra` (what-if printed, then deploy) → `build-image` → `run-migrations` → `deploy-cloud`, one at a time (`concurrency: deploy-production`).

`run-migrations` runs on the VM:

1. Pull the new image.
2. Stop the gateway, so the SQLite files are not in use.
3. Copy `/data/spindle` to `/data/backups/data-<UTC time>`, and keep the newest 5.
4. Run the new image once as `spindle migrate --data /data` with no network. It opens the database (which applies the schema upgrades), checks that every table and column the code needs exists and that SQLite's integrity check passes, then exits. It starts no server. If there is no database yet, it does nothing.
5. On failure, restart the old gateway and fail the job. The backup stays.

`deploy-cloud` pulls the images for the commit, writes `SPINDLE_IMAGE_TAG` into `.env`, starts the new gateway with `docker compose -f compose.yml -f compose.azure.yml`, and runs `smoke.sh`. Only status lines reach the Actions log. The job fails unless `PASS` is printed.

Ergo and INN are created if missing and are **not** recreated by a deploy. Recreating INN empties its news spool (see the judge README), so INN image updates are deliberate: `docker compose -f compose.yml -f ../azure/compose.azure.yml up -d --force-recreate inn` from `/opt/spindle/deploy/judge`. `smoke.sh` saves one test decision to the production archive on each deploy.

## Operations

Run these like step 6, with `--scripts "sh /opt/spindle/deploy/azure/remote.sh <command>"`.

- **Rotate the owner token:** `rotate-token`. It writes a new random token to `.env`, recreates the gateway and prints nothing secret. All old sessions and unused phone links end. Then `show-token` for the new value.
- **List and restore a backup:** `list-backups`, then `restore data-20261122T054902Z`. It stops the gateway, moves the current data to `/data/backups/pre-restore-<time>`, copies the backup in, fixes ownership and starts the gateway. The backups sit on the same disk as the data, so they protect against a bad migration, not against losing the disk. Snapshot `spindle-data` (Azure Backup or a manual snapshot) if you need that.
- **Internal CA:** the private CA for the IRC and NNTP links lasts 120 days. Run `rotate-internal-ca` before then. It reissues the CA and recreates Ergo, INN and the gateway, which empties INN's spool; Spindle keeps its confirmed copy.
- **Certificate renewal:** certbot's systemd timer renews when needed and runs `/etc/letsencrypt/renewal-hooks/deploy/spindle.sh`. Check with `certbot renew --dry-run` through run-command.
- **Change `cloud-init.yaml`:** Azure does not allow changing `customData` on an existing VM, so the `infra` job fails after such an edit. Delete `spindle-vm` (the data disk and IP stay), then run the `infra` job again. The database on `/data` survives. The OS disk does not: the certificate, `.env` (so the owner token and NNTP password) and the internal CA are recreated by step 6, and INN's spool starts empty. Old sessions end.

## Tear down

Everything is in `decionis-rg`. To remove only Spindle's resources and keep the group:

```sh
az vm delete -g decionis-rg -n spindle-vm --yes          # also deletes the OS disk and NIC
az network public-ip delete -g decionis-rg -n spindle-ip
az network nsg delete -g decionis-rg -n spindle-nsg
az network vnet delete -g decionis-rg -n spindle-vnet
az disk delete -g decionis-rg -n spindle-data --yes      # your data: back it up first
az network dns record-set a delete -g decionis-rg -z decionis.com -n spindle --yes   # only if CI created it
```

To remove the trust: `az ad app delete --id <AZURE_CLIENT_ID>`, then delete the three `AZURE_*` variables and the `production` environment in GitHub. The resource names assume `namePrefix=spindle`.

## What was not tested

Only offline checks were run (see the report that came with this change). Nothing was created in Azure or GitHub. In particular, these are untested and may need a fix on first use:

- `az deployment group what-if` and `create` against the template, including the conditional DNS record and the VM accepting the cloud-init `customData`.
- cloud-init: the `/dev/disk/azure/scsi1/lun0` path, Docker's apt repository on Ubuntu 24.04, and certbot's renewal hook and timer.
- `bootstrap.sh` against Entra ID, and the `gh api` environment calls.
- GitHub OIDC login with the two federated credentials, and `az vm run-command invoke` from the runner (its output size limit and the result when the script fails).
- The deploy and migrate flow on a real VM. `remote.sh migrate` was run once against stub `docker` and stub data, not a live Docker daemon.
- Hairpin access: `smoke.sh` on the VM calls the public name, which resolves to the VM's own public IP.
- ghcr package visibility, and the multi-hour behaviour of certificate renewal.
- Deployments are not gated on the `Tests` workflow. A merge deploys even if tests later fail.
