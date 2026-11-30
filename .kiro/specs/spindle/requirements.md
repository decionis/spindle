# Spindle requirements

Source of truth: `docs/briefs/brief.implement.md` (phases P0-P7). Design IDs D01-D17 are in `docs/briefs/brief.design.md`. Acceptance criteria use EARS wording (WHEN / WHILE / IF … THE SYSTEM SHALL …). Each requirement lists its phase, design IDs and the earlier IDs it replaces (R1-R18, S1-S18, U01-U13 in `docs/history/specs/`), so older evidence stays traceable.

"The system" means the Spindle gateway together with its clients (TUI, browser, phone page, CLI) unless a criterion names one.

## Introduction

Spindle uses IRC for live chat and NNTP (Usenet) for threaded decisions that last. It fixes the biggest weakness of IRC, lost history, and stays keyboard-driven and terminal-native. One gateway joins one IRC room and one NNTP group. A person selects the messages that matter and writes a decision; Spindle posts it as one NNTP article that keeps its sources. The thread continues in the terminal, the browser, or on one chosen phone.

## Glossary

| Term | Meaning |
| --- | --- |
| Gateway | The `spindle serve` / `spindle demo` process: IRC and NNTP clients, SQLite store, HTTP API |
| Workspace | One gateway's room, group, cache and settings |
| Source | A live IRC message selected into a decision, with its server ID, author and time |
| Decision | A human-written title and body posted as a root NNTP article, with its sources |
| Resurrect | Turn selected sources into a decision |
| Operation | One save or reply attempt, keyed by an operation ID and payload hash |
| Handoff | One decision thread shared to one paired phone or device |
| Recording | An asciicast of one command's terminal output, stored privately |
| Share | A live, read-only stream of one command's screen to invited viewers |
| Owner | The one person who controls a hosted workspace |

---

## A. Protocol foundation (P1)

### Requirement 1: Real IRC live chat

**User story:** As a developer, I want to chat in a real IRC room, so that the conversation uses an open protocol any client can join.

Phase P1 · Design D04, D05 · Replaces —

1. WHEN the gateway connects to an IRC server THE SYSTEM SHALL negotiate IRCv3 capabilities (`server-time`, `message-tags`, `sasl` when credentials are set) and join the configured channel.
2. WHEN a message arrives THE SYSTEM SHALL record its server message ID (`msgid`), network, author account or nick, server time and text exactly as received.
3. IF a required capability is missing THEN THE SYSTEM SHALL show an error that names the capability and the server, and SHALL NOT fall back silently.
4. WHEN the IRC connection drops THE SYSTEM SHALL reconnect with bounded exponential backoff and show the IRC status separately from the NNTP status.
5. WHEN two clients join the same room THE SYSTEM SHALL deliver a message from one to the other with the same server ID on both.

### Requirement 2: Real NNTP archive

**User story:** As a teammate, I want decisions stored on a real NNTP server, so that any newsreader can read them later.

Phase P1 · Design D04, D06 · Replaces —

1. WHEN a decision or reply is posted THE SYSTEM SHALL send a UTF-8 MIME article with correct dot-stuffing, and a later ARTICLE read SHALL return the same bytes of body text.
2. WHEN the gateway starts THE SYSTEM SHALL read the group in bounded pages (OVER, then ARTICLE) from a stored cursor and cache the result in SQLite.
3. IF the server's article numbering moves backwards THEN THE SYSTEM SHALL keep confirmed local articles and rescan.
4. WHEN an independent NNTP reader reads the group THE SYSTEM SHALL have produced articles it can thread by `References`.

### Requirement 3: Transport security and errors

**User story:** As an owner, I want every link encrypted and every error clear, so that I can trust and fix the setup.

Phase P1 · Design D05, D14 · Replaces R10

1. WHEN the IRC or NNTP address is not loopback THE SYSTEM SHALL use TLS with certificate verification, and SHALL refuse plaintext.
2. WHEN credentials are configured THE SYSTEM SHALL authenticate with SASL PLAIN (IRC) or AUTHINFO USER/PASS (NNTP) over TLS.
3. IF a transport rejects credentials or TLS verification THEN THE SYSTEM SHALL name the transport, the cause and the setting to check.
4. THE SYSTEM SHALL NOT include a credential, token or cookie value in any error, log line or API response.

### Requirement 4: Local persistence

**User story:** As a developer, I want my workspace to survive a restart, so that nothing confirmed is lost.

