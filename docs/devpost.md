# Spindle on Devpost

| Field | Copy |
| --- | --- |
| Project | Spindle - IRC energy. Usenet memory. |
| Category | Resurrection |
| Tagline | Resurrect decisions from IRC scrollback as threaded Usenet articles, with the original messages and the reasons attached. |
| Working app | https://spindle.decionis.com/app |
| Source | https://github.com/decionis/spindle |
| Built with | Go, Bubble Tea, IRCv3, NNTP, SQLite, HTML, CSS, JavaScript, Telegram Bot API, Kiro, Kiro Crew, Claude Code, Codex, Playwright, axe-core, GitHub Actions |

## Inspiration

The deploy worker timed out. Did it run twice? Yesterday’s on-call engineer remembers settling that question in chat. Today’s engineer needs the answer, the reason and the exact exchange that convinced the team.

IRC has carried live conversations since 1988. NNTP, first specified in 1986, gave Usenet articles portable addresses and explicit reply chains. Spindle resurrects that combination for engineering decisions. The person who saw the conversation unfold decides which part deserves to outlive the scrollback.

## What it does

Select three IRC messages with Space, press **r**, and write “Keep the retry key.” The decision becomes an NNTP article. Open its sources to see who said what, or answer a particular reply and follow its References chain back to the decision. A Markdown export takes the rationale, the original exchange and the follow-up into the repository where the deploy worker lives.

The terminal and browser share one Go gateway. Images carry a caption and a content hash. A paired Telegram account can receive one selected decision. Replying to that delivery adds an attributed NNTP reply and announces it in IRC. An earlier live test completed the round trip in Telegram Desktop. The submission recording shows the bridge using a labeled local Bot API fixture. [Provider test record](https://github.com/decionis/spindle/blob/master/docs/telegram.md)

## How we built it

A Bubble Tea client reads the live IRC room. The gateway archives a decision under a stable Message-ID, along with the original IRC IDs, network, text and authenticated account when available. A SQLite outbox records an operation before it goes on the wire. If the server’s acknowledgement is lost, Spindle checks that Message-ID before it retries. A separate NNTP reader can retrieve the published article from INN2.

Engineers can also attach a scanned terminal recording or create a one-use link to a read-only live terminal. The hosted judge workspace runs on Ergo and INN2. For a fictional, account-free run, install Spindle and start `spindle demo --tui`. Build `master` to follow the reply-to-reply sequence shown in the film. [Install](https://github.com/decionis/spindle/blob/master/docs/install.md)

## How I used Kiro and Kiro Crew

I used Kiro CLI 3.5.0 on its v3 engine, with Kiro Crew 0.12.2 coordinating work. Across 53 numbered sessions, specs defined the task, steering supplied the project conventions, and reviewers checked the resulting diffs. Claude Code reviewed and committed the terminal UX changes. I also used Codex for follow-up implementation and verification. Three moments explain what that division of work achieved.

- **The recorder stopped early.** In session 8, the Stop hook’s full Go test run exposed a recording that stopped at 476,823 bytes. Kiro traced the overhead to one event per terminal read. Batching reads over 50 ms fixed it. The hook runs `go test ./... && go vet ./...`. We ran the race detector separately.
- **A title changed in transit.** Session 44 tested a title literally spelled `=?utf-8?q?x?=`. After NNTP readback it became `x`, so Spindle could flag its own confirmed post as a conflict after a lost acknowledgement. Encoding these titles at rune boundaries preserved their spelling. [Fix 52f8f01](https://github.com/decionis/spindle/commit/52f8f01)
- **A Windows runner could not release its database.** PR monitoring led session 53 to a cancelled SQLite query. A regression test failed three times with driver v1.37.1. It passed with v1.40.1, and the Windows job passed in CI. [Fix 7a5519d](https://github.com/decionis/spindle/commit/7a5519d)

At 1:58 in the film, I open the project in the Kiro IDE, find the recorder failure in the session log and run the article regression in its integrated terminal. The session tables identify the independent checks and accepted commits. [Kiro session log](https://github.com/decionis/spindle/blob/master/docs/evidence/kiro-run.md)

## Challenges and lessons

A plain terminal test missed a colour-mode bug. Search highlights were styled before wrapping, and the wrapper stripped part of the ANSI sequence. A colour PTY showed escape fragments where a person should see a highlighted word. I now put the real interface beside the test output during review. Kiro Crew helped me iterate quickly. I still had to make the acceptance condition specific and check that each implementation preserved it. [First-person report](https://github.com/decionis/spindle/blob/master/docs/kiro-development.md)

## What’s next

The next test is with an engineer who has never seen Spindle. Can they find the retry decision, identify the messages behind it and answer the right reply without help? A physical-phone observation and a manual screen-reader pass are also open. [Study plan](https://github.com/decionis/spindle/blob/master/docs/developer-study-plan.md)

## Private judging instructions

Paste the following into Devpost’s private testing field after inserting the hosted token.

> Open https://spindle.decionis.com/app and enter the workspace token supplied below. In the live room, post a few fictional messages or use an existing exchange. Select the messages, choose **Resurrect**, and write a title and a decision. Open **Sources** on the saved thread to see the original exchange.
>
> To use the keyboard workflow from the film, build the repository’s master branch and run `bin/spindle demo --tui`. It starts a local workspace with a fictional deploy conversation. Space selects a source and **r** opens the decision editor.
>
> Workspace token: [insert in Devpost only]
