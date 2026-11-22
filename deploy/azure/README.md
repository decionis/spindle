# Host Spindle on Azure

This runs the [judge stack](../judge/README.md) (gateway, Ergo, INN2) on one Azure VM at `https://spindle.decionis.com`. GitHub Actions deploys every push to `master`; **Actions → Deploy → Run workflow** retries from `master` without another commit. Initial DNS, certificate and package setup is described below. See [Validation](#validation) for what has been checked.

## Architecture

| Part | What | Why |
| --- | --- | --- |
| VM `spindle-vm` | Ubuntu 24.04 LTS, `Standard_B2als_v2` (2 vCPU, 4 GiB) in West US 2; parameters `vmSize` / `location`, or repository variables `AZURE_VM_SIZE` / `AZURE_LOCATION`; Docker + compose plugin | The gateway keeps SQLite. Azure Files (Container Apps, ACI, App Service) is an SMB share, where SQLite locking is unsafe. |
| Data disk `spindle-data` | 32 GiB Standard SSD, mounted at `/data`, a separate resource | Delete and rebuild the VM without losing `/data`. The gateway's database is `/data/spindle`, backups are `/data/backups`. |
| Public IP `spindle-ip` | Standard SKU, static | The DNS record points here. |
| NSG `spindle-nsg` | Inbound 443 and 80 from anywhere. No rule for 22. | 80 is used only by certbot for issue and renewal. Nobody can SSH in; the owner and CI use `az vm run-command`. |
| Images | `ghcr.io/decionis/spindle` and `ghcr.io/decionis/spindle-inn`, tagged with the commit SHA and `master` | Built in CI. `compose.azure.yml` uses them, pinned by `SPINDLE_IMAGE_TAG`. |
| Certificate | Let's Encrypt via certbot (standalone, port 80), renewed by certbot's timer | The renewal hook copies the files into `deploy/judge/certs/public` and restarts the gateway. |
| CI login | GitHub OIDC to an Entra app, no client secret | Variables `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID`. Environment `production`, limited to `master`. |
| Secrets | `deploy/judge/.env` on the VM, mode 600 | `setup.sh` creates the owner token and NNTP password there. CI never sees them. |

Files: `main.bicep`, `main.parameters.json` (no secrets), `cloud-init.yaml`, `compose.azure.yml`, `remote.sh` (operations on the VM), `run-command.sh` (CI's Azure invocation and result checking), `bootstrap.sh` (one-time owner setup). The workflow is `.github/workflows/deploy.yml`, separate from `test.yml` so a deploy problem cannot block a release.

## When a VM size is not available

`infra` can fail with `SkuNotAvailable` because the size is restricted for the subscription or has no capacity in the region. On 22 November 2026, `Standard_B2als_v2` was restricted in Central US and East US 2; Azure's full template what-if passed in **West US 2**, now set in `main.parameters.json`. The resource group stays in Central US. No resources are created by the what-if check.

If capacity changes, check subscription restrictions and validate the complete template in the proposed region before changing the repository variables. A SKU listing alone is not a guarantee that Azure can allocate the VM:

```sh
az vm list-skus --location westus2 --size Standard_B2 --resource-type virtualMachines \
  --query "[?length(restrictions)==\`0\`].name" -o tsv
gh variable set AZURE_VM_SIZE -R decionis/spindle --body Standard_B2als_v2
# or another region for the VM (the resource group stays where it is):
gh variable set AZURE_LOCATION -R decionis/spindle --body westus2
```

Pick an **x64** size with at least 2 vCPU and 4 GiB that supports Generation 2 images; CI builds `linux/amd64` images, so Arm-based Bps sizes will not work. Changing the size of an existing VM restarts it. Do not change the region of an existing deployment: this template cannot move its VM, network or data disk between regions. Plan a separate migration that preserves the data first.

## Monthly cost (an estimate)

Pay-as-you-go list prices from the [Azure Retail Prices API](https://prices.azure.com/api/retail/prices), read on 2026-11-22. The VM price is for West US 2; the other rows are East US reference prices. Prices differ by region and change; your bill and any agreement discounts will differ.

| Item | Price | Per month (730 h) |
| --- | --- | --- |
| `Standard_B2als_v2` Linux, West US 2 | $0.0376 / h | $27.45 |
| Standard static public IP | $0.006 / h | $4.38 |
| OS disk, Standard SSD E4 (32 GiB) | $2.40 / month | $2.40 |
| Data disk, Standard SSD E4 (32 GiB) | $2.40 / month | $2.40 |
| Azure DNS zone, only if you use one | about $0.50 / month | $0.50 |
| **Total** | | **about $37** |

Outbound traffic and disk operations are extra and small for this use. Stopping the VM (deallocating) stops the VM charge; the IP and disks still bill.

## One-time setup, in order

You need: `az` logged in (`az login`) with rights to create app registrations and role assignments on `decionis-rg`, and `gh` logged in with admin rights on `decionis/spindle`.

1. **Create the GitHub-to-Azure trust.** From a checkout:

   ```sh
   deploy/azure/bootstrap.sh
   ```

   It prints what it will create, asks, then creates the app registration `spindle-github-deploy`, federated credentials for `environment:production` and `refs/heads/master` (it reads the repository's OIDC subject prefix with `gh`, because this repository uses GitHub's immutable form `repo:decionis@289489188/spindle@1455018176`, and it corrects a credential registered with another subject), and a **Contributor** role on `decionis-rg` only. It can be run again; it reuses what exists and creates no secret. At the end it prints the commands for step 2.

   Contributor is broader than needed. A custom role limited to `Microsoft.Resources/deployments/*`, `Microsoft.Compute/{virtualMachines,disks}/*` including `virtualMachines/runCommand/action`, `Microsoft.Network/{virtualNetworks,networkSecurityGroups,publicIPAddresses,networkInterfaces}/*`, `Microsoft.Network/dnsZones/A/*` and `Microsoft.Resources/subscriptions/resourceGroups/read` should work. It has not been tried here, so the default stays Contributor.

2. **Set the repository variables and the environment.** Run the `gh` commands that `bootstrap.sh` printed: the three `AZURE_*` ids, `AZURE_ADMIN_SSH_PUBLIC_KEY` (a throwaway public key; port 22 stays closed, so delete the private half), optionally `AZURE_DNS_ZONE_NAME`, and the two `gh api` calls that create the `production` environment with a `master`-only branch policy. Until `AZURE_CLIENT_ID` exists, `infra` validates the template and emits a notice; the remaining jobs are skipped. Once it exists, `infra` requires the tenant, subscription and SSH public key before logging in.

3. **First deploy of the VM.** Merge to `master`, or run **Deploy** manually from `master`. `infra` creates the VM, disk, IP and NSG. `build-image` waits for this commit's Tests to pass, then pushes the images. `run-migrations` waits for cloud-init and fails with a missing `.env` until step 6 is complete; `deploy-cloud` is skipped. Read the `infra` log for the public IP.

4. **Make the images public.** The first run that builds images creates two ghcr packages, private by default. In GitHub, open each package (`spindle`, `spindle-inn`), then Package settings, and set visibility to public so the VM pulls without a credential. The images contain no secrets. (The alternative is a read-only token on the VM; this design avoids storing one.)

5. **DNS.** Make `spindle.decionis.com` resolve to that IP.
   - If `decionis.com` is an Azure DNS zone in `decionis-rg`, set `AZURE_DNS_ZONE_NAME=decionis.com` and re-run `infra`. It creates the A record `spindle`.
   - Otherwise add an **A** record at your DNS provider: `spindle` → `<public IP>`, TTL 300. Check with `dig +short spindle.decionis.com`.

6. **Certificate and secrets on the VM.** cloud-init takes a few minutes after the first boot (progress: `/var/log/spindle-provision.log`). Once DNS points at the IP, run this from your own `az` session. Read the expected public IP from Azure's public-IP resource: guest metadata can return an empty public IP even when the NIC has one.

   ```sh
   public_ip=$(az network public-ip show -g decionis-rg -n spindle-ip --query ipAddress -o tsv)
   az vm run-command invoke -g decionis-rg -n spindle-vm --command-id RunShellScript \
     --scripts "cd /opt/spindle && SPINDLE_PUBLIC_IP=$public_ip sh deploy/azure/remote.sh first-setup spindle.decionis.com" \
     --query 'value[0].message' -o tsv
   ```

   `first-setup` checks that DNS matches the VM, runs `certbot certonly --standalone`, then runs `deploy/judge/setup.sh spindle.decionis.com /etc/letsencrypt/live/spindle.decionis.com`. That creates `.env` (owner token and NNTP password, generated on the VM) and the internal CA. It enables `certbot.timer` and prints `FIRST_SETUP_OK`. Email is optional; append one after the hostname to pass it to Certbot. Let's Encrypt [no longer retains account email addresses or sends expiry notices](https://letsencrypt.org/2025/06/26/expiration-notification-service-has-ended/). Initial issuance skips the renewal hook until the certificate copies and `.env` exist; scheduled renewals use the installed hook normally.

7. **Deploy.** Re-run the failed `Deploy` workflow or use **Run workflow** from `master`. `run-migrations` then `deploy-cloud` run. `smoke.sh` must exit successfully and print `PASS`, and the VM must report `DEPLOY_OK` for the requested commit.

8. **Read the owner token** (yours to give to judges or to use yourself):

   ```sh
   az vm run-command invoke -g decionis-rg -n spindle-vm --command-id RunShellScript \
     --scripts "sh /opt/spindle/deploy/azure/remote.sh show-token" --query 'value[0].message' -o tsv
   ```

   This is the only command that prints the token. Run it yourself, never in CI. Open `https://spindle.decionis.com/app` and sign in with it.

## Every deploy

`infra` (what-if printed, then deploy) → `build-image` → `run-migrations` → `deploy-cloud`, one at a time (`concurrency: deploy-production`, shared by pushes and manual retries). Pull requests only compile and lint the template. `build-image` requires successful Tests for the exact commit before pushing images.

Before a migration or rollout, `run-command.sh` waits up to 10 minutes for cloud-init and checks its provisioning marker before entering `/opt/spindle`. Azure can report a successful run-command invocation even when the guest script failed, so CI also requires the operation's exact success marker. Only selected status lines reach the Actions log.

`run-migrations` runs on the VM:

1. Pull the new image. Supply its tag to Compose for this operation, including the first migration when `.env` has no saved image tag yet; leave the saved tag unchanged.
2. Stop the gateway, so the SQLite files are not in use.
3. Copy `/data/spindle` to `/data/backups/data-<UTC time>`, and keep the newest 5.
4. Run the new image once as `spindle migrate --data /data` with no network. It opens the database (which applies the schema upgrades), checks that every table and column the code needs exists and that SQLite's integrity check passes, then exits. It starts no server. If there is no database yet, it does nothing.
5. On failure, restart the old gateway and fail the job. The backup stays.

`deploy-cloud` pulls the images for the commit, starts the new gateway with `docker compose -f compose.yml -f ../azure/compose.azure.yml`, then saves `SPINDLE_IMAGE_TAG` into `.env` and runs `smoke.sh`. Failed pulls or starts retain the previous saved tag. Failed commands stop the operation with their exit code and keep private output in a mode-600 temporary file on the VM. The job fails unless the smoke test succeeds and `DEPLOY_OK <commit>` is printed.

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

## Validation

The [master Deploy run on 22 November 2026](https://github.com/decionis/spindle/actions/runs/45053111509) completed all four jobs after first-time setup: infrastructure, image builds, migration and rollout. The VM runs `Standard_B2als_v2` in West US 2, and `spindle.decionis.com` resolves to its static public IP. GitHub OIDC worked for both the master branch and the production environment.

Both Spindle images and the Ergo image were pulled on the VM with an empty Docker configuration, confirming anonymous registry access. The deployed smoke test passed owner login, IRC/NNTP connectivity, saving a decision and logout. External HTTPS checks returned a healthy `/api/health` and HTTP 401 for unauthenticated `/api/state`.

The Let's Encrypt certificate, private `.env` and certificate copies are installed. `certbot.timer` is enabled and active. `certbot renew --dry-run --run-deploy-hooks --no-random-sleep-on-renew` passed, and the gateway's start time changed, confirming the renewal hook actually restarted it. The deployed private key and `.env` have mode 600. The requested contact is saved in the VM's Certbot configuration; Let's Encrypt no longer retains ACME account contacts.

`go test ./deploy/azure` exercises the shell scripts with stub Docker and Azure commands: first setup with empty guest metadata, DNS mismatch and certificate/setup/timer failures; first migration without a tag; failed pulls/stops/migrations; restarting the previous gateway; retaining the saved tag on failed rollout; smoke-test exit status; and success-marker checks without leaking private output. Workflow and shell lint checks cover the workflow and scripts.

These still require longer-term or recovery testing:

- Scheduled renewal after the real certificate enters its renewal window.
- Restoring a backup, rebuilding the VM while retaining the data disk, and rotating the internal CA on the live stack.
