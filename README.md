# Spindle

**A second life for developer conversations.**

IRC discussion → selected, human-authored NNTP decision → opt-in mobile continuation.

Kiroween 2026 · Category: **Resurrection** · Deadline: 4 December 2026, 23:00 Europe/Stockholm

---

## What it does

One action: **Resurrect**. Select 1–12 messages from a live IRC room, write the decision in your own words, and preserve both together as a portable NNTP article. Replies stay attached to the same thread across terminal and phone.

```
# start the local demo (lab IRC + NNTP fixture, fictional sample team)
./spindle demo --tui

# connect to real servers
./spindle serve --irc ircs://irc.example.com:6697 \
              --nntp nntps://news.example.com:563 \
              --nick yourname
```

The gateway runs at `http://127.0.0.1:7331` by default. Open `/app` in a browser for the workspace view, or use the `--tui` flag for the terminal UI.

---

## Install

**Requires Go 1.26 or later**, matching `go.mod`. Browser development tests additionally use Node.js 22.12 or later. Terminal journey tests use Python 3.12 or later; neither is required to run the shipped application.

```sh
git clone https://github.com/decionis/spindle.git
cd spindle
go build -o spindle ./cmd/spindle
./spindle version
```

No external runtime, CGO, or system libraries are required. `modernc.org/sqlite` is a pure-Go SQLite driver included in `go.sum`.

## Your first decision

1. Run `./spindle demo` and open the workspace URL it prints. The guide uses a clearly labeled fictional sample team; no external messaging account is required.
2. Choose **Choose sample messages**, or select 1–12 messages yourself. Open **Resurrect**, review the selected sources, then write a title and decision in your own words.
3. Save the decision. Add a reply, export Markdown, or choose **Open phone simulator** to continue just that thread. **End this handoff** revokes the simulator link.

Chat, decision, and per-thread reply drafts survive reloads in the same browser tab. Closing an unsent decision keeps it; **Discard draft** removes it. If a response is lost, retry the unchanged draft to check its original operation instead of creating a duplicate.

Submitted archive writes are persisted before sending. An unavailable archive returns **queued**, and the gateway verifies/retries on reconnect or restart. Failed queued drafts stay visible for explicit retry. **Saved; announcement pending** means the archive succeeded while the separate chat receipt is still outstanding. In the TUI, Esc keeps a draft in a private file so it survives closing and reopening the UI; Ctrl+X discards it. Confirmed chat receipts and received sources survive eviction from the 200-message live window.

Older operations without a stored payload first check the archive for their original article. If it is absent, browser recovery details provide a JSON template; restore only the exact original content. The CLI equivalent is `spindle recover --id OPERATION_ID --file original-article.json`. See [client recovery](docs/client-recovery.md).

## Try the terminal journey

```sh
go build -o bin/spindle ./cmd/spindle
bin/spindle demo --tui --addr 127.0.0.1:0 --data work/terminal-demo-live
```

At 120×36 cells the TUI follows the PDF’s room rail, live messages and decision pane. At 80×24 it shows one pane with a visible Tab switch. Use j/k or arrows to move, Space to select sources, c to chat, r to write a decision, a to reply, h to review a handoff, / to search, and Ctrl+C to exit. Home/End move to the first/latest message; PageUp/PageDown scroll the focused conversation or source context.

While composing, ordinary letters type and arrows edit at the cursor. Ctrl+J inserts a newline (Shift+Enter also works when supported by the terminal). Tab switches a decision’s title/body while its selected sources stay visible. Enter submits; Esc keeps the draft. A handoff requires Enter after reviewing its destination and scope. Press e on a decision to save a private Markdown export; the TUI shows its path.

Set `NO_COLOR=1 SPINDLE_ASCII=1` for plain terminal output. To connect a separate TUI to a running gateway, use `bin/spindle tui --url http://127.0.0.1:7331`; `--drafts /private/path/drafts.json` selects its draft file. The [terminal verification guide](docs/terminal-verification.md) maps the real PTY run to `brief.design.pdf` and explains the generated captures.

---

## Demo — 2 min 40 s target

| Time | What to show | Point |
|---|---|---|
| 0:00–0:15 | Cover + live IRC room with the deploy discussion | A useful decision is easy to lose in a moving chat log |
| 0:15–0:45 | Select messages with Space, press r, type the decision in the TUI | The developer chooses what matters and writes the conclusion |
| 0:45–1:10 | Save, open `spindle export --id <msg-id>`, then open the NNTP article directly | The decision has a durable identity and its sources attached |
| 1:10–1:40 | Press h → phone simulator URL in the notice bar → reply in the browser `/phone` view → return to TUI | Same discussion continues from a phone |
| 1:40–2:00 | Kill the demo process, restart `spindle demo`, show the thread is still there | A pending operation recovers; cache survives restart |
| 2:00–2:25 | Show this repository's `.kiro/` directory, the P2 outbox spec, and one test run | Concrete Kiro contribution: idempotency boundary caught by spec |
| 2:25–2:40 | Close on the saved decision thread | A second life for developer conversations |

