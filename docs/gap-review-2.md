# Gap review 2 (22 November 2026)

Scope: `master` at `730727b` (PR #39), release v0.9.0, against `brief.design.md` D01-D17 and the first review in `docs/deep-review.md`. No code was changed for this review.

**Checked:** v0.9.0 installs anonymously with `install.sh`, and Homebrew sees 0.9.0. The idle demo's peak process memory (RSS) is 22.2 MiB, measured with `/usr/bin/time -l` over 8 s on macOS arm64 (one run). All spec task boxes were checked, and the docs were searched for claims that are now out of date.

## 1. First-review items

| ID | Item | Now |
|---|---|---|
| B1 | Install paths returned 404 | Closed. Repo public, releases published |
| B2 | Manifests ahead of assets | Closed. No drafts; cask fixed for Homebrew 7 (v0.5.1) |
| B3 | Website command needed Go | Closed |
| B4 | No public judge host | **Open (owner)** |
| H1 | No deletion or retention | Closed (R17, R18) |
| H2-H4 | First-run defaults, raw errors, JSON start output | Closed |
| H5 | Unsigned binaries | **Open (owner, paid certificates)** |
| H6 | Terminal sharing not built | Closed. Stage A and B done; T11 review passed |
| H7 | Human evidence | **Open (owner)**. Physical phone, 3-5 developer study, screen-reader pass |
| M1 | JSON archive cache | Closed. SQLite; 10,000-article sync 8.5 s → 5.5 s |
| M2 | Brief D16 status out of date | **Open (owner text)** |
| M3 | Judge stack: shared owner token, INN archive resets | Open, documented |
| M4 | Release archive links docs it does not ship | Open |
| M5 | No winget | Open |
| M6 | Flaky image-focus browser test | **Open**. Failed again on PR #32 and passed on re-run |
| M7 | Hook output not captured | Partly closed. The `Stop` hook visibly changed Kiro's T4 work, but its output is still not saved |

## 2. New gaps

### Product

| ID | Gap | Design |
|---|---|---|
| N1 | Recording is Unix-only. `spindle record` and `spindle share` say "not available" on Windows. Playback works there. | D11, D14 |
| N2 | A live share is lost if the gateway restarts. Viewers see the stream drop, not an "ended" reason. | D14 |
| N3 | The owner cannot remove one viewer from a share; only Stop ends everyone. | D11 |
| N4 | The browser workspace cannot start a share. Only `spindle share` can. A phone-only owner cannot share. | D08, D11 |
| N5 | The phone page shows a recording card without a player. The frames route refuses devices. | D09 |
| N6 | Recordings uploaded before T9 have no stored scan and are not listed for attaching. | D14 |
| N7 | Gateway-side stop wording is uneven: the hub's own limit says "time limit" while the CLI path says "The 5-minute limit was reached." | D13 |
| N8 | Link expiry and the rate-limit message have no gateway test hook; the page messages are tested with injected replies only. | D14 |

### Evidence and documents

| ID | Gap | Design |
|---|---|---|
| E1 | The 2:27 demo video is from 12 November. It shows none of recording, sharing, removal, retention or the installers. YouTube upload still missing. | D02, D16 |
| E2 | `docs/implementation-status.md` summary says sharing is "cut on purpose"; `docs/revision-one.md` says the same. Both are now false. | D17 |
| E3 | `docs/kiro-development.md` (the first-person Kiro report) does not include any of the 23 recorded Kiro sessions. The draft sentence in `docs/evidence/kiro-run.md` was never moved there. | D16 |
| E4 | `README.md` "Current boundaries" says terminal recording and sharing are outside the core. | D17 |
| E5 | `docs/history/specs/resurrection/tasks.md`: the P2 line asks for a Kiro correctness session with a finding and fix *in P2*. Kiro's real findings (combining marks, the CSI cost, the recorder file cap) are in terminal sharing, not resurrection. | D16 |
| E6 | `docs/submission-readiness.md` and the Devpost text have not been updated since v0.1. | D02 |

## 3. Performance and ease of use

| Measure | Value | Source |
|---|---|---|
| Idle demo peak memory | 22.2 MiB | this review, one run |
| Install binary to first decision | 0.5 s | `measure-install.sh` |
| Clean source build to first decision | 51 s, mostly module download | `measure-install.sh` |
| Archive sync, 10,000 articles | 5.5 s manual, 13.5 s background | `TestMeasure_ArchiveScale` |
| Heavy recording refusal | about 10 s, by design | T7 |

Ease of use: the T11 reviewer expected recorded shell lines to appear as chat messages. `docs/install.md` now explains, but the workspace itself does not. A short hint in the attach dialog or under the recording card would remove that confusion.

## 4. Plan

| Step | Work | Type | Size |
|---|---|---|---|
| 1 | Fix E2, E4, E6: status, README boundaries and submission-readiness to match v0.9.0 | Doc | small |
| 2 | Move the real Kiro record into `docs/kiro-development.md` (E3) and reword the P2 evidence line honestly (E5) | Doc, then owner confirms | small |
| 3 | Fix M6: find why the image-focus test flakes, not just re-run it | Code | small |
| 4 | N7 and the hint in §3: one wording for each stop reason; a one-line hint that recordings attach to decisions | Code | small |
| 5 | N2: on gateway start, mark any share from before as ended; send `ended` with "The gateway restarted." to reconnecting viewers | Kiro | small |
| 6 | N3 and N4: remove one viewer; start a share from the browser | Kiro | medium |
| 7 | N8: a test-only link lifetime so expiry is tested end to end | Kiro | small |
| 8 | Record a new demo video for v0.9.0 and upload it (E1) | Owner | an hour |
| 9 | Deploy the judge host (B4), then run `smoke.sh` and `smoke-share.sh` against it | Owner | an hour |
| 10 | Physical phone, developer study, screen-reader pass (H7) | Owner | 1-2 days |
| Later | N1 Windows recording (needs ConPTY), N5 phone player, H5 signing, M5 winget | — | — |

Recommended order: 1 and 2 first, because judges read them. Then 3 and 4. Steps 5 to 7 can go to Kiro in parallel. Steps 8 to 10 are yours, and the brief's 3-4 December buffer means the study should start now.
