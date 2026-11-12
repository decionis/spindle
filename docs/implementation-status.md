# Implementation status

Updated 12 November 2026.

## Documentation baseline (P0)

Design and execution package complete. All D01–D17 sections authored; brand assets, diagrams, and PDF present.

## Protocol boundary work (P1 — in progress)

### What was done in this session (12 November 2026)

**Build fix.** `internal/tui/tui.go` used `string(msg)` on a `tea.PasteMsg` struct; corrected to `msg.Content` for bubbletea v2 API compatibility. Build now passes: `go build ./...` exits clean.

**P1 protocol boundary tests added.** `internal/wire/roundtrip_test.go` covers all four P1 exit criteria:

| Criterion | Test | Result |
| --- | --- | --- |
| Two clients exchange a real IRC message; server ID recorded | `TestIRC_ServerIDPreserved` | PASS |
| UTF-8 NNTP article round-trips (MIME, dot-stuffing, References, SourceIDs) | `TestNNTP_ArticleRoundTrip` | PASS |
| Restart preserves cache | `TestWorkspace_RestartPreservesCache` | PASS |
| Missing capabilities produce a clear error | `TestIRC_NoCapsRejected` | PASS |
| MIME encode/decode unit | `TestEncodeDecodeArticle_RoundTrip` | PASS |

Run: `go test ./internal/wire/... -v -timeout 30s` — all 5 tests pass in ~1 s.

### Deviations from protocol-contracts.md recorded

| Contract | Scaffold | Impact |
| --- | --- | --- |
| `SourceRef` has `NetworkID`, `EventID`, `ActorID` | `domain.Message` has `ID` (server msgid); network identity implied by `Config.IRC`; no `ActorID` | Acceptable for P1 single-network; must be explicit in P2 for multi-network or provider receipts |
| Operation ID generated at draft time, persisted before send | `Resurrect` derives a deterministic `RootID` (hash of sorted source IDs) used as the NNTP Message-ID; no separate workspace-scoped operation ID or payload hash table | Satisfies idempotent retry (same selection → same ID); does not satisfy D06 "persist before sending" or "reject same key with different payload" — needs `Operation` type and outbox in P2 |
| SQLite for cache/outbox | JSON files (`workspace.json`, `news.json`) | Tests pass on JSON; SQLite migration is P2 work |
| `ArchivePort`, `LivePort`, `Outbox` interfaces | These interfaces are not defined; adapters are concrete types | Seam is implied but not explicit; refactor at P2 boundary |

### Remaining P1 gaps

- No SASL authentication in IRC adapter (fixture does not require it; real server integration will).
- No reconnect/backoff test (the workspace has a 3 s ticker but no exponential backoff).
- No TLS verification test for remote endpoints (Dial enforces TLS for non-loopback; not covered by a test).
- Lab fixture tests only — independent Ergo + INN2 round-trip not yet demonstrated.

## Decision resurrection (P2 — in progress, 12 November 2026)

### What was done

**SQLite outbox added** (`internal/store/`). Pure Go via `modernc.org/sqlite`.
- `Reserve(workspaceID, operationID)` persists before any NNTP call
- Same key + same hash → idempotent return; same key + different hash → caller detects conflict
- `Transition()` through queued → posting → uncertain → saved / failed
- `Pending()` for restart recovery of queued/uncertain operations
- `EnqueueDelivery()` / `PendingDeliveries()` — archive success tracked separately from IRC announcement (D06)

**`workspace.Resurrect(ctx, operationID, ids, title, summary)`** refactored:
- Persist-before-send: reserve in SQLite before any NNTP call
- Lost-ACK recovery: uncertain POST → verify article by Message-ID before failing
- Payload conflict detection: same opID + changed content → `ErrConflict`
- IRC announcement enqueued as a separate delivery row

**`workspace.Reply()`** follows the same outbox pattern.

**Tests added** (all pass, ~1 s each package):

| Test | Criterion | Result |
| --- | --- | --- |
| `TestReserve_Idempotent` | 5 reserves, same key → same record | PASS |
| `TestReserve_Conflict` | Same key, different hash → original preserved | PASS |
| `TestTransition` | State progression | PASS |
| `TestPending` | Queued + uncertain in restart list; saved excluded | PASS |
| `TestDelivery` | Queue, fetch, mark-sent | PASS |
| `TestPayloadHash_Deterministic` | 64-char hex, stable, differs on input change | PASS |
| `TestResurrect_FiveRetriesOneArticle` | 5 Resurrect calls → 1 NNTP article | PASS |
| `TestResurrect_PayloadConflict` | Changed title on same opID → ErrConflict | PASS |
| `TestPhoneReply_Deduplicated` | 2 phone replies with same requestID → 1 article | PASS |
| `TestResurrect_NNTPDownStaysUnsaved` | NNTP down → error; no article in snapshot | PASS |

### Deviations from protocol-contracts.md (P2)

- No automatic recovery worker on Open() — `Pending()` is available; the worker loop that retries queued/uncertain operations on startup is not yet wired (P2 follow-on)
- SQLite WAL checkpoint tuning not done

