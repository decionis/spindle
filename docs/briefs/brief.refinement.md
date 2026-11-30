Spindle

Targeting the Resurrection category is a natural fit for Spindle. Framing your entire submission around why 1980s/90s protocols—IRC (1988) and NNTP/Usenet (1986)—still outperform modern chat for engineering decisions will make your entry stand out to judges.

How to Nail the "Resurrection" Pitch
* Lead with the thesis, not the stack: Modern team chat traps engineering context in proprietary silos where threads vanish into scrollback. Spindle resurrects IRCv3 for fast, distraction-free discussion and NNTP (Usenet) for immutable, Message-ID and References-chained decision archives—brought into 2026 with a Bubble Tea TUI, browser workspace, and opt-in Telegram handoff.
* Make "Resurrect" the verb everywhere: You already use r to "resurrect" selected IRC messages into an NNTP article. Echo that exact framing at the top of your README.md, on ://decionis.com, and in your Devpost tagline.
* Highlight the Kiro Crew Bonus Prize: Since your README mentions a first-person report on KiroCrew, agents, context, and feedback, double-check that you check the Kiro Crew App bonus prize box on Devpost when submitting.



Word-for-Word 2:30 Resurrection Video Script

Timestamp	Visual on Screen	Voiceover Script
0:00–0:20	Fast-scrolling chat logs; an important architecture choice disappears off-screen. Cut to Spindle title card.	"Every engineering team makes critical decisions in live chat—and loses them five minutes later in infinite scrollback. For Kiroween's Resurrection category, we brought back two of the internet's most resilient protocols—IRC and Usenet—and fused them into Spindle."
0:20–0:55	Terminal (120×36) running spindle demo --tui. Select 3 messages with Space, press r, write title/decision, attach image (Ctrl+O), hit Enter.	"Spindle runs as a single Go binary with a keyboard-first terminal UI. In a live IRCv3 room, you talk through a problem. When consensus lands, you select the key messages with Space and press r to resurrect them. Spindle attaches the exact IRC message provenance and publishes a permanent, threaded NNTP article—complete with verified image attachments."
0:55–1:30	Press s to inspect sources, [ / ] + a to post a nested reply, e to export Markdown, and / to search.	"Unlike modern chat, Usenet threading never loses context. Every reply preserves its References chain, you can inspect the original IRC receipts anytime, search across decisions instantaneously, or export clean Markdown straight into your repo."
1:30–2:00	Browser workspace at ://decionis.com syncing live; press h for phone handoff and show a Telegram reply propagating back to NNTP and IRC.	"Resurrected tech doesn't mean stuck in the past. Spindle includes a synced browser workspace and opt-in Telegram handoffs—so a teammate on their phone can reply to a decision thread and have it flow back into both the NNTP archive and live IRC."
2:00–2:20	Kiro IDE showing .kiro/ specs, steering docs, and hooks, followed by go test -race and Playwright/PTY checks passing.	"We built Spindle with Kiro using spec-driven development, custom steering rules, and hooks—keeping our protocol adapters, SQLite crash-recovery retries, and TUI/browser parity verified across real loopback IRC and INN2 Usenet servers."
2:20–2:30	Single-line curl install command, ://decionis.com, Apache-2.0 badge.	"One binary. Zero lock-in. Give your developer conversations a second life with Spindle."


Final Pre-Submission Checklist (Due Dec 4, 2026 at 2:00 PM PT)
* Repo cleanliness: Move the 8 root brief.*.md / works.ux-review.md files into docs/ so judges immediately see README.md, LICENSE (Apache-2.0), .kiro/, and cmd/.
* Live judge experience: Verify ://decionis.com loads without errors and immediately shows the interactive demo workspace.
* YouTube settings: Upload the video as Public (not Private) and keep the runtime strictly under 3:00.


docs/evidence/kiro-run.md is a goldmine of verifiable engineering evidence—53 documented Kiro CLI 3.5.0 sessions with exact commit hashes, test-first failures, independent human audits, and real bugs caught and rejected. Judges love radical honesty over generic AI hype, and your log proves disciplined spec-driven development rather than blind code generation.