Phase P1 · Design D06, D14 · Replaces —

1. THE SYSTEM SHALL keep identities, cached articles, source links, operations, pending deliveries and bridge mappings in SQLite with versioned migrations.
2. WHEN the gateway restarts THE SYSTEM SHALL show the cached room and archive before the network answers, labelled as cached.
3. WHEN `spindle migrate --data DIR` runs THE SYSTEM SHALL apply migrations, check the schema and integrity, report the result and exit without starting servers.
4. THE SYSTEM SHALL treat the NNTP server, not SQLite, as authoritative for posted articles.

---

## B. Decisions and durable replies (P2)

### Requirement 5: Select sources and write a decision

**User story:** As a developer, I want to select the messages that explain a choice and write the decision myself, so that the reasons are kept with it.

Phase P2 · Design D01, D05, D07 · Replaces R1

1. WHEN the user selects 1 to 12 live messages and starts Resurrect THE SYSTEM SHALL open a draft that shows those sources with author, time and text.
2. WHEN the user saves THE SYSTEM SHALL require a human-written title and body, and SHALL store an immutable snapshot of each source with its server identity.
3. WHILE the draft is open THE SYSTEM SHALL keep the source conversation visible.
4. THE SYSTEM SHALL NOT generate, summarise or rewrite the decision text.

### Requirement 6: Saved means saved

**User story:** As a developer, I want "saved" to mean the archive has it, so that I never trust a decision that was lost.

Phase P2 · Design D06, D14 · Replaces R2, R3, R9

1. WHEN the user saves THE SYSTEM SHALL persist the operation ID and payload hash before posting, and derive the Message-ID from the operation ID.
2. THE SYSTEM SHALL move each operation through `draft → queued → posting → saved` or `failed`, and show that state.
3. WHEN the same operation is retried THE SYSTEM SHALL return the existing result; five retries SHALL yield one logical decision.
4. IF the same operation ID arrives with a different payload THEN THE SYSTEM SHALL refuse it as a visible conflict.
5. IF a POST ends without a confirmed 240 reply (timeout, dropped connection, restart while posting) THEN THE SYSTEM SHALL keep the operation uncertain and look up the intended Message-ID before any repost; it SHALL repost only on "not found".
6. IF that lookup fails for any other reason THEN THE SYSTEM SHALL keep the operation queued and SHALL NOT post.
7. IF the server holds an article with that Message-ID and different content THEN THE SYSTEM SHALL fail visibly and SHALL NOT acknowledge it.
8. THE SYSTEM SHALL report the archive result and the IRC announcement result separately; a failed announcement SHALL NOT make a saved decision look unsaved.
9. A new operation MAY reuse the same sources; it SHALL produce a new decision.

### Requirement 7: Replies keep their thread

**User story:** As a teammate, I want replies to stay on the right decision, so that the thread reads in order anywhere.

Phase P2 · Design D05, D06 · Replaces R4

1. WHEN a reply is posted THE SYSTEM SHALL accept as its parent the root or any visible reply of the same thread, SHALL set `References` to the parent's `References` followed by the parent's Message-ID (the root first, the direct parent last), and, WHEN that list would exceed 20 Message-IDs, SHALL keep the root and the 19 most recent and drop the ones between (RFC 5537 section 3.4.4). A reply with no stated parent answers the root. A parent from another thread, from a removed decision or that is unknown SHALL be refused with an error that names the parent, and the same operation ID with a different parent SHALL be a conflict. Replies received through a phone or Telegram answer the root.
2. WHEN a provider update is replayed THE SYSTEM SHALL create exactly one reply.
3. WHEN an article refers to a parent that is not cached THE SYSTEM SHALL show it as an orphan reply attached to the root, not drop it.

### Requirement 8: Recovery and export

**User story:** As a developer, I want to recover unsure saves and export a thread, so that I can keep or move my decisions.

Phase P2 · Design D06, D14, D17 · Replaces —

1. WHEN the gateway restarts with operations in `posting` THE SYSTEM SHALL verify them as in Requirement 6.5 before showing them as saved.
2. WHEN the user exports a decision THE SYSTEM SHALL produce Markdown with title, body, sources, replies, and attachment captions and hashes, without attachment bytes.
3. WHEN `spindle recover --id ID --file FILE` runs THE SYSTEM SHALL re-send the stored payload under the same operation ID.

---

## C. Terminal and browser (P3)

### Requirement 9: Keyboard terminal workspace

