# Devpost submission readiness

Checked **12 November 2026**. This is the owner’s preparation record; the public project story is in [brief.submission.md](../brief.submission.md).

## Entry and current fields

| Field | Current state |
| --- | --- |
| Hackathon | [Kiroween 2026](https://kiroween.devpost.com/) |
| Entry | [Spindle - IRC energy. Usenet memory.](https://devpost.com/software/spindle-irc-energy-usenet-memory) |
| Category | Resurrection |
| Story, tagline and technology tags | Saved and verified on the Devpost project page, including 14 technology tags; [submission source](../brief.submission.md) |
| Source repository | [decionis/spindle](https://github.com/decionis/spindle), currently **private** |
| Open-source license | No LICENSE file or detected GitHub license; the earlier README named MIT as a plan |
| Public app / judge access | No public deployment URL is recorded; local terminal/browser setup is documented |
| Screen recording / YouTube demo | [Captured terminal demo](../assets/demo/spindle-screen-recording.mp4), 2:07 with captions; the required YouTube field remains empty |
| Kiro write-up | [Recorded contributions](kiro-development.md); add actual session/version evidence when available |
| Cover and screenshots | Existing cover preserved; two [actual terminal captures](../assets/screenshots/README.md) uploaded with captions and verified on the saved page |
| Team and eligibility | Preserve the entrant’s actual details and complete the applicable form questions |
| Final submission | The observed Devpost entry is a draft; updating copy does not complete all submission steps |

Repository visibility and license were checked through GitHub. The ordinary project editor confirmed “Your edits have been saved!”; the public preview showed the revised story, Kiro section, tags, GitHub link and both screenshots. Its video field is optional, so this page update was saved while the competition form's required video remains pending. Publishing the repository, granting a license, deploying a public service and agreeing to the final submission terms are separate actions from this documentation update.

## Verified implementation

| Claim | Evidence |
| --- | --- |
| Terminal chat → decision → continuation | Actual PTY run: three sources, one decision, two replies, export and restart; [verification guide](terminal-verification.md) |
| Design alignment | 120×36 and 80×24 captures against D07/D12–D14, Unicode editing, source previews, draft retention and handoff confirmation |
| Browser journey | Fourteen automated journeys, including onboarding, hosted sessions, responsive layouts, focus and axe checks |
| Independent protocol interoperability | Authenticated Ergo v2.19.1 and INN2 2.7.1; [protocol evidence](protocol-deployment.md) |
| Real provider continuation | Observed Telegram Desktop reply → original NNTP thread → IRC receipt, then revocation; [live-test record](telegram.md) |
| Recovery | Immutable archive operations, confirmed chat/source receipts, preserved client drafts and separately retried announcements |
| Latest implementation checks | [PR #13](https://github.com/decionis/spindle/pull/13) and its [successful CI run](https://github.com/decionis/spindle/actions/runs/43227547494) |

A physical-phone observation, manual screen-reader assessment and a developer usability study remain open. The prepared Kiro hook has not been demonstrated running. None of those results should be inferred from the automated suite.

## Remaining submission materials

- [ ] Choose and add the intended open-source license, then make the verified repository public.
- [ ] Supply a judge-accessible working-app route and any necessary private access instructions.
- [x] Capture the working terminal journey as a captioned screen recording, including simulator continuation and draft recovery. [Recording and provenance](../assets/demo/README.md).
- [ ] Add available Kiro session/version evidence, upload the completed YouTube demo, and enter its URL. [Recording guide](demo-script.md).
- [ ] Review the actual team/eligibility fields and category in Devpost.
- [x] Verify saved story, tags, links, images and Kiro write-up in the project preview.
- [ ] Complete the final submission after the required materials and entrant declarations are ready.

## Rules and field constraints

The official deadline is **4 December 2026 at 14:00 PST / 23:00 Europe/Stockholm**. The rules call for a working Kiro project, a public GitHub repository with a detectable open-source license and root `.kiro/` directory, a working-app route, a project description, and a public YouTube demonstration under three minutes. Read the [official rules](https://kiroween.devpost.com/rules) and [submission overview](https://kiroween.devpost.com/) for the entrant’s full obligations.

Devpost accepts JPG, PNG or GIF gallery images under 5 MB and recommends a 3:2 thumbnail. The current cover is 1800×1200. The actual terminal captures retain their native proportions so the interface stays readable. [Devpost submission help](https://help.devpost.com/article/126-know-your-submission-steps).

The form currently mentions public or unlisted video visibility; the hackathon overview asks for a public YouTube upload. Use public visibility for the final competition video.
