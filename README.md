# Spindle

**A second life for developer conversations.**

IRC discussion → selected, human-authored NNTP decision → opt-in mobile continuation.

Kiroween 2026 · Category: **Resurrection** · Deadline: 4 December 2026, 23:00 Europe/Stockholm

---

## What it does

One action: **Resurrect**. Select 1–12 messages from a live IRC room, write the decision in your own words, and preserve both together as a portable NNTP article. Replies stay attached to the same thread across terminal and phone.

```
# start the local demo (lab IRC + NNTP fixture, fictional sample team)
spindle demo --tui

# connect to real servers
spindle serve --irc ircs://irc.example.com:6697 \
              --nntp nntps://news.example.com:563 \
              --nick yourname
```

The gateway runs at `http://127.0.0.1:7331` by default. Open `/app` in a browser for the workspace view, or use the `--tui` flag for the terminal UI.

---

## Install

**Requires Go 1.22 or later.**

```sh
git clone https://github.com/decionis/spindle.git
cd spindle
go build -o spindle ./cmd/spindle
./spindle version
```

No external runtime, CGO, or system libraries are required. `modernc.org/sqlite` is a pure-Go SQLite driver included in `go.sum`.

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

42 tests across 5 packages, all pass in ~5 s on a loopback fixture.

| Package | Tests | What they cover |
|---|---|---|
| `internal/wire` | 5 | IRC server ID, NNTP round-trip, restart cache, missing caps, MIME/CRLF |
| `internal/store` | 6 | Idempotent reserve, conflict detection, state transitions, delivery queue |
| `internal/workspace` | 14 | 5-retry dedup, payload conflict, phone reply dedup, restart, handoff |
| `internal/web` | 8 | Security headers, 403, 409, SSE, export, idempotent message |
| `internal/media` | 14 | PNG/JPEG/GIF render, NO\_COLOR, escapes, bounds, corrupt input |
| `internal/measure` | 5 | Cold start, Send latency, Resurrect latency, independent reader, reconnect |

---

## Measured performance (loopback lab, Apple M-series)

| Metric | Observed | Target |
|---|---|---|
| Cold start (workspace.Open → IRC+NNTP ready) | ~26 ms | < 3 s |
| Send latency (IRC round-trip) | ~10 ms | < 1 s |
| Resurrect latency (NNTP post + refresh) | ~29 ms | < 2 s |
| Independent NNTP reader | ✓ confirmed | article readable |

> Targets are design goals, not performance claims. These are loopback measurements. Run `go test ./internal/measure/... -v` to reproduce.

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

## Gaps — not claiming

- Independent Ergo + INN2 round-trip (lab fixture only)
- Telegram Bot API (no token configured; simulator path tested)
- SASL IRC authentication
- Real device receives a decision
- P6 user study (3–5 consenting developers; run separately before submission)

---

## Project structure

```
cmd/spindle/        — entry point: demo, serve, tui, snapshot, export, ascii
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
