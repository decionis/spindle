---
inclusion: fileMatch
fileMatchPattern: "{.github/**,.goreleaser.yaml,Dockerfile,deploy/**,scripts/install*,scripts/measure-install.sh,docs/install.md}"
---

# Distribution and hosting

## Channels

| Channel | How | Checked in CI by |
| --- | --- | --- |
| Install script, macOS and Linux | `curl -fsSL …/scripts/install.sh \| sh` (verifies SHA-256) | `unix-install` |
| Install script, Windows | `scripts/install.ps1` | `windows-install` |
| Homebrew | cask pushed to `decionis/packages`; `brew install --cask decionis/packages/spindle` | `homebrew-cask` |
| Scoop | manifest pushed to `decionis/packages` | — |
| Linux packages | deb, rpm, apk from GoReleaser | `deb-install`, `rpm-install` |
| winget | `winget.yml` (called by `release.yml`, or run by hand for an existing tag) runs `wingetcreate submit` after a published release when `WINGET_TOKEN` is set; first version rendered from `packaging/winget/template` | `winget-manifests` |
| Archives | tar.gz (macOS, Linux), zip (Windows), amd64 and arm64 | `snapshot` |
| Source | `go build -o bin/spindle ./cmd/spindle` | `test` |
| Hosted | `https://spindle.decionis.com` on one Azure VM | `deploy-cloud` smoke test |

## Release rules

- Releases are cut only from `master`, and only when the `Tests` workflow passed on that commit. Use `gh workflow run release.yml --ref master -f version=vX.Y.Z`.
- Releases are published, not drafts; use an `-rc` tag for a trial.
- Version comes from `-ldflags -X main.version`; `spindle version` prints it with the commit and date.
- Every artifact has a SHA-256 in `checksums.txt`; install scripts verify it.
- After a release, check: the install script installs the new version, and `brew info --cask decionis/packages/spindle` shows it.

## Hosting rules

- The hosted stack is `deploy/judge` (gateway, Ergo, INN2) with `deploy/azure/compose.azure.yml`. Infrastructure is `deploy/azure/main.bicep` in resource group `decionis-rg`.
- The deploy order is `infra` → `build-image` → `run-migrations` → `deploy-cloud`. The last three run only on pushes to `master`, and `build-image` waits for `Tests` on the same commit.
- CI logs in with GitHub OIDC; there is no client secret. VM commands go through `az vm run-command`; port 22 is closed.
- `run-migrations` backs up the SQLite files before `spindle migrate`. A deploy recreates only the gateway, never INN2 (that would empty its spool).
- Only fixed status lines from the VM reach the CI log. The owner token and NNTP password stay in `deploy/judge/.env` on the VM.

## Known gaps

Unsigned binaries (Gatekeeper and SmartScreen warn), and winget is wired but unproven: the `winget` job has never run, needs the `WINGET_TOKEN` secret (owner), and the first pull request needs a Microsoft reviewer. On Windows, `spindle record` and `share` need build 17763 or later.