## Terminal and browser experience (P3 — in progress, 12 November 2026)

### What was done

**TUI additions:**
- `m.filter` field added to model
- `/` key in navigation mode → opens `"search"` input mode
- `Enter` in search mode applies filter to decisions pane
- `Esc` in navigation mode clears both selection and filter
- `memory()` renderer applies text filter to subject + body; shows "no matches" state
- Footer updated to show `/ search`
- Mode labels updated to include "Filter decisions"

**Web handler tests added** (`internal/web/server_test.go`, 8 tests, all pass):

| Test | Criterion | Result |
| --- | --- | --- |
| `TestHandler_State` | /api/state returns expected fields | PASS |
| `TestHandler_CrossOriginRejected` | Cross-origin Origin header → 403 | PASS |
| `TestHandler_MissingClientHeader` | Missing X-Spindle-Client on mutation → 403 | PASS |
| `TestHandler_ResurrectRequiresOperationID` | Missing operation_id → 400 | PASS |
| `TestHandler_ResurrectConflict409` | Same opID, different title → 409 | PASS |
| `TestHandler_MessageIdempotent` | Same request_id + text → same message ID | PASS |
| `TestHandler_Export` | /api/export returns Markdown with Message-ID | PASS |
| `TestHandler_EventsSSE` | /api/events returns text/event-stream with initial frame | PASS |

### Remaining P3 gaps

- No TUI keyboard test (Bubble Tea programs require a real TTY; not automatable in unit tests)
- No multi-width layout capture (80×24 and 120×36 correctness requires visual inspection)
- No dialog focus restoration test (web — JSDOM or Playwright needed)
- Primary touch target size (≥44×44 px) not validated (requires browser testing)

## Mobile handoff — simulator path (P4 — in progress, 12 November 2026)

### What was done

**Handoff tests added** (`internal/workspace/handoff_test.go`, 5 tests, all pass):

| Test | Criterion | Result |
| --- | --- | --- |
| `TestHandoff_InvalidTicketRejected` | No ticket → error | PASS |
| `TestHandoff_DuplicateReplyDeduped` | Same requestID → one reply article | PASS |
| `TestHandoff_ReplyReferences` | Reply article has correct References to root | PASS |
| `TestHandoff_RevokeStopsDeliveries` | Revoke → new replies rejected; archive intact | PASS |
| `TestHandoff_Idempotent` | Same thread → same ticket within 24 h | PASS |

All tests use the labeled LOCAL SIMULATOR path (`origin: "phone-simulator"`). Telegram and other provider integrations are not configured.

### Not claiming

- Real phone receives a decision (requires Telegram token and test account)
- Telegram Bot API: pairing, long polling, webhook, update deduplication
- Unrelated-chat and wrong-thread filtering for provider updates

## Media rendering (P5 — complete, 12 November 2026)

**14 tests added** (`internal/media/media_test.go`, all pass):

| Test | Criterion | Result |
|---|---|---|
| PNG/JPEG/GIF produce output | Valid images render non-empty output | PASS |
| NO_COLOR no escapes | ASCII ramp only, no ANSI bytes | PASS |
| TrueColor escapes present | `\x1b[` appears in truecolor output | PASS |
| No control seep-through | Control bytes from metadata absent | PASS |
| Width bounds (8–160) | Outside range → error; at limits → valid | PASS |
| Oversized bytes (>10 MiB) | Error before decode | PASS |
| Oversized dimensions (>4096) | Error via crafted PNG IHDR | PASS |
| Corrupt data | Error, never panic | PASS |
| Aspect ratio | Height proportional; 1–100 lines | PASS |

Terminal sharing (asciicast) not implemented — out of competition-critical path scope.

## P6 — Validation tooling (complete, 12 November 2026)

**5 measurement tests** (`internal/measure/measure_test.go`, all pass):

| Metric | Observed (loopback, Apple M-series) | Target |
|---|---|---|
| Cold start | ~26 ms | < 3 s |
| Send latency | ~10 ms | < 1 s |
| Resurrect latency | ~29 ms | < 2 s |
| Independent NNTP reader | confirmed | readable |
| Reconnect: offline state surfaced | confirmed | < 5 s |

P6 user study requires human participants — run separately before submission.

## P7 — Submission README and demo script (complete, 12 November 2026)

- `README.md`: install, architecture, test table, measured performance, Kiro evidence, gaps
- `scripts/demo.sh`: 12-step smoke test; `bash scripts/demo.sh --headless` exits 0

**Outstanding (owner):**
- Record YouTube demo, add LICENSE, publish public repository, run P6 user study, add Telegram test account, run against independent Ergo + INN2 servers, fill Devpost fields.

### Not done / not claimed

No live Telegram or other messaging integration has been configured or tested. No messages sent to external people. The Kiro configuration is prepared material; this session is the first actual Kiro execution session. Design mockups are illustrations of intended behavior, not screenshots of a validated application. The local protocol fixture must remain labeled as a fixture.
