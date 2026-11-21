# Installing Spindle

Spindle is one static binary, `spindle`, for macOS, Linux and Windows on amd64 and arm64. It needs no runtime, no C library and no database server. Releases are built by GoReleaser from `.goreleaser.yaml` when a `v*` tag is pushed.

| Platform | Command |
| --- | --- |
| macOS or Linux, Homebrew | `brew tap decionis/packages https://github.com/decionis/packages` then `brew install --cask decionis/packages/spindle` |
| macOS or Linux, script | `curl -fsSL https://raw.githubusercontent.com/decionis/spindle/master/scripts/install.sh \| sh` |
| Debian, Ubuntu | download `spindle_<version>_linux_<arch>.deb`, then `sudo dpkg -i spindle_*.deb` |
| Fedora, RHEL | download the `.rpm`, then `sudo dnf install ./spindle_*.rpm` (the package is not GPG-signed, so plain `rpm -i` refuses it) |
| Alpine | download the `.apk`, then `sudo apk add --allow-untrusted spindle_*.apk` |
| Windows, Scoop | `scoop bucket add decionis https://github.com/decionis/packages` then `scoop install decionis/spindle` |
| Windows, PowerShell | `irm https://raw.githubusercontent.com/decionis/spindle/master/scripts/install.ps1 \| iex` |
| Any, from source (Go 1.26) | clone the repository, then `go build -o bin/spindle ./cmd/spindle`. `go install …@latest` is not available because the module path is `spindle.local/spindle` |
| Container | `docker build -t spindle .` from the repository root |

Then try it with `spindle demo --tui`. The demo workspace is kept in your user config folder (on macOS `~/Library/Application Support/spindle/demo`), so it is the same from any directory. Add `--open` to open the browser workspace too.

**Integrity.** Each release has `checksums.txt` (SHA-256). Both install scripts download it and refuse an archive whose hash does not match. Read a script before you pipe it to a shell.

**Unsigned binaries.** The macOS binaries are not notarized and the Windows binaries are not code-signed. The Homebrew cask and `install.sh` clear the macOS download quarantine. On Windows, SmartScreen may warn on first run.

**Timing a clean install.** `bash scripts/measure-install.sh` clones the repository and builds it with empty Go caches, then starts the demo and saves one decision. `--binary PATH` times an installed binary instead. It measures machine time only (requirement R16). The time a person needs is recorded in observed sessions.

## What must exist before the first release

These are one-time steps for the repository owner. Each is a separate, explicit action.

1. The public repository `decionis/packages` is both the Homebrew tap and the Scoop bucket. Releases write `Casks/spindle.rb` and `bucket/spindle.json` at its top level, next to the existing `php/` folder. Homebrew reads casks only from a top-level `Casks/` folder, and Scoop reads only the root or `bucket/`, so these names cannot be subfolders such as `homebrew/`. The repository name has no `homebrew-` prefix, so users tap it with the full URL.
2. Create one fine-grained token with `contents: write` on `decionis/packages` only, and save it as the Actions secret `PACKAGES_TOKEN`. Without it the release still succeeds, but the cask and the Scoop manifest are not pushed.
3. Release from CI: **Actions → Release → Run workflow** on `master`, and enter a version such as `v0.2.0`. Or run `gh workflow run release.yml --ref master -f version=v0.2.0`. The workflow refuses a malformed version, an existing tag, or a `master` commit whose Tests run did not pass. Then it creates an annotated tag and publishes the GitHub release, the Homebrew cask and the Scoop manifest together. It does not make a draft, because GoReleaser pushes the cask and manifest even for a draft, and they would point at files nobody can download yet. For a trial, use a tag like `v0.3.0-rc.1`, which is marked as a prerelease. Pushing a `v*` tag by hand still works and runs only the build.

winget is not set up. It needs a manifest pull request to `microsoft/winget-pkgs` for each release. Scoop and the PowerShell script cover Windows until then.

## Status

| Check | Where | Result |
| --- | --- | --- |
| `goreleaser check` | this Mac, GoReleaser 2.16.0 | valid |
| Snapshot build of all 12 artifacts | this Mac | built: 6 archives, 2 each of deb, rpm, apk, plus cask and Scoop manifest |
| macOS arm64 binary, install script, first decision | this Mac | 482 ms from installed binary to saved decision |
| Install script rejects a bad checksum | this Mac | refused, nothing installed |
| Clean source build, empty Go caches, to first decision | this Mac | 51.2 s, mostly module download |
| Linux packages, Windows script, macOS Intel, judge stack | `.github/workflows/packaging.yml` on PR #21 | deb, rpm, Linux amd64 and arm64, macOS arm64, Windows (install and saved decision) and the judge stack passed. macOS Intel uses `macos-15-intel`. |
| Homebrew and Scoop from the real taps | none | not possible before the first tagged release |
