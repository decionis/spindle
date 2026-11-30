# Kiroween submission readiness

Checked 30 November 2026. The deadline is **Friday, 4 December at 2:00 p.m. Pacific / 23:00 in Stockholm**. Devpost currently displays **Incomplete submission**. [Project entry](https://devpost.com/software/spindle-irc-energy-usenet-memory) · [Official rules](https://kiroween.devpost.com/rules)

| Item | Observed state |
| --- | --- |
| Category and story | Resurrection. The revised tagline, project story and Kiro answer are in the [Devpost copy](devpost.md). The public preview still shows the earlier tagline and story. |
| Source and licence | The GitHub repository is public. GitHub’s licence endpoint returns `Apache-2.0` for the root LICENSE. Specs, steering and the enabled hook are tracked under [.kiro/](../.kiro/). [Repository](https://github.com/decionis/spindle) · [Licence API](https://api.github.com/repos/decionis/spindle/license) |
| Working app | The [Spindle website](https://spindle.decionis.com/) and [/api/health](https://spindle.decionis.com/api/health) returned HTTP 200. Opening [/app](https://spindle.decionis.com/app) in the browser displayed the workspace token form. A signed-out request to `/api/state` returned 401. The hosted deploy’s authenticated smoke check passed on the synced revision. [Deploy run](https://github.com/decionis/spindle/actions/runs/45306027142) |
| Judge access | Supply the hosted token through Devpost’s **private judging instructions**. An owner can retrieve it using the [deployment guide](../deploy/azure/README.md). For an immediate seeded workspace on a judge’s machine, use `spindle demo --tui` or `spindle demo --open`. The v0.12.0 installer covers the core flow. For the film’s nested reply, [build master](../README.md#quickstart). |
| Demo video | The [narrated 2:30 recording](../assets/demo/spindle-screen-recording.mp4) shows the real Spindle and Kiro IDE windows and has [captions, transcript and export evidence](../assets/demo/README.md). The YouTube field still needs the Public upload URL. |
| Validation | Local Go race suite and vet passed, all 68 Playwright checks passed, and the PTY journey passed at 80×24 and 120×36. CI also passed Windows and the independent Ergo/INN2 job. [Tests on the captured revision](https://github.com/decionis/spindle/actions/runs/45306027157) |
| Kiro evidence | The [first-person report](kiro-development.md) covers 53 numbered sessions. The [session log](evidence/kiro-run.md) identifies the CLI, Crew, reviewers and observed hook runs. |
| Gallery | [Cover and source artwork](../assets/submission/README.md) and [terminal screenshots](../assets/screenshots/README.md). The public entry displays the earlier screenshot gallery. |

## Fields for the entrant

1. Transfer the [submission copy](devpost.md) into the project story and the judge-facing Kiro field. Add the working-app link and the private hosted-access instructions.
2. Publish the [finished film](../assets/demo/spindle-screen-recording.mp4) on YouTube with **Public** visibility. Paste its watch URL in Devpost and verify playback from a signed-out browser. [Upload title and description](demo-script.md#youtube-upload)
3. Select **Resurrection**. For **Best Kiro Crew App**, the rules ask for a newly created Crew app, its public GitHub repository and a description of its features. This repository documents using Crew to build Spindle. A qualifying Crew app and its repository still need to be identified before claiming the bonus. Blog and Social Blitz each require their own qualifying public post and URL. [Bonus requirements](https://kiroween.devpost.com/rules)
4. Review the team, eligibility and entrant declarations in Devpost. Final submission is complete when Devpost confirms it.

The [Telegram record](telegram.md) documents a real Desktop reply, NNTP posting, IRC announcement and revocation. The film labels the local Bot API fixture used in this recording. A physical-phone observation, manual assistive-technology review and developer study remain open.
