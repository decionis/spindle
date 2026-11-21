# Installing Spindle

Spindle is one static binary, `spindle`, for macOS, Linux and Windows on amd64 and arm64. It needs no runtime, no C library and no database server. Releases are built by GoReleaser from `.goreleaser.yaml` when a `v*` tag is pushed.

| Platform | Command |
| --- | --- |
| macOS or Linux, Homebrew | `brew install --cask decionis/tap/spindle` |
| macOS or Linux, script | `curl -fsSL https://raw.githubusercontent.com/decionis/spindle/master/scripts/install.sh \| sh` |
| Debian, Ubuntu | download `spindle_<version>_linux_<arch>.deb`, then `sudo dpkg -i spindle_*.deb` |
| Fedora, RHEL | download the `.rpm`, then `sudo rpm -i spindle_*.rpm` |
| Alpine | download the `.apk`, then `sudo apk add --allow-untrusted spindle_*.apk` |
| Windows, Scoop | `scoop bucket add decionis https://github.com/decionis/scoop-bucket` then `scoop install spindle` |
| Windows, PowerShell | `irm https://raw.githubusercontent.com/decionis/spindle/master/scripts/install.ps1 \| iex` |
| Any, from source (Go 1.26) | clone the repository, then `go build -o bin/spindle ./cmd/spindle`. `go install …@latest` is not available because the module path is `spindle.local/spindle` |
| Container | `docker build -t spindle .` from the repository root |

Then try it with `spindle demo --tui --data ~/.spindle/demo`.

**Integrity.** Each release has `checksums.txt` (SHA-256). Both install scripts download it and refuse an archive whose hash does not match. Read a script before you pipe it to a shell.

**Unsigned binaries.** The macOS binaries are not notarized and the Windows binaries are not code-signed. The Homebrew cask and `install.sh` clear the macOS download quarantine. On Windows, SmartScreen may warn on first run.

**Timing a clean install.** `bash scripts/measure-install.sh` clones the repository and builds it with empty Go caches, then starts the demo and saves one decision. `--binary PATH` times an installed binary instead. It measures machine time only (requirement R16). The time a person needs is recorded in observed sessions.

## What must exist before the first release

These are one-time steps for the repository owner. Each is a separate, explicit action.

1. Create the public repositories `decionis/homebrew-tap` and `decionis/scoop-bucket`. Each can start empty.
2. Create two fine-grained tokens, each with `contents: write` on one of those repositories only. Save them as the Actions secrets `HOMEBREW_TAP_TOKEN` and `SCOOP_BUCKET_TOKEN`. Without them the release still succeeds, but the cask and the Scoop manifest are not pushed.
3. Push a tag: `git tag v0.2.0 && git push origin v0.2.0`. The release workflow creates a **draft** GitHub release. Check the notes and assets, then publish it.

winget is not set up. It needs a manifest pull request to `microsoft/winget-pkgs` for each release. Scoop and the PowerShell script cover Windows until then.

## Status

| Check | Where | Result |
| --- | --- | --- |
| `goreleaser check` | this Mac, GoReleaser 2.16.0 | valid |
| Snapshot build of all 12 artifacts | this Mac | built: 6 archives, 2 each of deb, rpm, apk, plus cask and Scoop manifest |
| macOS arm64 binary, install script, first decision | this Mac | 482 ms from installed binary to saved decision |
| Install script rejects a bad checksum | this Mac | refused, nothing installed |
| Clean source build, empty Go caches, to first decision | this Mac | 51.2 s, mostly module download |
| Linux packages, Windows script, macOS Intel, judge stack | `.github/workflows/packaging.yml` | runs on the PR; not run locally (no Docker, PowerShell or Linux here) |
| Homebrew and Scoop from the real taps | none | not possible before the first tagged release |