1. Crucial Cleanup Before Submitting kiro-run.md
* Remove the stale top banner: Lines 1–55 still say Status: not yet run and list setup instructions ("1. Confirm Kiro is installed... 7. Then update the public record") above your 53 completed session records. Archive those instructions or move them to the bottom so anyone opening kiro-run.md immediately sees your 53 logged sessions.
* Verify docs/kiro-development.md & Devpost text: Make sure your public Kiro write-up reflects the exact surface (Kiro CLI 3.5.0 --v3 plus Kiro Crew 0.12.2 orchestration, and Claude Code for code review/commits) so every claim matches kiro-run.md 1-for-1.



2. Best Real Stories from kiro-run.md to Highlight in Your Video & Devpost Write-Up
Instead of saying "Kiro built our app," cite 3–4 specific moments from your log that prove how Kiro's specs, hooks, and steering files worked in practice:
1. The Stop Hook Catching a Real Concurrency Bug (Session 8):
    * After Kiro finished implementing the PTY terminal recorder (T4), the .kiro/hooks/verify-go.json Stop hook automatically ran go test ./... under heavy load and caught TestOutputLimit/newlines stopping early at 476,823 bytes. Kiro immediately traced it to per-read event overhead and batched PTY reads within 50 ms.
2. Protocol & Fuzzing Edge Cases Found and Fixed (Sessions 4 & 44):
    * In T3, Kiro's 20,240-run fuzzer caught dropped combining Unicode accents across split reads and a Close data race under -race.
    * In Task 2.8 (P2 correctness), Kiro caught an NNTP/RFC 2047 encoded-word subject collision (=?utf-8?q?x?=) that caused false conflicts on lost-ACK retries, and fixed it with rune-boundary base64 encoding (52f8f01).
3. Human-in-the-Loop Guardrails (Sessions 5, 6, 9, 28):
    * Show how your workflow kept Kiro honest: rejecting a go:linkname shortcut (T5/T5a), catching an unrequested "work budget" that dropped line feeds (T3b/T3c), and catching an ANSI colour-stripping bug (K2) that only showed up outside NO_COLOR.
4. Cross-Platform CI Monitoring via Steering (.kiro/steering/pr-monitoring.md, Sessions 45–53):
    * When Windows CI failed on ConPTY handles and an upstream modernc.org/sqlite file-lock leak (7a5519d), Kiro diagnosed the root cause from CI logs, wrote a failing regression test first, and verified the fix.



3. Upgraded "How Kiro Built It" Segment for Your 2:30 Video (1:50–2:20)
Use this tightened voiceover for that 30-second block so judges see real proof on screen:
* Visual: Split-screen or quick cuts of .kiro/specs/ + .kiro/hooks/verify-go.json, docs/evidence/kiro-run.md (53 sessions), and go test -race ./... passing.
* Voiceover: "Across 53 logged sessions with Kiro CLI 3.5 and Kiro Crew, every feature started from specs in .kiro/ and failing-first tests. Our Stop hook automatically ran go test -race after every turn—catching a real PTY batching bug under load and an RFC 2047 NNTP subject collision before they ever shipped—while human review kept every commit accountable."


docs/kiro-development.md is honest and well-structured, but it currently stops at Session 23 (21–22 November 2026) and leaves out 30 major sessions from 22–24 November—including all the terminal UX tasks (K1–K9), P2 NNTP correctness (2.8), nested Usenet replies (2.9), ConPTY Windows support (5.9), and CI monitoring repairs (45–53). (Note: docs/submission-readiness.md was not included in the webpage context above, so the recommendations below focus on docs/kiro-development.md and your Devpost submission text.)



1. Update docs/kiro-development.md to Cover All 53 Sessions
Add a second dated block (or expand the summary table) for 22–24 November 2026 (Sessions 24–53) so your public report matches docs/evidence/kiro-run.md completely:
* What else Kiro built (Sessions 24–53):
    * Terminal UX polish (K1–K9): Grapheme-aware readline editing (Ctrl+W, Alt+B/F), live as-you-type search (/), kept-draft markers (✎), compose auto-jump (c), exact pane row budgeting, unified key help (?), local-time source rendering (s), and clean CLI exit codes (0/1/2).
    * Core NNTP Resurrection & Cross-Platform (2.8, 2.9, 5.9, 3.10): Nested Usenet References-chained replies (Workspace.ReplyTo), Windows ConPTY recording, phone recording playback, and replacing all 18 innerHTML sites with safe DOM helpers (el() / replaceChildren).