**User story:** As a developer, I want the whole task in my terminal by keyboard, so that I never reach for a mouse.

Phase P3 · Design D07, D08, D13 · Replaces R8, U01-U13

1. THE SYSTEM SHALL let a user chat, select, resurrect, save, reply, search, show sources and export with the keyboard only.
2. WHEN the terminal is 120×36 THE SYSTEM SHALL show rooms, live chat and decisions together; WHEN it is narrower THE SYSTEM SHALL show one pane and switch with Tab. Both 80×24 and 120×36 SHALL be readable without cut lines.
3. WHILE an editor is open THE SYSTEM SHALL type letters; WHILE no editor is open letters SHALL be navigation keys.
4. THE SYSTEM SHALL show the selection count, which drafts are kept, and the IRC and NNTP status as separate text cues.
5. WHEN `NO_COLOR` or `SPINDLE_ASCII` is set THE SYSTEM SHALL render plain ASCII with the same meaning.
6. WHEN the user presses Esc in an editor THE SYSTEM SHALL keep the draft and name the key that reopens it; Ctrl+X SHALL discard it; kept drafts SHALL survive restart and be shared by `spindle demo --tui` and `spindle tui` for the same gateway.
7. WHILE the workspace is offline THE SYSTEM SHALL keep a draft editable and SHALL NOT freeze it as sent.
8. WHEN the user types in search THE SYSTEM SHALL filter decisions and replies on every key and show the position and count; Esc SHALL restore the previous filter.
9. THE SYSTEM SHALL support Ctrl+W, Alt+Backspace, Ctrl+U, Ctrl+A, Ctrl+E and word moves, respecting grapheme boundaries.
10. THE SYSTEM SHALL use one name per action in the footer, the `?` guide and the README, and SHALL list every handled key in the `?` guide.
11. Messages this client sent, and echoes of its own saves, SHALL NOT count as unread.

### Requirement 10: Browser workspace and website

**User story:** As a teammate without a terminal, I want the same workspace in a browser, so that I can read and save decisions anywhere.

Phase P3 · Design D07-D09, D12-D14 · Replaces R8

1. THE SYSTEM SHALL serve a website and a browser workspace built from `assets/brand/tokens.css` and the same words as the TUI.
2. THE SYSTEM SHALL use semantic HTML, forms and `<dialog>`; focus SHALL move into a dialog and return to its opener on close.
3. THE SYSTEM SHALL show no horizontal overflow at 390, 768, 1280 and 1440 px, and primary touch targets SHALL be at least 44×44 px.
4. THE SYSTEM SHALL offer searchable decisions, source review, replies and export.
5. WHEN the page reloads or reconnects THE SYSTEM SHALL keep unsent text in the same tab.
6. THE SYSTEM SHALL hide protocol details behind an optional disclosure.
7. WHEN a first-time user opens the demo THE SYSTEM SHALL offer a guide that can select the sample sources for them.

### Requirement 11: Every state designed

**User story:** As a user, I want to know what happened when something fails, so that I can act and not lose my text.

Phase P3 · Design D14 · Replaces R5

1. THE SYSTEM SHALL design loading, empty, offline, failed, saved and retry states in the TUI and the browser.
2. WHEN a transport is unavailable THE SYSTEM SHALL name it, keep unsent drafts, and label cached data apart from confirmed writes.
3. THE SYSTEM SHALL convey every status by text, not colour alone.
4. WHEN the TUI has never reached a gateway THE SYSTEM SHALL say no gateway was found at that URL and how to start one, and keep retrying.

---

## D. One real mobile handoff (P4)

### Requirement 12: Hand off one chosen thread

**User story:** As an owner on the move, I want to continue one decision on my phone, so that the thread does not wait for me.

Phase P4 · Design D09, D14 · Replaces R6, R15

1. WHEN the owner reviews a handoff THE SYSTEM SHALL show the selected thread and the destination before sending.
2. THE SYSTEM SHALL NOT forward anything because a user is idle or away.
3. WHEN Telegram is enabled THE SYSTEM SHALL require explicit pairing and an allowlist of chat IDs, and SHALL share only the selected thread.
4. WHEN a phone reply arrives THE SYSTEM SHALL post one NNTP reply with correct `References` and show one attributed receipt in the terminal.
5. IF an update repeats, comes from an unpaired chat, or names another thread THEN THE SYSTEM SHALL create no article and no receipt.
6. WHEN a handoff is revoked THE SYSTEM SHALL refuse further replies from it.
7. WHILE only the local simulator is in use THE SYSTEM SHALL label the phone path as a simulator everywhere.
8. THE SYSTEM SHALL NOT associate identities by display name, and SHALL NOT claim bot chats are end-to-end encrypted.

