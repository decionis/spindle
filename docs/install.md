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
| Container | `docker build -t spindle .` from the repository root. To host a gateway on a public name, see [deploy/judge](../deploy/judge/README.md), or [deploy/azure](../deploy/azure/README.md) for an Azure VM with CI deployment |

Then try it with `spindle demo --tui`. The demo workspace is kept in your user config folder (on macOS `~/Library/Application Support/spindle/demo`), so it is the same from any directory. Add `--open` to open the browser workspace too.

**Integrity.** Each release has `checksums.txt` (SHA-256). Both install scripts download it and refuse an archive whose hash does not match. Read a script before you pipe it to a shell.

**Unsigned binaries.** The macOS binaries are not notarized and the Windows binaries are not code-signed. The Homebrew cask and `install.sh` clear the macOS download quarantine. On Windows, SmartScreen may warn on first run.

**Timing a clean install.** `bash scripts/measure-install.sh` clones the repository and builds it with empty Go caches, then starts the demo and saves one decision. `--binary PATH` times an installed binary instead. It measures machine time only (requirement R16). The time a person needs is recorded in observed sessions.

## Record and play a terminal session

On Windows, recording needs Windows 10 build 17763 (version 1809) or later.

With a gateway running (`spindle demo`), record one command in a new terminal and upload it to your workspace:

```sh
spindle record --caption "make test fails on main" -- make test
```

With no `-- command`, it records your shell (`$SHELL`, else `/bin/sh`). `Ctrl+]` stops the recording and is never sent to the command or recorded. A recording also stops when the command exits, after 5 minutes, or at 2 MiB of output, and Spindle says which. The "Recording" line with elapsed and remaining time is printed on stderr. Only terminal output and window resizes are recorded, never your keystrokes or environment (a typed character that the terminal echoes is output and is recorded).

After the upload, Spindle prints the recording ID and any scan results as positions only, for example `2 possible secrets at 00:41 (line 3) and 01:10 (line 12). Review before attaching.` or `No likely secrets found.` Nothing is attached or published automatically. If `--caption` is missing, Spindle asks for one line before it starts.

If the gateway is not reachable or refuses the upload, the recording is not lost. It stays in `--keep FILE`, or in a private temporary file (mode 0600), and Spindle prints the path and the command to send it later:

```sh
spindle record --upload FILE --caption "make test fails on main"
```

A recording does not add chat messages. To keep it, make a decision from chat messages as usual (select them, then **Resurrect**), and in the decision editor use **Attach terminal recording** (browser) or `Ctrl+R` (terminal). You play it and confirm before it is attached.

Play a recording privately, from the gateway or from a local file:

```sh
spindle play ID
spindle play --file FILE --speed 2
spindle play --text ID
```

Keys: `Space` play/pause, `Left`/`Right` seek 5 s, `1` and `2` set the speed, `q` or `Esc` quit. Playback shows only text and bold, faint, italic, underline, reverse and colors; clipboard, link, title and image sequences are dropped. `--text` or `NO_COLOR` draws plain text. When stdout is not a terminal, `play` prints the final screen as plain text.

## Share a terminal live

With a gateway running (`spindle demo`), share one command, read-only, while it runs:

```sh
spindle share --links 2 -- make test
```

With no `-- command`, it shares your shell. Spindle creates the share, prints one-use viewer links on stderr (`--links N`, default 1, at most 5), then runs the command in a new PTY. A viewer opens a link in a browser and sees the command's screen as text, updated live, with no way to type into it. The page shows "Watching live · joined at mm:ss", offers a "Text only" switch, says "Rejoined at mm:ss" after a dropped connection (output missed meanwhile is not replayed), and shows why the share ended, such as "The command exited.". The "Sharing" line on stderr shows how many viewers are watching and the elapsed and remaining time. `Ctrl+]` stops the share and is never sent to the command or to viewers. The share also ends when the command exits, after 5 minutes, or when the gateway ends it (for example "Sharing could not keep up."). Spindle prints the reason and how many viewers were watching.