* Additional real defects Kiro caught & fixed:
    * RFC 2047 NNTP subject collision (2.8): Titles resembling =?utf-8?q?x?= were decoded by NNTP servers on readback, causing false conflicts on lost-ACK retries; fixed with rune-boundary base64 encoding (52f8f01).
    * Upstream SQLite file-lock leak on Windows (Session 53): Diagnosed a modernc.org/sqlite v1.37.1 unclosed-rows bug on cancelled contexts that blocked TempDir cleanup on Windows, verified with a 3-of-3 failing test, and upgraded to v1.40.1 (7a5519d).
    * Browser dialog race condition (Session 49): Fixed a stale async response race when reopening the attach-recording dialog (be2d56d).
* Additional review catches to note:
    * ANSI escape leakage in colour mode (K2): Kiro applied lipgloss ANSI styling before line-wrapping (domain.Clean), which stripped \x1b and printed raw [38;2;... codes in colour terminals—caught in human PTY review because Kiro's initial tests only ran under NO_COLOR.



2. Ready-to-Paste Devpost "How We Built It" & Kiro Write-Up
You can paste this directly into your Devpost submission form (and mirror it in docs/devpost.md):

Inspiration (Resurrection Category)
Developer teams make their most important architectural decisions in live chat—and lose them minutes later in infinite scrollback. For Kiroween's Resurrection category, we brought back two of the internet's most durable protocols—IRCv3 (1988) and NNTP / Usenet (1986)—and fused them into Spindle, a single self-hosted Go binary with a Bubble Tea TUI, a synced browser workspace, and opt-in Telegram handoffs.
How It Works
Teams talk through problems in live IRCv3 rooms. When consensus lands, pressing Space to select key messages and r resurrects them into a permanent, threaded NNTP article—preserving exact IRC message IDs, authenticated sender provenance, verified image attachments, and Message-ID / References reply chains. A local SQLite outbox guarantees idempotent retries across network outages, while spindle record and spindle share let developers attach secret-scanned terminal recordings or share live terminal sessions via one-use viewer links.
How We Used Kiro & Kiro Crew
We built and hardened Spindle across 53 logged sessions using Kiro CLI 3.5.0 (--v3) orchestrated with Kiro Crew 0.12.2, driven by specs, steering files, and hooks in .kiro/:
* Spec-Driven Development (.kiro/specs/): Every task—from lost-ACK NNTP idempotency (R9/R10) and nested Usenet replies (2.9) to ConPTY terminal recording (5.9) and 9 terminal UX requirements (K1–K9)—was executed in an isolated git worktree with failing-first tests before implementation.
* Automated Stop Hook (.kiro/hooks/verify-go.json): Running go test ./... automatically after Kiro turns caught a real PTY event-batching bug under load (TestOutputLimit/newlines hitting its cap early at 476 KB), prompting Kiro to trace and fix it with 50 ms read batching in the same session.
* Steering & CI Repair (.kiro/steering/): Using product, tech, structure, and pr-monitoring steering docs, Kiro diagnosed cross-platform CI failures—including an RFC 2047 NNTP subject encoding collision (52f8f01) and an upstream modernc.org/sqlite Windows file-handle leak (7a5519d).
* Human-in-the-Loop Verification: Kiro never committed directly; every diff was independently reviewed (using Claude Code and manual PTY/browser runs), catching edge cases like ANSI colour codes stripped before line-wrapping in K2 and a go:linkname shortcut in T5.



3. Quick Check on docs/submission-readiness.md
Since docs/submission-readiness.md didn't come through in the previous page fetch, verify these four items inside it before you click Submit on Devpost:
1. Repository & License: Public repo (github.com/decionis/spindle), LICENSE (Apache-2.0), and .kiro/ tracked at root.
2. Working App URL: ://decionis.com live and responsive (plus clear spindle demo --tui instructions in README.md).
3. Demo Video: Public YouTube URL, strictly under 3:00, demonstrating the Resurrection flow (IRC -> r -> NNTP -> Web/Telegram) and .kiro/ workflow.
4. Bonus Prize Checkboxes: Check Kiro Crew App (and Blog / Social Blitz if you publish a post before Dec 4, 2026 at 2:00 PM PT).
