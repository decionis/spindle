# Spindle

**Resurrect engineering decisions from IRC scrollback.**

A deploy times out. The team agrees to reuse the retry key. By morning the conversation has moved on. In Spindle, select the messages with Space and press **r** to resurrect that agreement as a Usenet article. The original IRC messages travel with it, and the next reply can point to the exact argument it answers.

[Open the hosted workspace](https://spindle.decionis.com/app) with the workspace owner’s token, or run the seeded demo locally with `spindle demo --tui`.

[Quickstart](#quickstart) · [First decision](#your-first-decision) · [Terminal keys](#terminal-keys) · [Verification](#verification) · [Documentation](#documentation) · [Devpost story](docs/devpost.md)

![Spindle terminal: selected IRC sources beside a saved decision and its replies](assets/screenshots/terminal-120x36.png)

*Actual 120×36 terminal output from the isolated demo: three sources, one decision with an image, two replies. [Capture details](assets/screenshots/README.md).*

[Watch the narrated Resurrection demo (2:30)](assets/demo/spindle-screen-recording.mp4) · [Captions and recording notes](assets/demo/README.md)

## Quickstart

Spindle is one executable for macOS, Linux and Windows, with embedded web assets and a pure-Go SQLite driver.

```sh
curl -fsSL https://raw.githubusercontent.com/decionis/spindle/master/scripts/install.sh | sh
spindle demo --tui
```

Homebrew, Linux packages, Windows and checksums are in [Installing Spindle](docs/install.md). The 2:30 film uses nested replies from `master`. The latest packaged release, v0.12.0, predates that feature. To follow the whole film, build the current source with Go 1.26 or later.

```sh
git clone https://github.com/decionis/spindle.git
cd spindle
go build -o bin/spindle ./cmd/spindle
bin/spindle demo --tui
```

The hosted workspace uses Ergo and INN2. Deployment and judge sign-in are documented in the [hosting guide](deploy/judge/README.md).

The demo starts local IRC and NNTP fixtures with a fictional team conversation. It also serves the browser workspace at [localhost:7331/app](http://127.0.0.1:7331/app). No external account is needed. The workspace is kept in your user config folder, so `spindle demo` finds it again from any directory; `--data DIR` picks another.

For the browser alone, run `spindle demo --open`. To attach a terminal to an already running gateway:

```sh
bin/spindle tui --url http://127.0.0.1:7331
```

Use a 120×36 terminal for rooms, live chat and decisions together. At 80×24, Tab switches the active pane. `NO_COLOR=1 SPINDLE_ASCII=1` enables the plain fallback. Use the same data directory when restarting to retain the workspace.

## Your first decision

1. **Talk it through.** Read the sample deploy discussion or press c to add a message. In the browser, the first-use guide can select the sample messages for you.
2. **Resurrect the decision.** Select 1–12 messages with Space, then press r. Write a title and what was decided and why. The source conversation stays visible while you write and is attached when the decision is saved.
3. **Continue the thread.** Press a to reply, s to inspect sources, or e to save Markdown. Press h to review a phone handoff, then Enter to create it. The local demo labels its phone simulator; real Telegram pairing is available through the browser.

Esc keeps a terminal draft; Ctrl+X discards it. Terminal drafts survive process restart and are shared by `spindle demo --tui` and `spindle tui` for the same gateway. While the workspace is offline, Enter keeps the draft editable instead of sending it. Browser drafts survive reloads in the same tab. Pending archive writes retain their original identities so an unchanged retry checks the same operation.

[Full terminal walkthrough](docs/terminal-verification.md) · [Telegram pairing and live-test evidence](docs/telegram.md)

## Terminal keys

Ordinary letters type while an editor is open. Navigation shortcuts apply when the editor is closed.

| Keys | Action |
| --- | --- |
| j / k or arrows; Home / End | Move between messages or decisions; jump to the first or latest item |
| Space | Select or deselect a source; selected, unread and saved sources have text cues |
| Tab | Switch live/decisions; switch title/body inside a decision editor |
| d | Go to the decisions pane (with no editor open; Tab still switches back). D removes a decision, after asking |
| c / r / a | Write a chat message / resurrect selected messages into a decision (Enter saves it) / reply to the current decision |
| [ / ] | Mark the previous / next reply to answer. a then replies to the marked reply; with none marked it replies to the decision. Replies to a reply show "↳ to <author>" ("> to <author>" with `SPINDLE_ASCII=1`) |
| Enter; Ctrl+J | Submit the current field; insert a newline. Shift+Enter also works in terminals that support it |
| Arrows, Home, End, Backspace, Delete | Edit at the cursor while composing |
| PageUp / PageDown | Scroll the focused conversation, thread or selected context |
| /; s; e | Search decisions and replies as you type (Esc in the box restores the previous filter); show sources; export Markdown |
| Ctrl+A / Ctrl+E; Alt+Left / Alt+Right (or Ctrl+Left / Ctrl+Right, Alt+B / Alt+F) | Start / end of the current line; move one word |
| Ctrl+W (or Alt+Backspace); Ctrl+U | Delete the previous word; delete to the start of the line |
| Ctrl+O; Ctrl+K | Attach an image while writing a decision/reply; remove its last attachment (Ctrl+K does not delete text) |
| m; Enter; o | Inspect thread images; preview the selected image; save its verified original |
| h; p; x | Review a handoff; reply in the phone simulator and end the handoff, both from its link view |
| Esc; Ctrl+X | Keep/close a draft; discard the current draft |
| q or Ctrl+C | Exit; drafts stay on this device (in the keyboard guide, q closes it instead) |
| ? | Show the complete keyboard guide; ?, q or Esc closes it |

## How it works

```mermaid
flowchart LR
    IRC["IRCv3 room"] <--> Gateway["Personal Go gateway"]
    Terminal["Terminal / browser"] <--> Gateway
    Gateway <--> Archive["NNTP decision archive"]
    Gateway <--> Local["SQLite journal + offline cache"]
    Gateway <--> Telegram["Telegram · opt-in"]
```

The developer writes the conclusion. Spindle preserves the original IRC message IDs, network-scoped event identities, authenticated accounts when available and source text, then stores the decision as an NNTP article with a stable Message-ID. Replies retain their References chain, including replies received through Telegram.

The gateway persists archive operations before sending. It checks an uncertain post before retrying and rejects changed content under an existing operation ID. **Saved** means NNTP has confirmed the article; a delayed IRC announcement has its own status. Confirmed chat receipts and received sources remain available after they leave the 200-message live window.

Images stay in private storage beside the workspace. Their captions, hashes and durable references travel with the NNTP article; terminal and browser previews load on request. [Image controls and limits](docs/media.md).

[Identity and recovery](docs/client-recovery.md) · [Archive synchronization and retention limits](docs/archive-sync.md)

## Connect your services

Use `serve` with your own IRC and NNTP endpoints:

```sh
bin/spindle serve --data .spindle/team --workspace-id team-dev \
  --irc ircs://irc.example.org:6697 --irc-network team-irc --irc-user alice --nick alice \
  --nntp nntps://news.example.org:563 --nntp-user alice
```

Provide account passwords through `SPINDLE_IRC_PASSWORD` and `SPINDLE_NNTP_PASSWORD`. The [protocol setup guide](docs/protocol-deployment.md) covers TLS, private CAs and required capabilities.

| Optional integration | Setup |
| --- | --- |
| Hosted browser and phone access | [HTTPS owner login and scoped device sessions](docs/hosted-access.md) |
| Telegram continuation | [Pair an account, preview a decision, send and revoke its handoff](docs/telegram.md) |
| Existing local or hosted gateway | [Terminal client and draft storage](docs/client-recovery.md) |

## Verification

```sh
go test -race ./...
go vet ./...
bash scripts/demo.sh --headless
```

A gitleaks secret scan (full history and working tree, redacted) runs in CI via `.github/workflows/secrets.yml`; run it locally with `gitleaks git --redact .` and `gitleaks dir --redact .`.

| Coverage | Evidence |
| --- | --- |
| Protocol and storage | Real loopback IRC/NNTP journeys, immutable retries, restart recovery, source provenance and reply identity |
| Independent servers | Authenticated Ergo + INN2 round trip, Unicode articles and a separate NNTP reader |
| Terminal | Actual 80×24/120×36 PTY journeys: editing, source/image previews, cancellation, private downloads, draft restart, handoff, export and reconnect |
| Browser | Playwright and axe journeys covering onboarding, images, selected-thread mobile navigation, hosted sessions, Telegram confirmation/expiry and axe checks |
| Live Telegram | One observed Telegram Desktop → NNTP → IRC reply, followed by handoff revocation |

[CI workflow](https://github.com/decionis/spindle/actions/workflows/test.yml) · [Recorded terminal/browser results](docs/terminal-verification.md) · [Implementation record](docs/implementation-status.md)

<details>
<summary>Run browser, terminal and independent-server checks</summary>

Browser tests require Node.js 22.12+:

```sh
npm ci
npx playwright install chromium
npm run test:browser
```

Terminal captures require Python 3.12+:

```sh
go build -o bin/spindle ./cmd/spindle
python3 -m venv work/terminal-test-env
work/terminal-test-env/bin/python -m pip install -r scripts/terminal-requirements.txt
work/terminal-test-env/bin/python scripts/test-terminal.py
```

Independent server checks require Docker and OpenSSL:

```sh
bash scripts/test-interop.sh
```

The normal test suites use isolated fixtures. The [verification guide](docs/terminal-verification.md) explains the generated captures and their scope.

</details>

## Documentation

| Read this | For |
| --- | --- |
| [Design brief](docs/briefs/brief.design.md) · [PDF](docs/briefs/brief.design.pdf) | Product intent, visual system and interaction contracts |
| [Terminal verification](docs/terminal-verification.md) | Interactive walkthrough, supported sizes, captures and acceptance checks |
| [Revision 1 gap closure](docs/revision-one.md) · [Evidence templates](docs/evidence/README.md) | Requirement dispositions, verified results and observations still to collect |
| [Images](docs/media.md) | Attachments, previews, access, cancellation and storage limits |
| [Client recovery](docs/client-recovery.md) | Draft lifetimes, immutable retries, receipts and export |
| [Protocol setup](docs/protocol-deployment.md) · [Hosted access](docs/hosted-access.md) | Deploying against your own services |
| [Telegram continuation](docs/telegram.md) | Explicit pairing, provider delivery and observed live evidence |
| [Archive synchronization](docs/archive-sync.md) | Pagination, missing-parent reconciliation and cache boundaries |
| [How I used Kiro](docs/kiro-development.md) | First-person report on KiroCrew, agents, context and feedback |
| [Devpost story](docs/devpost.md) · [Submission readiness](docs/submission-readiness.md) | Submission copy, links and outstanding materials |
| [Screen recording](assets/demo/README.md) · [Recording guide](docs/demo-script.md) | The live terminal and browser workflow, Kiro IDE recording, captions and capture details |

The code starts in [`cmd/spindle/`](cmd/spindle/). Protocol adapters live in [`internal/wire/`](internal/wire/), coordination and persistence in [`internal/workspace/`](internal/workspace/) and [`internal/store/`](internal/store/), and clients in [`internal/tui/`](internal/tui/) and [`internal/web/`](internal/web/). The tracked [`.kiro/`](.kiro/) directory contains the project specs, steering and enabled Stop hook.

## Current boundaries

The live Telegram observation used Desktop; a physical-phone run, manual screen-reader assessment and developer usability study remain to be completed. Native Kitty/Sixel output stays disabled without verified terminal support; built-in ASCII/TrueColor and optional Chafa cover the preview path. Received chat messages can be kept for a set number of days; images stay until their decision is removed. Windows recording uses ConPTY on Windows 10 build 17763 or later. See the [platform notes](docs/install.md). A live share does not survive a gateway restart.

Spindle is released under the [Apache License 2.0](LICENSE). [Submission readiness](docs/submission-readiness.md) tracks repository visibility and the public demo video.
