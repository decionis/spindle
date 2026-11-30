# Spindle on Devpost

| Field | Copy |
| --- | --- |
| Project | Spindle - IRC energy. Usenet memory. |
| Category | Resurrection |
| Bonus prize | Best Startup Project |
| Tagline | Resurrect decisions from IRC scrollback as threaded Usenet articles, with the original messages and the reasons attached. |
| Hosted workspace | https://spindle.decionis.com/app |
| Public test build for judges | https://github.com/decionis/spindle/releases/latest |
| Public demo video | https://www.youtube.com/watch?v=D_fnDNWHPCs |
| Source | https://github.com/decionis/spindle |
| Built with | Go, Bubble Tea, IRCv3, NNTP, SQLite, HTML, CSS, JavaScript, Telegram Bot API, Kiro, Kiro Crew, Claude Code, Codex, Playwright, axe-core, GitHub Actions |

## Inspiration

Developer teams make their most important architectural decisions in live chat and lose them minutes later in scrollback. For Kiroween’s Resurrection category, we brought back two of the internet’s most durable protocols. IRC (1988) carries the live conversation. NNTP (1986) gives Usenet its threaded archives. Spindle puts them in a single self-hosted Go binary with a Bubble Tea terminal UI, a synced browser workspace and opt-in Telegram handoffs.

## How it works

Teams talk through problems in live IRCv3 rooms. When consensus lands, select the key messages with Space and press **r** to resurrect them as a threaded NNTP article. The article carries the original IRC message IDs, the sender’s authenticated account when the server supplies it, and any verified image attachments. Each reply’s Message-ID and References identify exactly which conversation it belongs to. A SQLite outbox records each operation before sending it. If an acknowledgement is lost, Spindle checks the intended article before retrying. With `spindle record` and `spindle share`, engineers can attach a secret-scanned terminal recording or share a read-only live terminal through a one-use viewer link.

In the film, a deploy times out. Three IRC messages explain why the team chose to reuse the same job key. We save that decision, answer a particular follow-up, read its References header and export the thread to Markdown. A browser reply appears back in the running terminal. The Telegram segment uses Spindle’s production bridge with a labeled local Bot API fixture. We tested the external provider separately with Telegram Desktop. [Provider test record](https://github.com/decionis/spindle/blob/master/docs/telegram.md)

## How we built it with Kiro and Kiro Crew

We built and hardened Spindle across 53 logged sessions using Kiro CLI 3.5.0 (`--v3`) and Kiro Crew 0.12.2. Project specs, steering files and hooks in `.kiro/` shaped the work.

- **Spec-driven development.** We assigned tasks in isolated Git worktrees from `.kiro/specs/`. They covered lost-acknowledgement NNTP retries, nested Usenet replies, Windows ConPTY recording and nine terminal UX requirements. We used failing-first tests where they could distinguish a fix, and the session log records the exceptions.
- **Automated Stop hook.** The hook in `.kiro/hooks/verify-go.json` runs `go test ./... && go vet ./...`. In session 8 it caught a PTY recording that stopped at 476,823 bytes. Kiro traced the overhead to one event per terminal read. Batching the reads over 50 ms fixed it in the same session.
- **Steering and CI repair.** Product, technology, structure and PR-monitoring guidance in `.kiro/steering/` helped Kiro trace two failures. One article title changed after an NNTP round trip, breaking lost-acknowledgement recovery. On Windows, a cancelled SQLite query kept the database file open. The regression failed three times with the old driver and passed after the upgrade. [NNTP fix](https://github.com/decionis/spindle/commit/52f8f01) · [SQLite fix](https://github.com/decionis/spindle/commit/7a5519d)
- **Human review.** Kiro left commits to review. I checked the diffs and ran the real interfaces. Claude Code reviewed and committed the terminal UX work under my direction, and I used Codex for follow-up implementation and verification. A colour-terminal run exposed ANSI fragments that plain-mode tests missed in K2. Review also caught a `go:linkname` shortcut in T5 before we accepted it.

At 1:58 in the film, I open the specs, steering and Stop hook in the Kiro IDE, find the recorder bug in the session log, and run the article regression in Kiro’s integrated terminal. [53-session development log](https://github.com/decionis/spindle/blob/master/docs/evidence/kiro-run.md)

## Challenges and lessons

An IRC announcement can succeed or fail independently of the archive write. I had to preserve both receipts so an engineer could tell whether the decision was saved and whether the room had heard about it. Independent Ergo and INN2 servers exercised the protocol boundary. Real terminal sessions and browser tests exercised what a teammate actually sees. Kiro Crew helped me iterate quickly. I got the best results when I gave each agent one acceptance condition and checked the result myself. [First-person Kiro report](https://github.com/decionis/spindle/blob/master/docs/kiro-development.md)

## What’s next

The next test is with an engineer who has never seen Spindle. Can they find the retry decision, identify the messages behind it and answer the right reply without help? A physical-phone observation and a manual screen-reader pass are also open. [Study plan](https://github.com/decionis/spindle/blob/master/docs/developer-study-plan.md)

## Judge-facing Kiro answer

I used Kiro CLI 3.5.0 (`--v3`) with Kiro Crew 0.12.2 across 53 logged sessions. I assigned scoped tasks in isolated Git worktrees from the specs in `.kiro/specs/`. These covered retries after a lost NNTP acknowledgement, nested Usenet replies, Windows ConPTY recording and nine terminal UX requirements. Product, tech, structure and PR-monitoring steering files kept the agents working to the same constraints.

Our Stop hook in `.kiro/hooks/verify-go.json` runs the Go test suite (`go test ./...`) and static analysis (`go vet ./...`). In session 8 it caught a PTY recording that stopped at 476,823 bytes. Kiro traced the overhead to one event per read and fixed it by batching reads over 50 ms. In session 44 an RFC 2047-looking title changed after NNTP readback (52f8f01). In session 53 a cancelled SQLite query kept a file open on Windows. Its regression failed three times before the driver upgrade and passed afterwards (7a5519d).

Kiro left commits to review. I checked diffs and ran the actual terminal and browser. Claude Code reviewed the terminal UX changes, and I used Codex for follow-up implementation and verification. Manual review caught literal ANSI escape fragments in K2 and a `go:linkname` shortcut in T5. At 1:58 the submission film shows the specs, steering and Stop hook in Kiro IDE and the article regression running in its integrated terminal.

Session log: https://github.com/decionis/spindle/blob/master/docs/evidence/kiro-run.md
First-person report: https://github.com/decionis/spindle/blob/master/docs/kiro-development.md

## Private judging instructions

For an account-free test, download the release for your OS from https://github.com/decionis/spindle/releases/latest and run `spindle demo --tui --open`. It opens a fictional IRC room, an NNTP archive, the terminal and a browser connected to the same workspace. On Windows, run `spindle.exe demo --tui --open`.

For the exact nested-reply workflow in the film, install Go 1.26 or later, then run these commands from a shell.

```sh
git clone https://github.com/decionis/spindle.git
cd spindle
go build -o bin/spindle ./cmd/spindle
./bin/spindle demo --tui --open
```

Select three IRC messages with Space, press r, write a title and decision, and press Enter. Press s for the original sources. In Decisions, a adds a follow-up, ] marks it, and a answers it. Press e for a Markdown export. The browser shows the same decision and replies.

The separately hosted workspace at https://spindle.decionis.com/app prompts for the workspace owner’s token. The local route above exercises the full decision workflow with no account or credentials.
