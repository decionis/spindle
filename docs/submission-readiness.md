# Kiroween submission readiness

Devpost confirmed **“Project submitted!”** on 30 November 2026 and lists Spindle under **Submitted to Kiroween 2026**. The deadline is Friday, 4 December at 2:00 p.m. Pacific / 23:00 in Stockholm. [Submitted project](https://devpost.com/software/spindle-irc-energy-usenet-memory) · [Official rules](https://kiroween.devpost.com/rules)

| Item | Observed state |
| --- | --- |
| Category and story | The entry uses the Resurrection category. Its story and separate judge-facing Kiro answer cover the section 2 write-up, including the 53 sessions, Stop hook, CI fixes and independent review. [Submitted copy](devpost.md) |
| Source and licence | The GitHub repository is public. GitHub’s licence endpoint returns `Apache-2.0` for the root LICENSE. Specs, steering and the enabled hook are tracked under [.kiro/](../.kiro/). [Repository](https://github.com/decionis/spindle) · [Licence API](https://api.github.com/repos/decionis/spindle/license) |
| Working app | The [Spindle website](https://spindle.decionis.com/) and [/api/health](https://spindle.decionis.com/api/health) returned HTTP 200. Opening [/app](https://spindle.decionis.com/app) in the browser displayed the workspace token form. A signed-out request to `/api/state` returned 401. The hosted deploy’s authenticated smoke check passed on the synced revision. [Deploy run](https://github.com/decionis/spindle/actions/runs/45306027142) |
| Judge access | Devpost’s test-build field points to the [public release](https://github.com/decionis/spindle/releases/latest). Private instructions start the seeded terminal and browser with `spindle demo --tui --open`. A source-build recipe reproduces the film’s nested replies. The gallery also links the hosted workspace. [Saved judging instructions](devpost.md#private-judging-instructions) |
| Demo video | Devpost links to the public 2:30 inset-window cut on Decionis. The signed-out player opened and advanced, and Studio lists the uploaded English subtitle track as Published. The repository contains the revised full-frame recording. [Submitted YouTube video](https://www.youtube.com/watch?v=PGz9E-0Erco) · [Full-frame recording and verification](../assets/demo/README.md) |
| Validation | Local Go race suite and vet passed, all 68 Playwright checks passed, and the PTY journey passed at 80×24 and 120×36. CI also passed Windows and the independent Ergo/INN2 job. [Tests on the captured revision](https://github.com/decionis/spindle/actions/runs/45306027157) |
| Kiro evidence | The [first-person report](kiro-development.md) covers 53 numbered sessions. The [session log](evidence/kiro-run.md) identifies the CLI, Crew, reviewers and observed hook runs. |
| Gallery | The submitted project opens with the embedded Decionis video and includes two terminal screenshots. [Cover and source artwork](../assets/submission/README.md) · [Terminal screenshots](../assets/screenshots/README.md) |

## Fields for the entrant

Startup was the sole bonus entry. Before submission, the saved form showed **Best Startup Project** in Sponsor / Special Prizes and **Startup Project** in the bonus question. The entrant confirmed agreement to the Official Rules and Devpost Terms of Service. [Submitted project](https://devpost.com/software/spindle-irc-energy-usenet-memory)

The [Telegram record](telegram.md) documents a real Desktop reply, NNTP posting, IRC announcement and revocation. The film labels the local Bot API fixture used in this recording. A physical-phone observation, manual assistive-technology review and developer study remain open.