> If a feature is incomplete, cut that segment. Never present the local phone simulator as a live provider integration.

---

## Architecture

```
┌─────────────────────────────────┐
│  spindle demo / spindle serve   │
│  (single binary, loopback HTTP) │
└──────┬──────────────┬───────────┘
       │              │
  ┌────▼────┐    ┌────▼─────┐
  │  IRC    │    │  NNTP    │   ← protocol adapters (internal/wire)
  │ adapter │    │ adapter  │
  └────┬────┘    └────┬─────┘
       │              │
  ┌────▼──────────────▼─────┐
  │      workspace           │   ← domain logic (internal/workspace)
  │  outbox (SQLite/store)   │   ← persist-before-send, payload hash
  │  JSON cache (offline)    │
  └────┬──────────────┬──────┘
       │              │
  ┌────▼────┐    ┌────▼──────┐
  │   TUI   │    │  Web API  │   ← internal/tui, internal/web
  │(Bubble  │    │+ static   │
  │  Tea)   │    │  HTML/CSS │
  └─────────┘    └───────────┘
```

**Key contracts (D04–D06):**

- Server msgid preserved from IRC; never silently invented
- Operation ID generated at draft creation, persisted in SQLite before any NNTP call
- Same operation ID + same payload → idempotent (returns existing article)
- Same operation ID + different payload → `409 Conflict`
- Lost ACK → verify article by Message-ID before retrying (D06 recovery)
- Archive success (NNTP) reported separately from announcement delivery (IRC)

---

## Tests

```sh
go test ./...
```

The Go suite includes unit tests and real loopback IRC/NNTP integration tests. The complete chat → decision → reply → phone simulator → export → restart flow is in `integration_tests/`.

```sh
go test ./integration_tests -count=1
go test -race ./...
go vet ./...

# Browser journey tests; each test starts its own gateway and private fixture data.
npm ci
npx playwright install chromium
npm run test:browser

# Actual 80×24 / 120×36 terminal journeys; uses an isolated fictional workspace.
python3 -m venv work/terminal-test-env
work/terminal-test-env/bin/python -m pip install -r scripts/terminal-requirements.txt
work/terminal-test-env/bin/python scripts/test-terminal.py
```

If browser downloads are unavailable and Chrome is installed, run `PLAYWRIGHT_CHANNEL=chrome npm run test:browser`. Node and Playwright are development dependencies; the shipped gateway remains a single Go executable.

| Area | Meaningful checks |
| --- | --- |
| Protocol and storage | Opaque IRC IDs, MIME/dot-stuffing, durable payloads, migration, workspace isolation |
| Recovery | Lost ACK verified before repost, interrupted posting, durable chat/source receipts after eviction, legacy original-hash restoration, separate announcement delivery |
| Complete journey | Chat deduplication, decision/reply identity, scoped simulator, revocation, Markdown export, restart |
| Terminal | Actual PTY journey, selected source previews, Unicode cursor editing, multiline retry, private draft restart/export, handoff confirmation, malformed acknowledgements, resize, ASCII/NO_COLOR and gateway restart |
| Browser | First-use guide, source review, retries, per-thread drafts, offline recovery, hosted sessions, Telegram confirmation, focus, axe accessibility checks, 390–1440 px layouts |

Current observed results and remaining limits are in [implementation status](docs/implementation-status.md).
---

## Earlier performance measurements (loopback lab, Apple M-series)

| Metric | Observed | Target |
|---|---|---|
| Cold start (workspace.Open → IRC+NNTP ready) | ~26 ms | < 3 s |
| Send latency (IRC round-trip) | ~10 ms | < 1 s |
| Resurrect latency (NNTP post + refresh) | ~29 ms | < 2 s |
| Independent NNTP reader | ✓ confirmed | article readable |

> Targets are design goals, not performance claims. These are earlier loopback measurements; the current review does not refresh this benchmark table. Run `go test ./internal/measure/... -v` to reproduce.

---

## Kiro usage — actual evidence

This project was built in Kiro. The following are real contributions from this session (12 November 2026).

### 1. P1 — build fix caught by Kiro

