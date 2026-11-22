# Devpost submission readiness

Checked **12 November 2026**, with an update on **22 November** below. This is the owner’s preparation record; the public project story is in [brief.submission.md](../brief.submission.md).

## Update, 22 November 2026

| Item | State now |
| --- | --- |
| Repository | **Public**. `.kiro/` (hooks, specs, steering) is at the root |
| License | GitHub's license API reports `Apache-2.0` |
| Install | Releases through v0.9.0: Homebrew cask and Scoop manifest in `decionis/packages`, deb, rpm, apk, archives and checked install scripts. See [Installing Spindle](install.md) |
| Kiro evidence | 23 recorded Kiro CLI 3.5.0 sessions, each reviewed and committed by a person, and one observed `Stop` hook run that changed Kiro's work. See [Kiro evidence](evidence/kiro-run.md). Kiro built the whole terminal-sharing feature (tasks T1-T16) |
| Judge access | Deploy kit and CI smoke tests are ready (`deploy/judge/`). **No host deployed yet** |
| Demo video | The 2:27 recording is from 12 November and shows none of recording, sharing or the installers. **A new recording and the YouTube upload are still open** |
| Human evidence | Physical phone, developer study and screen-reader pass **still open**. The terminal-sharing review (T11) was done by a person and passed |

The sections below are the 12 November record and are kept as written. Where they disagree with this update (private repository, no Kiro session, hook disabled), this update is current.

## Entry and current fields

| Field | Current state |
| --- | --- |
| Hackathon | [Kiroween 2026](https://kiroween.devpost.com/) |
| Entry | [Spindle - IRC energy. Usenet memory.](https://devpost.com/software/spindle-irc-energy-usenet-memory) |
| Category | Resurrection |
| Story, tagline and technology tags | Saved and verified on the Devpost project page, including first-person challenges, the Kiro report and feedback, and 14 technology tags; [submission source](../brief.submission.md) |
| Source repository | [decionis/spindle](https://github.com/decionis/spindle), currently **private** |
| Open-source license | Apache License 2.0 in `LICENSE` (the unmodified text from apache.org). GitHub detection is unchecked until the change is merged |
| Public app / judge access | No public deployment URL is recorded; local terminal/browser setup is documented |
| Screen recording / YouTube demo | [Terminal demo and Kiro report](../assets/demo/spindle-screen-recording.mp4), 2:27 with captions; the required YouTube field remains empty |
| Kiro write-up | [First-person report](kiro-development.md) on KiroCrew, agents, context, specs and steering; saved in the public story and judge-facing technology-requirement answer |
| Cover and screenshots | Existing cover preserved; two [actual terminal captures](../assets/screenshots/README.md) uploaded with captions and verified on the saved page |
| Team and eligibility | Preserve the entrant’s actual details and complete the applicable form questions |
| Final submission | The observed Devpost entry is a draft; updating copy does not complete all submission steps |

Repository visibility and license were checked through GitHub. The ordinary project editor confirmed “Your edits have been saved!”; the public preview showed the revised story, Kiro report, feedback, tags, GitHub link and both screenshots. The Additional info form saved the Kiro technology-requirement answer; returning to that form verified the persisted text. Saving advanced to finalization, where the entrant's terms checkbox remained unchecked. The entry is still incomplete and the required YouTube URL remains pending.

## Kiro evidence and attribution

The KiroCrew, agents and context account reflects the project author's reported experience on 12 November 2026. The closing video segment captures that saved first-person report on Devpost. It is a written account of tool usage, not footage of a Kiro agent execution.

Historical Kiro contributions remain in the [earlier README](https://github.com/decionis/spindle/blob/6672251/README.md) and [implementation notes](implementation-status.md). The later [baseline review and five follow-ups](remaining-work.md), terminal design alignment and current verification were performed with Codex. The three `TestResurrect_` workspace tests passed during preparation of this revision; this verifies current behavior and does not independently establish how Kiro was used.

The signed-in Kiro Web account inspected on 12 November showed no active or archived sessions, and no `kiro` or `kiro-cli` executable was on the local PATH. The prepared [verification hook](../.kiro/hooks/verify-go.json) remains disabled. Actual session/version, executed-hook and MCP evidence can be added when available.

## Verified implementation

| Claim | Evidence |
| --- | --- |
| Terminal chat → decision → continuation | Actual PTY run: three sources, one decision, two replies, export and restart; [verification guide](terminal-verification.md) |
| Design alignment | 120×36 and 80×24 captures against D07/D12–D14, Unicode editing, source previews, draft retention and handoff confirmation |
| Browser journey | Seventeen automated journeys, including onboarding, hosted sessions, responsive layouts, focus, axe, image controls and mobile selected-thread navigation |
| Independent protocol interoperability | Authenticated Ergo v2.19.1 and INN2 2.7.1; [protocol evidence](protocol-deployment.md) |
| Real provider continuation | Observed Telegram Desktop reply → original NNTP thread → IRC receipt, then revocation; [live-test record](telegram.md) |
| Recovery | Immutable archive operations, confirmed chat/source receipts, preserved client drafts and separately retried announcements |
| Latest implementation checks | [Revision 1 verification](revision-one.md), including the Go race suite, vet, 17 browser journeys, real PTYs and independent protocol checks. The earlier terminal alignment is recorded in [PR #13](https://github.com/decionis/spindle/pull/13) and its [successful CI run](https://github.com/decionis/spindle/actions/runs/43227547494) |

A physical-phone observation, manual screen-reader assessment and a developer usability study remain open. The prepared Kiro hook has not been demonstrated running. None of those results should be inferred from the automated suite.

The user confirmed that no phone, study or Kiro execution results are recorded yet. [Evidence collection templates](evidence/README.md) list the observations needed to complete those records.

## Remaining submission materials

- [x] Add the Apache 2.0 `LICENSE`.
- [ ] Confirm GitHub detects the license, then make the verified repository public.
- [ ] Supply a judge-accessible working-app route and any necessary private access instructions.
- [x] Capture the working terminal journey as a captioned screen recording, including simulator continuation and draft recovery. [Recording and provenance](../assets/demo/README.md).
- [x] Save the first-person Kiro capabilities report, challenges and feedback; verify the judge-facing Kiro answer and capture the written report for the video.
- [ ] Add available Kiro session/version evidence, upload the completed YouTube demo, and enter its URL. [Recording guide](demo-script.md).
- [ ] Review the actual team/eligibility fields and category in Devpost.
- [x] Verify saved story, tags, links, images and Kiro write-up in the project preview.
- [ ] Complete the final submission after the required materials and entrant declarations are ready.

## Rules and field constraints

The official deadline is **4 December 2026 at 14:00 PST / 23:00 Europe/Stockholm**. The rules call for a working Kiro project, a public GitHub repository with a detectable open-source license and root `.kiro/` directory, a working-app route, a project description, and a public YouTube demonstration under three minutes. Read the [official rules](https://kiroween.devpost.com/rules) and [submission overview](https://kiroween.devpost.com/) for the entrant’s full obligations.

Devpost accepts JPG, PNG or GIF gallery images under 5 MB and recommends a 3:2 thumbnail. The current cover is 1800×1200. The actual terminal captures retain their native proportions so the interface stays readable. [Devpost submission help](https://help.devpost.com/article/126-know-your-submission-steps).

The form currently mentions public or unlisted video visibility; the hackathon overview asks for a public YouTube upload. Use public visibility for the final competition video.