### Requirement 13: Hosted access

**User story:** As an owner, I want only me and the devices I chose to reach a hosted workspace, so that it stays private.

Phase P4, P7 · Design D09 · Replaces R11

1. WHILE in hosted mode THE SYSTEM SHALL require owner sign-in for everything except the website, the sign-in page and `/api/health`.
2. WHEN the owner creates a device link THE SYSTEM SHALL make it one-use and expiring.
3. WHEN a device session expires or its handoff is revoked THE SYSTEM SHALL deny that device on its next request and keep the archive intact.
4. THE SYSTEM SHALL rate-limit sign-in and link exchange, and SHALL lock out repeated failures.

---

## E. Optional media and terminal sharing (P5)

### Requirement 14: Bounded image attachments

**User story:** As a developer, I want to attach a screenshot to a decision, so that the context is visible without breaking text use.

Phase P5 · Design D10 · Replaces R7, R13, R14

1. THE SYSTEM SHALL accept PNG, JPEG and the first GIF frame up to 10 MiB and 16 megapixels, at most 10 per decision.
2. THE SYSTEM SHALL store bytes outside NNTP; the article SHALL carry the content hash and alt text.
3. THE SYSTEM SHALL show alt text by default, and colour half-blocks or ASCII when the user asks.
4. WHEN a fetch or render is slow, fails or exceeds a limit THE SYSTEM SHALL keep chat and saving responsive and fall back to text.
5. WHEN the user saves an original THE SYSTEM SHALL verify its hash first.

### Requirement 15: Record, review, attach and play a terminal session

**User story:** As a developer, I want to attach a short terminal recording to a decision, so that a reader can see what happened.

Phase P5 · Design D11, D10 · Replaces S1-S12

1. WHEN the user runs `spindle record -- CMD` THE SYSTEM SHALL run only that command (default: the login shell) in a new pseudo-terminal and record output and resize events only, never input events or environment variables.
2. WHILE recording THE SYSTEM SHALL show a text indicator with "Recording", elapsed and remaining time, and how to stop.
3. THE SYSTEM SHALL stop at the first of: command exit, Ctrl+], 5 minutes, or 2 MiB of output, and say which.
4. THE SYSTEM SHALL store the recording privately and SHALL NOT upload or attach it automatically.
5. BEFORE attaching THE SYSTEM SHALL let the user play it privately, scan it for likely secrets and show only the time and line of each hit, and require explicit confirmation.
6. WHEN attached THE SYSTEM SHALL add an envelope to the article (hash, size, duration, terminal size, a required caption up to 240 characters, private locator), without the bytes.
7. WHEN playing THE SYSTEM SHALL interpret the bytes in an isolated emulator and show only text and allowlisted attributes; clipboard, hyperlink, title, bell, image protocols, mode changes and device queries SHALL be dropped.
8. THE SYSTEM SHALL offer play/pause, seek by 5 s, 1× and 2× speed and a text-only view.
9. WHEN a recording is deleted THE SYSTEM SHALL remove its bytes and show its envelope as "recording no longer available".
10. IF the platform has no pseudo-terminal support THEN THE SYSTEM SHALL say so plainly and still play recordings.

### Requirement 16: Live read-only terminal share

**User story:** As a developer, I want to show a running command to a few people, so that they can watch without any control.

Phase P5 · Design D11, D09 · Replaces S13-S18

1. WHEN the owner runs `spindle share -- CMD` THE SYSTEM SHALL print one-use viewer links and show the audience count, elapsed and remaining time, and how to stop.
2. THE SYSTEM SHALL allow one share at a time, at most 5 viewers, 5 minutes per share, and links that expire 30 minutes after creation; it SHALL refuse a sixth viewer, an expired link and a reused link with a reason.
3. THE SYSTEM SHALL send viewers rendered frames, never raw bytes, and SHALL have no path from a viewer to the command's input.
4. A slow viewer SHALL NOT slow the publisher or others; it SHALL skip to the latest frame and be told.
5. WHEN a viewer reconnects THE SYSTEM SHALL resume at the current screen and say "joined at mm:ss", without claiming to replay missed output.
6. WHEN the share stops THE SYSTEM SHALL end every viewer within 1 second and show one fixed wording per stop reason.
7. WHEN the owner removes a viewer THE SYSTEM SHALL end that viewer and revoke its link.
8. WHEN the gateway restarts THE SYSTEM SHALL tell a returning viewer that the share has ended.
9. THE SYSTEM SHALL NOT record a share unless the owner also started a recording.