Kiro identified that `tui.go` used `string(msg)` on `tea.PasteMsg`, a struct in bubbletea v2 whose string conversion requires `.Content`. The build had been failing silently in the scaffold. Kiro read the bubbletea v2 source (`paste.go`) to confirm the field name before applying the fix.

**Change:** `string(msg)` → `msg.Content` in `internal/tui/tui.go`.  
**Verified:** `go build ./...` passes.

### 2. P2 — idempotency boundary: spec → implementation → test

The protocol-contracts spec requires "reserve (workspace ID, operation ID) with a unique index" before any network call. Kiro read D06, identified that the scaffold used `RootID` (hash of sorted source IDs) as the idempotency key — which satisfies retry deduplication but not the "persist before sending" and "reject same key with different payload" contracts.

Kiro added `internal/store/` (SQLite outbox), refactored `Resurrect` to call `store.Reserve` before `news.Post`, and wrote tests that proved:
- Five retries with the same `operationID` produce one NNTP article
- Changing the title under the same `operationID` returns `ErrConflict`
- NNTP down: article does not appear saved in the snapshot

**Files changed:** `internal/store/store.go`, `internal/workspace/workspace.go`, plus tests.  
**Verified:** `go test ./internal/workspace/... ./internal/store/...` pass.

### 3. P3 — correctness finding: search key not wired

Kiro read the brief's key contract (D07: "/ searches") and found that the TUI had no `/` key handler. The nav switch fell through without entering a search mode. Kiro added the `filter` field, `"search"` mode, and updated `memory()` to apply text filtering.

**Change:** `internal/tui/tui.go` — `filter` field, `/` key, `"search"` mode handler, filtered `memory()` renderer.  
**Verified:** `go build ./internal/tui/...` passes.

### 4. P6 — independent NNTP reader check

Kiro wrote `TestMeasure_IndependentNNTPReader`: a bare `wire.NNTP` client (not going through the workspace) reads back the article posted by `Resurrect`. This confirms the archive is independently readable — a P6 exit requirement and a competition proof point.

**File added:** `internal/measure/measure_test.go`.  
**Observed result:** article found, subject and source IDs match.

---

Incremental archive reads and pagination are documented in [archive synchronization](docs/archive-sync.md). Telegram setup, private pairing and observed live-test evidence are in [Telegram continuation](docs/telegram.md). Hosted owner sign-in and scoped phone access are documented in [hosted access](docs/hosted-access.md). Authenticated IRC/NNTP setup and the disposable Ergo + INN2 interoperability command are documented in [protocol deployment](docs/protocol-deployment.md). The five follow-up changesets are tracked in [remaining work](docs/remaining-work.md).

## Gaps — not claiming

- A physical-phone test (the real Telegram round trip was observed in Telegram Desktop)
- P6 user study (3–5 consenting developers; run separately before submission)
- Manual screen-reader assessment; axe and keyboard journeys provide automated evidence only

---

## Project structure

```
cmd/spindle/        — entry point: demo, serve, tui, snapshot, export, recover, ascii
integration_tests/  — full protocol journey and Playwright browser tests
internal/
  domain/           — portable model: Message, Article, Thread, Handoff
  wire/             — IRC (IRCv3 + CAP) and NNTP adapters
  store/            — SQLite outbox: Reserve, Transition, Pending, Delivery
  workspace/        — coordination: Send, Resurrect, Reply, Handoff, Revoke
  lab/              — loopback fixtures: IRC server, NNTP server, seed data
  tui/              — Bubble Tea terminal UI
  web/              — HTTP API + embedded static (HTML/CSS/JS)
  media/            — bounded PNG/JPEG/GIF → ASCII/half-block renderer
  measure/          — P6 latency harness and independent-reader check
docs/
  starter/protocol-contracts.md   — Go interface contracts and wire examples
  design/                         — media, sharing, mobile handoff, verification
  implementation-status.md        — actual results (authoritative)
assets/brand/       — tokens, SVG logos, social card
assets/design/      — architecture, lifecycle, UI mockups
.kiro/              — specs, steering, hooks
```

---

## License

MIT — see `LICENSE` when added before submission.

---

## Sources

- [IRCv3 message tags](https://ircv3.net/specs/extensions/message-tags.html)
- [IRCv3 message IDs](https://ircv3.net/specs/extensions/message-ids.html)
- [NNTP RFC 3977](https://www.rfc-editor.org/rfc/rfc3977.html)
- [Netnews article format RFC 5536](https://www.rfc-editor.org/rfc/rfc5536.html)
- [Kiroween rules](https://kiroween.devpost.com/rules)
