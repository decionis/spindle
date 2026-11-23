# Deep review against brief.design.md (21 November 2026)

Scope: the merged `master` at `3e645b0` (PR #21), the v0.2.0 release run, and the design brief D01-D17. No code was changed for this review.

**How it was checked.** Read D07, D08, D08A, D11, D13-D16 and `docs/design/media-and-sharing.md`. Walked the user journey as a new user and as the owner: anonymous downloads, the install script against the real release, an authenticated download of the macOS arm64 archive, first run, port and data-directory conflicts, and the no-gateway case. Earlier results reused: PR #21 CI (13 checks green, including Windows, deb/rpm, judge stack), the archive-scale numbers and the PTY/browser suites.

**Not checked:** process memory (RSS), because the host blocks `ps` here. Homebrew and Scoop installs from `decionis/packages`, because the assets they point to return 404 (see B1). A real person's first run.

## 1. Gap report

### Blockers: nobody outside the owner can get Spindle today

| ID | Gap | Evidence | Design |
|---|---|---|---|
| B1 | **Every install path returns 404.** `decionis/spindle` is private and v0.2.0 is a draft. `install.sh` from raw GitHub, the release assets and the latest-release API all return 404 to an anonymous request. Running `install.sh` here stops with "could not find the latest release". | curl results above | D02, D17 |
| B2 | **The tap and bucket already point at the missing files.** The release run pushed `Casks/spindle.rb` and `bucket/spindle.json` to the public `decionis/packages` while the release was still a draft. Anyone who taps it now gets a 404 at install time. GoReleaser pushes package manifests even when `release.draft: true`. | `decionis/packages` has `Casks/` and `bucket/`; asset URL 404 | D17 |
| B3 | **The website's copyable command needs the source and Go.** The landing page shows `go run ./cmd/spindle demo --tui`. A visitor with a release binary has no `./cmd`. D08A asks for a command that matches a real destination. | `internal/web/static/index.html` | D08A |
| B4 | **No public judge route yet.** The kit works in CI. No host is deployed. | `deploy/judge/README.md` | D02 |

### High

| ID | Gap | Evidence | Design |
|---|---|---|---|
| H1 | **No deletion and no retention control.** There is no API, TUI or browser action to delete a decision's local copy, the source journal or images. D14 asks for a configurable source-cache retention policy and for export and deletion to state what stays on external providers. | No delete or retention routes or code | D14 |
| H2 | **First-run defaults surprise an installed user.** `--data` defaults to `.spindle` in the current folder, so each folder gets a new empty workspace. `spindle demo --help` lists `--irc`, `--nntp`, `--tls-cert`, `--telegram` and `--public-url`, which `demo` rejects or ignores. | first-run walk | D08A, D13 |
| H3 | **Common first-run errors are raw.** A busy port prints `listen tcp 127.0.0.1:7331: bind: address already in use`. `snapshot` with no gateway prints `dial tcp … connection refused`. Neither says what to do next. D13 asks error text to explain how to recover. | first-run walk | D13, D14 |
| H4 | **Start output is a JSON blob.** `spindle demo` prints a JSON map, not "Open http://127.0.0.1:7331/app". There is no `--open` to launch the browser. | first-run walk | D08A |
| H5 | **Unsigned binaries.** A browser-downloaded macOS tarball is blocked by Gatekeeper, because only the cask and `install.sh` clear quarantine. Windows SmartScreen warns. | `docs/install.md` | D17 |
| H6 | **Terminal sharing (D11) is not built.** D15 allowed the cut. You asked for a spec, which is in `docs/history/specs/terminal-sharing/`. | — | D11 |
| H7 | **Human evidence is still missing:** developer study, physical phone, screen-reader pass, and a P2 Kiro session with a finding and fix. | `docs/history/specs/resurrection/tasks.md` | D02, D15, D16 |

### Medium

| ID | Gap | Evidence | Design |
|---|---|---|---|
| M1 | The archive cache is one JSON file rewritten on every 64-article page. Manual sync of 10,000 articles took 8.5 s. Beyond that is unmeasured. Process memory is unmeasured. | `docs/implementation-status.md` | D15 |
| M2 | `brief.design.md` D16 "Current status" still says Kiro was not found and the hook is disabled. Both are now false. The brief is yours to edit. | line 424 | D16 |
| M3 | The judge stack shares one owner token, and its INN archive resets when the container is recreated. | `deploy/judge/README.md` | D02 |
| M4 | The release archive's README links to docs that are not in the archive, except `docs/install.md`. | archive listing | D17 |
| M5 | No winget package. | `docs/install.md` | D17 |
| M6 | One browser journey (image focus) failed once and passed on re-run. | PR #21 CI | D13 |
| M7 | Kiro CLI no-interactive output shows no hook results, so hook evidence must be captured by the hook itself. | `docs/evidence/kiro-run.md` | D16 |

### Confirmed working (no action)

The core loop of chat, selection, Resurrect, NNTP archive, reply and export, with lost-acknowledgement recovery, restart and payload conflicts. Ergo and INN2 interoperability. The terminal at 80x24 and 120x36. The browser at four widths. The Telegram Desktop round trip. Bounded media. Archive catch-up (1,000 articles in 1.1 s). TLS and auth errors that name the setting. Release artifacts for six OS and CPU pairs, checksums, and the gated release tag from CI.

## 2. User journey review

The review was run as a new developer on macOS, then cross-checked with the CI runs for Linux and Windows.

| Stage | What happens today | Friction | Severity |
|---|---|---|---|
| Discover | README leads with the outcome. The website hero follows D08A. | The website command needs source and Go (B3). | Blocker |
| Download | The anonymous asset URL returns 404. | Repo private, release draft (B1). | Blocker |
| Install, Homebrew | `brew tap … && brew install --cask` would fetch a 404 URL. | B2. | Blocker |
| Install, script | `install.sh` verifies the checksum and installs in about 1 s once assets are public (tested against local `dist/`). | It can't find a draft release. Fine after B1. | — |
| Install, Linux packages | `.deb` and `.rpm` install cleanly in CI. `.rpm` needs `dnf`, not `rpm -i`, because it is unsigned. | Documented. | Low |
| Install, Windows | The PowerShell script and the demo saved a decision in CI. | SmartScreen warning (H5). No winget (M5). | Medium |
| First run | `spindle` with no arguments prints a clear six-line usage. `spindle demo` starts in about 0.2 s. | JSON start output, no "open this URL" (H4). Data folder depends on where you run it (H2). | High |
| First decision | Installed binary to saved decision in 482 ms (scripted). In the TUI, the key contract is shown in the footer. | Not measured with a person (H7). | — |
| Conflicts | A second demo on the same port fails with a raw bind error. The same data folder twice gives a clear "already in use" message. | Raw port message (H3). | High |
| Leave and return | Drafts, cache and outbox survive restart. | Fine if you start in the same folder (H2). | — |
| Clean up | No command removes a workspace or its data. | H1. | High |
| Hosted or judge | `deploy/judge` passes its smoke test in CI. | Not deployed (B4). Shared token (M3). | Blocker |

**One-line verdict.** Once a user has the binary, Spindle is fast and works first time. Getting the binary is broken for everyone but the owner, and a few first-run details make the first minute harder than it needs to be.

## 3. Implementation plan

Each phase needs your approval before work starts. "Owner" means only you can do it.

| Phase | Work | Type | Size | Closes |
|---|---|---|---|---|
| 1 | Make `decionis/spindle` public, then publish the v0.2.0 draft. | Owner | minutes | B1, and B2 once published |
| 2 | Stop manifests from going out ahead of assets. Either set `release.draft: false`, relying on the Tests gate already in the tag job, or move the cask and Scoop push to a job triggered by `release: published`. Recommend the first, with `-rc` tags for trial runs. | Config | small | B2 |
| 3 | Change the website command to the install script plus `spindle demo --tui`, and keep the source command as a secondary option. | Code | small | B3 |
| 4 | First-run fixes: default `--data` to the OS user data folder (`os.UserConfigDir()/spindle/<mode>`), and keep `--data` as an override. Give `demo` its own flag set. Print "Open http://…/app" and add `--open`. Turn the bind and connection-refused errors into a sentence with the fix (`--addr 127.0.0.1:0`, or start `spindle demo`). | Code | medium | H2, H3, H4 |
| 5 | Deletion and retention (D14). Add R17: delete a decision's local copy and its images, stating that NNTP copies and Telegram messages stay. Add R18: a source-journal retention setting (days) with a visible count. API, TUI and browser, with tests that the archive on NNTP is untouched. | Spec, then code | medium | H1 |
| 6 | Terminal sharing by Kiro, using the spec in `docs/history/specs/terminal-sharing/`. Stage A is local recording, private review, attach to a decision, and safe playback. Stage B is a live read-only stream, only if A is solid by 28 November. | Kiro | large | H6, and a strong D16 record |
| 7 | Move the archive cache from the JSON file into the existing SQLite store, keyed by Message-ID, with an incremental write per page. Re-run `TestMeasure_ArchiveScale` and add an RSS sample from a host where `ps` is allowed. | Code | medium | M1 |
| 8 | Deploy the judge host, then run `smoke.sh` against it. | Owner | an hour | B4 |
| 9 | Observed sessions: 3 to 5 developers with clean install, first decision, transcript versus Spindle, a physical phone and a screen-reader pass. | Owner | 1-2 days | H7, R16 |
| 10 | Small fixes: update D16 status in the brief (owner text), bundle the linked docs in the archive, capture hook output to a file, and stabilise the flaky focus test. | Doc and code | small | M2, M4, M6, M7 |
| Later | macOS notarization and Windows signing (needs paid certificates), and winget. | Owner, then config | — | H5, M5 |

**Order.** Do 1 and 2 first, since every outside test depends on them. Then 3 and 4, which shape the first minute. Start 6 (Kiro) in parallel, because it is self-contained. Then 5 and 7. Steps 8 and 9 can run whenever you have time; step 9 should start by 25 November to leave the 3-4 December buffer.

**Risks.**
- Making the repo public publishes its full history. Check it for secrets first. `gitleaks` is already configured in `decionis/packages`, not in this repo.
- Terminal sharing can leak secrets typed or shown on screen. The spec makes recording explicit, reviewed and private by default. Still, put no real credentials on screen while testing.
- Stage B of sharing adds a new network-facing path. Keep it behind owner sign-in and one-use viewer grants, or cut it.