---

## F. Data control (P2-P5)

### Requirement 17: Remove a decision and set retention

**User story:** As an owner, I want to remove a decision and limit how long chat is kept, so that I control my local data.

Phase P2-P5 · Design D14 · Replaces R17, R18

1. WHEN the owner removes a decision THE SYSTEM SHALL ask first and say that NNTP articles and phone copies remain.
2. THEN THE SYSTEM SHALL hide it and its replies from every view, search and export, delete its local attachment bytes, end its handoffs, and keep it hidden across restart and rescan.
3. WHEN the owner restores it THE SYSTEM SHALL bring back the text, not the deleted bytes.
4. THE SYSTEM SHALL let the owner keep received chat forever (default), or for 7, 30, 90 or 365 days, show how many messages it keeps, and never remove a message a decision or operation uses.

---

## G. Testing (P1-P6)

### Requirement 18: Tests prove the properties

**User story:** As a maintainer, I want tests that prove identity, durability and safety, so that a change cannot quietly break them.

Phase P1-P6 · Design D02, D06, D15 · Replaces —

1. THE SYSTEM SHALL have tests for retry, conflicting payload, lost acknowledgement, restart recovery, orphan references, MIME round trip and dot-stuffing.
2. THE SYSTEM SHALL have interoperability tests against independent Ergo and INN2 servers, and an independent NNTP reader test.
3. THE SYSTEM SHALL have pairing, replay, wrong-thread and revocation tests for the phone path.
4. THE SYSTEM SHALL have size, timeout, escape-sequence and stop tests for media, recording and sharing, and a fuzz target for the terminal emulator.
5. THE SYSTEM SHALL have a real-PTY journey at 80×24 and 120×36 in ASCII and colour.
6. THE SYSTEM SHALL have browser journeys at four widths with axe checks and focus checks.
7. WHEN code is pushed THE SYSTEM SHALL run `go vet`, `go test -race ./...`, interop, browser, PTY, packaging and secret-scan jobs in CI.
8. A trivial markup snapshot SHALL NOT count as proof of any criterion above.

---

## H. Validation and impact (P6)

### Requirement 19: Independent validation

**User story:** As the builder, I want people and real devices to check Spindle, so that the claims are true outside my machine.

Phase P6 · Design D01, D02, D14, D15 · Replaces R16

1. THE SYSTEM SHALL be run in three repeatable clean-data demos.
2. With 3 to 5 consenting developers, the study SHALL compare finding a decision's reasons in a plain transcript and in Spindle, with counterbalanced order, and record completion, time, hesitation, trust in sources and willingness to reuse.
3. The study SHALL observe a first-time install to a first saved decision.
4. A person who did not build Spindle SHALL walk through the core task; a manual screen-reader pass SHALL cover the browser workspace; a physical phone SHALL complete one handoff round trip.
5. Results SHALL be reported with the sample size and limits; no general speedup SHALL be claimed from a small sample.
6. The browser and terminal SHALL show the same identities for the same decision.

---

## I. Performance (P6)

### Requirement 20: Measured performance

**User story:** As a user, I want Spindle to start fast and stay small, so that it fits beside my editor.

Phase P6 · Design D04, D15 · Replaces R12

1. THE SYSTEM SHALL measure install time, cold start, idle memory, local action latency, reconnect recovery and archive scale on a documented machine and dataset.
2. THE SYSTEM SHALL keep the archive's first page and restart from cache under 1 s, background catch-up under 60 s, and the scale-test heap under 64 MiB at the measured sizes.
3. WHILE images or recordings are processed THE SYSTEM SHALL answer chat and save requests within 1 s.
4. THE SYSTEM SHALL read the archive in bounded pages and release locks between pages.
5. Every number SHALL be recorded with its machine, method and run count; targets SHALL NOT be reported as results.

---

## J. Usability and accessibility (P3, P6)

### Requirement 21: Usable by everyone in the room

**User story:** As any user, I want clear words, keyboard access and readable output, so that I can use Spindle without help.

Phase P3, P6 · Design D07, D08A, D12, D13, D14 · Replaces R8