While a share runs, the browser workspace shows a "Live share" panel where you can create more viewer links, remove one viewer or stop the share; a share can only be started from a terminal.

Limits: 5 viewers at once, one share at a time, links work once and expire 30 minutes after they are created, 5 minutes per share. If the gateway cannot take output as fast as the command prints it, the share stops instead of dropping output.

**Risk: anyone with a link can watch your screen live until the share ends.** Send links only to people you want to see everything the command prints. Nothing is recorded or saved by the gateway, and your keystrokes and environment are not sent, but a command that echoes a secret to the screen shows it to viewers.

## What must exist before the first release

These are one-time steps for the repository owner. Each is a separate, explicit action.

1. The public repository `decionis/packages` is both the Homebrew tap and the Scoop bucket. Releases write `Casks/spindle.rb` and `bucket/spindle.json` at its top level, next to the existing `php/` folder. Homebrew reads casks only from a top-level `Casks/` folder, and Scoop reads only the root or `bucket/`, so these names cannot be subfolders such as `homebrew/`. The repository name has no `homebrew-` prefix, so users tap it with the full URL.
2. Create one fine-grained token with `contents: write` on `decionis/packages` only, and save it as the Actions secret `PACKAGES_TOKEN`. Without it the release still succeeds, but the cask and the Scoop manifest are not pushed.
3. Release from CI: **Actions → Release → Run workflow** on `master`, and enter a version such as `v0.2.0`. Or run `gh workflow run release.yml --ref master -f version=v0.2.0`. The workflow refuses a malformed version, an existing tag, or a `master` commit whose Tests run did not pass. Then it creates an annotated tag and publishes the GitHub release, the Homebrew cask and the Scoop manifest together. It does not make a draft, because GoReleaser pushes the cask and manifest even for a draft, and they would point at files nobody can download yet. For a trial, use a tag like `v0.3.0-rc.1`, which is marked as a prerelease. Pushing a `v*` tag by hand still works and runs only the build.

**winget (publishing is set up; nothing is submitted yet).** `winget install Decionis.Spindle` does not work until a Microsoft reviewer merges the first pull request into `microsoft/winget-pkgs`, which can take days. After a published release (not a draft, not an `-rc`), the `winget` job (`.github/workflows/winget.yml`, called by `release.yml`) builds the manifests and runs `wingetcreate submit`, which opens that pull request from the account that owns the token. For the very first version, the package is not in `winget-pkgs`, so the job fills the template in `packaging/winget/template/` from `checksums.txt` with `scripts/winget_manifest.py` (the 0.11.0 folder in `packaging/winget/manifests/d/Decionis/Spindle/0.11.0/` is the expected output for that version). For later versions it runs `wingetcreate update Decionis.Spindle --version X --urls <x64 zip> <arm64 zip>`. The job saves the manifests as the workflow artifact `winget-manifests-<tag>`, so they can also be submitted by hand with `wingetcreate submit <dir>`. To publish a release that already exists, without cutting a new one, run `gh workflow run winget.yml --ref master -f version=v0.12.0`. The run fails with a clear message if that release has no Windows zips or `checksums.txt`. The checked-in 0.11.0 folder can also be submitted by hand with `wingetcreate submit packaging/winget/manifests/d/Decionis/Spindle/0.11.0`, but winget accepts the newest version first, so submitting 0.12.0 is the better first step. Without the secret the job prints a notice and the release stays green. The owner adds the secret once: create a classic personal access token with the `public_repo` scope on the GitHub account that will fork `microsoft/winget-pkgs`, then run `gh secret set WINGET_TOKEN -R decionis/spindle` and paste the token when asked. Each pull request is checked by `Packaging` (`winget-manifests`), which renders a fake version and validates it against the official schemas. Scoop and the PowerShell script cover Windows until the first package is merged.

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
