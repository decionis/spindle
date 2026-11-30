# Kiroween submission readiness

Checked 30 November 2026. The deadline is **Friday, 4 December at 2:00 p.m. Pacific / 23:00 in Stockholm**. Devpost has saved the revised draft and displays **4/5 steps done** on the final submission page. [Project entry](https://devpost.com/software/spindle-irc-energy-usenet-memory) · [Official rules](https://kiroween.devpost.com/rules)

| Item | Observed state |
| --- | --- |
| Category and story | The draft uses Resurrection and the revised tagline. Its story and separate judge-facing Kiro answer cover the section 2 write-up, including the 53 sessions, Stop hook, CI fixes and independent review. [Saved copy](devpost.md) |
| Source and licence | The GitHub repository is public. GitHub’s licence endpoint returns `Apache-2.0` for the root LICENSE. Specs, steering and the enabled hook are tracked under [.kiro/](../.kiro/). [Repository](https://github.com/decionis/spindle) · [Licence API](https://api.github.com/repos/decionis/spindle/license) |
| Working app | The [Spindle website](https://spindle.decionis.com/) and [/api/health](https://spindle.decionis.com/api/health) returned HTTP 200. Opening [/app](https://spindle.decionis.com/app) in the browser displayed the workspace token form. A signed-out request to `/api/state` returned 401. The hosted deploy’s authenticated smoke check passed on the synced revision. [Deploy run](https://github.com/decionis/spindle/actions/runs/45306027142) |
| Judge access | Devpost’s test-build field points to the [public release](https://github.com/decionis/spindle/releases/latest). Private instructions start the seeded terminal and browser with `spindle demo --tui --open`. A source-build recipe reproduces the film’s nested replies. The gallery also links the hosted workspace. [Saved judging instructions](devpost.md#private-judging-instructions) |
| Demo video | Decionis published the [2:30 film on YouTube](https://www.youtube.com/watch?v=PGz9E-0Erco) with Public visibility. The signed-out player opened and advanced, and Studio lists the uploaded English subtitle track as Published. Devpost’s saved demo-video field contains the watch URL. [Screen recording and verification](../assets/demo/README.md) |
| Validation | Local Go race suite and vet passed, all 68 Playwright checks passed, and the PTY journey passed at 80×24 and 120×36. CI also passed Windows and the independent Ergo/INN2 job. [Tests on the captured revision](https://github.com/decionis/spindle/actions/runs/45306027157) |
| Kiro evidence | The [first-person report](kiro-development.md) covers 53 numbered sessions. The [session log](evidence/kiro-run.md) identifies the CLI, Crew, reviewers and observed hook runs. |
| Gallery | [Cover and source artwork](../assets/submission/README.md) and [terminal screenshots](../assets/screenshots/README.md). The public entry displays the earlier screenshot gallery. |

## Fields for the entrant

The original draft selected Startup and Best Kiro Crew App. The official rules require a separate public repository for a new Crew app under the same GitHub account as the main submission. The Spindle repository documents using Crew during development. The separate bonus repository has not been identified. Devpost also asks the entrant to affirm that all team members have read and agree to the Official Rules and Devpost Terms of Service. [Additional information](https://devpost.com/submit-to/31667-kiroween-2026/manage/submissions/1297596-spindle-irc-energy-usenet-memory/additional-info/edit) · [Final submission](https://devpost.com/submit-to/31667-kiroween-2026/manage/submissions/1297596-spindle-irc-energy-usenet-memory/finalization)

The [Telegram record](telegram.md) documents a real Desktop reply, NNTP posting, IRC announcement and revocation. The film labels the local Bot API fixture used in this recording. A physical-phone observation, manual assistive-technology review and developer study remain open.