1. THE SYSTEM SHALL let a first-time user reach a saved decision in the demo without reading documentation, guided by on-screen text.
2. THE SYSTEM SHALL pass axe with no violations on every browser view.
3. THE SYSTEM SHALL use short, plain words that name what the user sees; "saved" SHALL appear only after archive confirmation.
4. THE SYSTEM SHALL make every error name the part that failed, the cause and the fix.
5. WHEN `spindle --help` runs THE SYSTEM SHALL exit 0 and list every command; an unknown command SHALL print the error first and exit 2.
6. WHEN a terminal-only command runs without a terminal THE SYSTEM SHALL say so and point to `spindle demo --open`.
7. WHEN `spindle demo --sample retry|cache` runs THE SYSTEM SHALL load a fictional study discussion into its own data folder.

---

## K. Distribution and hosting (P7)

### Requirement 22: Easy install on every platform

**User story:** As a new user, I want to install Spindle with one command, so that I can try it in under a minute.

Phase P7 · Design D03, D17 · Replaces —

1. THE SYSTEM SHALL ship one binary for macOS, Linux and Windows on amd64 and arm64, with web assets embedded and no C dependency.
2. THE SYSTEM SHALL be installable by script (sh and PowerShell, with SHA-256 check), Homebrew cask, Scoop, deb, rpm, apk and archives, and by `go build`.
3. WHEN a release is cut THE SYSTEM SHALL require green Tests on that `master` commit and publish (not draft) every artifact with checksums.
4. WHEN `spindle version` runs THE SYSTEM SHALL print the version, commit and build date.
5. WHEN `spindle demo` runs on a fresh machine THE SYSTEM SHALL start without any account and print the workspace link.
6. THE SYSTEM SHALL keep the workspace in the user config folder by default, so `spindle demo` finds it from any directory.

### Requirement 23: Hosted gateway

**User story:** As a judge or invited user, I want a working hosted Spindle, so that I can try it without installing.

Phase P7 · Design D02, D09, D17 · Replaces —

1. THE SYSTEM SHALL run the gateway with independent Ergo and INN2 servers behind one HTTPS name, `spindle.decionis.com`.
2. WHEN `master` changes THE SYSTEM SHALL build images, back up and migrate the database, deploy, and run the smoke tests, only after Tests pass on that commit.
3. THE SYSTEM SHALL use OIDC for CI access and no stored client secret; the owner token SHALL stay on the host.
4. THE SYSTEM SHALL keep the gateway's data on a separate disk so the host can be rebuilt without data loss.

---

## L. Kiro evidence and judge materials (P7)

### Requirement 24: Honest evidence

**User story:** As a judge, I want real evidence of how Spindle was built and how it performs, so that I can trust the submission.

Phase P7 · Design D02, D15, D16 · Replaces —

1. Every Kiro session SHALL be recorded in `docs/evidence/kiro-run.md` with the task, what Kiro did or found, the independent check and the commit.
2. The Kiro writeup SHALL be built only from those records.
3. THE submission SHALL include a demo under three minutes, a fresh-install guide, a public repository with a license and `.kiro/`, and working test access.
4. No log, screenshot, feature use, user outcome or performance number SHALL be invented.
5. Publishing, participant outreach and contest submission SHALL each be a separate explicit action by the owner.

---

## Traceability to `docs/briefs/brief.implement.md`

| docs/briefs/brief.implement.md row | Design | Requirements |
| --- | --- | --- |
| Stable identity | D05-D06 | 1, 5, 6, 7 |
| Real protocol use | D04-D05 | 1, 2, 18.2 |
| Durable acknowledgement | D06, D14 | 4, 6, 8 |
| Keyboard/responsive UX | D07-D09, D13 | 9, 10, 11, 21 |
| Mobile scope/routing | D09 | 12, 13 |
| Bounded media/sharing | D10-D11 | 14, 15, 16 |
| Competition evidence | D02, D15-D16 | 19, 20, 24 |

## Earlier IDs

| Earlier | Now |
| --- | --- |
| R1 | 5 |
| R2, R3, R9 | 6 |
| R4 | 7 |
| R5 | 11 |
| R6, R15 | 12 |
| R7, R13, R14 | 14 |
| R8 | 9, 10, 21 |
| R10 | 3 |
| R11 | 13 |
| R12 | 20 |
| R16 | 19 |
| R17, R18 | 17 |
| S1-S12 | 15 |
| S13-S18 | 16 |
| U01-U13 | 9, 11, 21 |
