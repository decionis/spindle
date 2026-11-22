# Product review at v0.10.0

Date: 22 November 2026. Scope: `master` at `b07d0f2` (PR #42), release v0.10.0. This review looks at the product as a new user meets it: the terminal app, installing and launching, how clear it is to use, speed, and adoption. It does not repeat the design checks in `docs/gap-review-2.md`.

All numbers come from one run on macOS arm64 unless a source says otherwise.

## Summary

| Area | Grade | Short reason |
|---|---|---|
| Install | Good | One command, 2.7 s, one 19 MB file |
| Launch | Good | `spindle demo` is ready in 0.16 s and prints the link |
| Terminal app | Good | The PTY journey passes at 80×24 and 120×36, including the plain fallback |
| Clear use | Fair | Four small gaps, listed below |
| Speed and memory | Good | 22.2 MiB idle; 10,000-article sync in 1.5 s after the fix below |
| Adoption | Weak | No outside users yet |

## Install

| Check | Result |
|---|---|
| `install.sh` from `master` into a fresh folder | Installed 0.10.0 in 2.7 s, including the download. It printed the PATH hint and "Try it: spindle demo --tui". |
| Homebrew tap `decionis/packages` | `brew info --cask` offers 0.10.0. |
| Release v0.10.0 | Public (not a draft), 13 files. CI install jobs passed for macOS, Linux (deb, rpm, script) and Windows on PR #41. |
| Binary size | 19 MB (`bin/spindle`, darwin arm64). |

The owner's Mac still runs 0.6.0 from Homebrew, because `/opt/homebrew` has a stuck rebase. This is a local issue, not a product defect.

## Launch

| Check | Result |
|---|---|
| `spindle demo` with a fresh home folder | Printed the workspace link 0.16 s after start. The output names the data folder and the IRC and NNTP addresses, and says the sample conversations are fictional. |
| `spindle` with no arguments | Prints the same help as `--help`. |
| `spindle share` with no gateway | Says no gateway is running and suggests `spindle demo`. |
| `spindle record` with no caption and no terminal | Asks for `--caption TEXT`. |

## Terminal app

`scripts/test-terminal.py` passed on this build: 80×24 ASCII with `NO_COLOR`, resize to 120×36, 120×36 colour, compose, the recording card, the recording player, and Ctrl+C cleanup. The earlier T11 human review also passed. The new attach hint ("Attaches to this draft; it adds no chat messages.") answers the question raised in T11.

## Clear use

These gaps were found in this review. Kiro is fixing them on `codex/kiro-clear-use`.

| # | Gap | What a user sees today |
|---|---|---|
| C1 | The README's first sentence is ungrammatical. | "…with modern developer workflows is a creative way to build…" |
| C2 | `spindle tui` with no gateway gives no hint. | The workspace draws and says "Workspace offline. Reconnecting; cached messages and your draft are kept." forever. `share` already suggests `spindle demo`; `tui` does not. |
| C3 | `spindle tui` without a terminal shows a library error. | "spindle: bubbletea: error opening TTY: … device not configured", and the exit code is 0. |
| C4 | `--help` is missing commands. | `spindle version` and `spindle demo --open` work but are not listed. |

## Speed and memory

| Measure | Value | Source |
|---|---|---|
| Demo ready to serve | 0.16 s | this review |
| Idle demo peak memory | 22.2 MiB | `docs/gap-review-2.md`, `/usr/bin/time -l` |
| Install binary to first decision | 0.5 s | `scripts/measure-install.sh` |
| Archive first page, 10,000 articles | 13 ms | `TestMeasure_ArchiveScale`, after the sync fix |
| Archive manual sync, 10,000 articles | 1.5 s (was 5.5 s) | `docs/implementation-status.md`, "Archive sync speed" |
| Archive background sync, 10,000 articles | 3.3 s (was 13.5 s) | same |

Correction: the first version of this review quoted 8,529 ms for the full sync. That figure predates the SQLite archive. The number current at v0.10.0 was 5.5 s. The sync fix after this review found the main cause: the local NNTP server copied every article on every command. Sync now grows about in step with the article count.

## Adoption

| Signal | Value (GitHub, 22 November 2026) |
|---|---|
| Stars, forks, watchers | 0, 0, 0 |
| Page views, last 14 days | 75 views, 1 unique visitor |
| Clones, last 14 days | 73 clones, 1 unique |
| Downloads per release, v0.6.0 to v0.9.0 | 13 to 15 each |

The single unique visitor and the steady download count suggest that the owner and CI install jobs account for nearly all traffic. Spindle has no outside users yet.

What would help most, in order:

1. A current demo video (the last one predates terminal sharing) and its YouTube upload.
2. A deployed judge host, so people can try Spindle without installing it.
3. A small developer study: a few people install it, make one decision and continue it on a phone, with the time and problems recorded.
4. The four clear-use fixes above.

The first three are owner tasks. The code is not what holds adoption back at this point.

## Not checked

- A physical phone, a screen reader, and Windows by hand (CI only).
- Install time for a person who has never seen Spindle.
- Behaviour with real IRC and NNTP servers beyond the recorded Ergo and INN2 interop runs.
