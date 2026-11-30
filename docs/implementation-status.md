# Implementation status

## Current summary (22 November 2026, v0.9.0)

This table is the current state. Sections below the "Historical phase records" banner were written during the first phase pass on 12 November and are superseded where they disagree with the sections above that banner. The full phase review is in [P0-P7 review](p0-p7-review.md).

| Phase | Code exit | Evidence still open |
| --- | --- | --- |
| P0 Design baseline | Met | None |
| P1 Protocol foundation | Met: SASL, AUTHINFO, verified TLS, SQLite, reconnect backoff (PR #18), Ergo 2.19.1 and INN2 2.7.1 round trip | Met: Kiro CLI found and fixed the R10 transport-error gap, see [Kiro evidence](evidence/kiro-run.md) |
| P2 Resurrection and replies | Met: operation IDs, payload hash, lost-ACK verification, restart recovery, export | Kiro correctness session on P2 with a finding and fix: not yet. Kiro's P2 review found no defect |
| P3 Terminal and browser | Met: 80x24 and 120x36 PTY, 17 browser journeys, axe audits, 44 px targets | Walkthrough by another person; manual screen-reader review |
| P4 Mobile handoff | Met on Telegram Desktop with pairing, dedup and revocation | Physical phone; sanitized provider receipts |
| P5 Media and sharing | Media met, including the stalled-upload test (R14). Terminal sharing (D11) built in tasks T1-T16 by Kiro CLI: `spindle record`, `spindle play`, attach in TUI and browser, `spindle share` with a `/watch` viewer page; the T11 human review passed | Physical-phone playback of a recording (the phone page shows a card only) |
| P6 Validation | Interoperability, independent reader, loopback latency, archive scale, and idle demo peak memory of 22.2 MiB (one run, macOS arm64) | Developer study; install time for a person and keyboard completion unmeasured |
| P7 Judge-ready | Public repo, Apache 2.0, releases through v0.9.0 (Homebrew, Scoop, deb, rpm, apk, install scripts), judge deploy kit with share smoke test | New demo video for v0.9.0 and its YouTube upload, a deployed judge host, entrant declarations |

## Keyboard completion (23 November 2026)

Task 7.8. `scripts/test-terminal.py` now drives the core task by keyboard only in a real PTY, from a fresh data folder: chat one message, select it, resurrect it with a title and body, wait until saved, reply, and export. Arm64 Mac, macOS 26.2, Python 3.12.10, Go 1.26.4, loopback demo fixtures, three runs.

| Size | Command keys | Typed characters | Automation time |
| --- | --- | --- | --- |
| 80×24, ASCII, `NO_COLOR` | 9 | 117 | 3.60-3.61 s |
| 120×36, colour | 9 | 117 | 3.61-3.65 s |

The key counts are the result. The time is not human speed: the script waits 0.25 s after each of its 13 writes, about 3.25 s in total, and sends typed text in one write. Human completion time is part of the developer study (task 7.11).

## Reconnect recovery (23 November 2026)

`TestMeasure_ReconnectRecovery` (task 7.7) stops the IRC fixture and later the NNTP fixture, then restarts each on the same address (`lab.StartIRCAt`, `lab.StartNewsAt`). It times three things from the restart: IRC online again, NNTP online again, and the arrival on the server of a decision that was saved while NNTP was down. The decision is read back with an independent NNTP reader. The test checks that exactly one article exists for it and that it was not shown as saved while queued.

Machine: Apple M1 Pro, macOS 26.2, darwin/arm64, 8 CPUs, go1.26.4. Loopback lab fixtures. `go test -count=3 -v -run TestMeasure_ReconnectRecovery ./internal/measure`, three runs:

| Run | IRC online | NNTP online | Queued decision saved |
| --- | --- | --- | --- |
| 1 | 2,966 ms | 3,005 ms | 3,014 ms |
| 2 | 2,986 ms | 3,017 ms | 3,018 ms |
| 3 | 2,983 ms | 2,986 ms | 3,008 ms |

All three numbers come from the gateway's 3 s refresh tick, because the fixtures restarted before the next retry and no connect attempt failed. A longer outage adds the IRC backoff: 3 s ±20% after the first failed attempt, doubling up to 1 minute. Real networks add their own delay, and the IRC backoff decides when the first retry after a failed attempt happens.

Writing the test exposed a defect in the measure test helper `openWS`, not in product code. `workspace.Open` ties its background loop to the context it is given, and `openWS` cancelled that context on return, so the workspace never reconnected. `cmd/spindle` passes a context that lives as long as the process. The helper now cancels its context at test cleanup.

## Archive sync speed (22 November 2026)

From the [product review](product-review.md). A CPU profile of `TestMeasure_ArchiveScale` showed two causes of slow full sync:

- **The local NNTP server copied its whole article list on every command.** The demo and the tests use this server (`internal/lab`). One ARTICLE command cost O(n), so a full sync cost O(n²). It now hands out its list without a copy. This is safe because it never edits the list in place. Real servers such as INN2 were not affected.
- **Background catch-up slept 50 ms between pages.** The pause only has to let a waiting user action take the lock, so it is now 10 ms.

`TestMeasure_ArchiveScale` on darwin/arm64, loopback, one run each:

| Articles | Manual sync before | Manual sync after | Background before | Background after |
| --- | --- | --- | --- | --- |
| 1,000 | 162 ms | 144 ms | 987 ms | 343 ms |
| 5,000 | 1,931 ms | 673 ms | 5,953 ms | 1,604 ms |
| 10,000 | 5.5 s | 1.5 s | 13.5 s | 3.3 s |

The 1,000 and 5,000 "before" numbers come from the same day on the same Mac. The 10,000 "before" numbers come from the 21 November SQLite note below. Sync now grows about in step with the article count: 2x the articles costs about 2.1x to 2.3x the time. Each refresh still copies the in-memory article list once per 64-article page. That copy is linear per page and is left as is.

## First run, deletion, retention and archive storage (21 November 2026)

From the [deep review](deep-review.md), approved steps 2, 3, 4, 6 and 7.

- **Releases publish directly.** v0.2.0 was a draft, but GoReleaser still pushed the cask and Scoop manifest, pointing at files nobody could download. `release.draft` is now false; use `-rc` tags for trials.
- **Website command.** The landing page shows the install script and `spindle demo --tui` instead of `go run ./cmd/spindle`.
- **First run.** `--data` defaults to the user config folder (macOS `~/Library/Application Support/spindle/demo`), so `spindle demo` finds the same workspace from any directory; an existing `./.spindle` is still used. `demo --help` lists only flags demo accepts. Start output is plain lines with "Open the workspace: URL", and `--open` opens a browser. A busy port and a missing gateway now say how to fix them, on Windows too.
- **R17, remove a decision.** It asks first and says the NNTP articles and phone or Telegram copies remain. It hides the thread from every view, search and export, deletes its local image bytes, ends its handoffs, and stays hidden across restart and rescan. Restore brings back the text. Browser: **Remove from workspace** and a **Workspace data** panel. TUI: `D`.
- **R18, retention.** Received messages can be kept forever (default), 7, 30, 90 or 365 days. Messages a decision or operation uses are never removed.
- **Archive in SQLite.** Articles and the sync cursor moved from the JSON cache into the existing SQLite store, written per page in one transaction. Existing caches migrate on first open. The JSON cache no longer carries the archive, so a chat message no longer rewrites every article. Manual sync of 10,000 articles: 8.5 s before, 5.5 s after (one run, this Mac). Background catch-up of 10,000: 13.5 s, of which about 7.8 s is the 50 ms pause between pages.

Checks: `go test -race ./...` and `go vet ./...` pass; new tests cover each item, including a browser journey with an axe check of the removal dialog. The full browser and PTY suites run in CI.

## R10-R16 and packaging (21 November 2026)

| Requirement | State | Proof |
| --- | --- | --- |
| R10 transport errors | Done (Kiro CLI, PR #20) | `internal/wire/transport_errors_test.go` |
| R11 device denial | Done before; now traced | access session tests |
| R12 archive scale | **Fixed and limited.** Background sync read one 64-article page every 3 s, so 1,000 articles took 45.4 s and 10,000 about 8 minutes. While behind, the gateway now refreshes after 50 ms. Each refresh is still one bounded page. | 1,000 articles: 1.1 s. 5,000: 6.6 s. `TestMeasure_ArchiveScale` now fails above its limits. |
| R13 attachment envelope | Done before; traced | media and store tests |
| R14 stalled render | Done (PR #20) | `TestStalledImageUploadsDoNotBlockChatOrDecisions` |
| R15 Telegram filtering | Done before; traced | `TestTelegramPairDeliverRouteReplayRestartAndRevoke` |
| R16 install time | Machine part measured. Person part open. | `scripts/measure-install.sh`: clean source build to first decision 51.2 s on this Mac, mostly module download. Installed release binary to first decision 482 ms. |

**Packaging.** GoReleaser builds macOS, Linux and Windows on amd64 and arm64, plus deb, rpm and apk packages, a Homebrew cask and a Scoop manifest. Install scripts for sh and PowerShell verify SHA-256. A tag push creates a draft release. See [Installing Spindle](install.md) for what ran where. Linux packages, the Windows script and the judge stack are checked only in CI.

**Judge route.** `deploy/judge/` runs the gateway with Ergo and INN2 behind one HTTPS port, with owner sign-in. `smoke.sh` checks it end to end. No public host has been deployed yet. Hosting and sharing the token are the owner's steps.

## Archive scale and stalled uploads (21 November 2026)

**Archive scale (R12).** `go test -v -run TestMeasure_ArchiveScale ./internal/measure` on darwin/arm64, 8 CPUs, Go 1.26.4, loopback lab fixtures, one run each. Heap is Go `HeapAlloc` after a forced GC in the test process. It includes the lab servers, so it overstates the gateway. It is not process RSS.

| Articles | First page | Full sync | Restart from cache | Heap |
| --- | --- | --- | --- | --- |
| 1,000 | 26 ms | 299 ms | 37 ms | 3.0 MiB |
| 2,500 | 33 ms | 1,110 ms | 24 ms | 4.1 MiB |
| 5,000 | 37 ms | 2,922 ms | 36 ms | 8.1 MiB |
| 10,000 | 42 ms | 8,529 ms | 62 ms | 10.8 MiB |

The first page and restart stay flat. Full sync grows faster than linearly: 2x the articles costs about 2.6x to 2.9x the time. A CPU profile at 10,000 articles puts about 12% of samples in `domain.SaveJSON` during refresh, which suggests the JSON cache is rewritten on every 64-article page. This is a lead, not a measured cause. No limit is set yet. The test defaults to 1,000 and 5,000 so CI stays quick.

**Stalled uploads (R14).** New test `TestStalledImageUploadsDoNotBlockChatOrDecisions` opens three uploads that never send a body. That is one more than the two image workers. Chat, decision saving and `/api/state` must answer within 1 s, and each upload must end by itself.

The test failed first. The third upload got `ErrBusy` at once, but the handler's deferred `SetReadDeadline(time.Time{})` cleared the 2 s read deadline. `net/http` then drained the unread body before replying, so the 429 never arrived and the connection stayed open. The fix in `internal/web/media.go` keeps the deadline. With it, the busy upload gets a 429 at about 2 s, the other two get 504, and chat and saving were not delayed. The test fails on the old code and passes with `-race` on the new code. This defect was found by that test in a Kiro Crew session, not by Kiro CLI.

## Revision 1 gap closure

The supplied revision report was checked against the implementation. Structured network/event/account identities, durable attachment envelopes and private image previews now work through storage, NNTP, APIs, TUI and browser. The mobile view separates live chat, decision list and the selected thread. Pairing shows waiting/confirmation/expiry, and unread messages have a NO_COLOR text marker.

Go race/vet, 17 browser journeys, the expanded actual PTY run and independent Ergo/INN2 checks passed. See [requirement dispositions and verification](revision-one.md), [images](media.md) and [unrecorded evidence templates](evidence/README.md). This revision was implemented with Codex; it does not add Kiro execution or human-study evidence.

Updated 12 November 2026.

## Submission and README refresh

The README now leads with the working product, a consistent `bin/spindle` quickstart, actual terminal captures and a [2:27 screen recording](https://github.com/decionis/spindle/blob/e060fff80b6061945bc45b72c730e5fbd2f28e1c/assets/demo/README.md). The revised Devpost story, 14 tags, repository link and two screenshots were saved and verified on the project page. The Kiro report describes the author's use of KiroCrew, agents, context, specs and steering in first-person language; the challenges and feedback use the same voice. The technology-requirement answer was also saved and verified in the judge-facing form.

The recording closes with a screen capture of that written report and feedback. The report is the author's account; it does not depict a Kiro tool invocation. [Submission readiness](submission-readiness.md) tracks supporting evidence, the private repository, missing license, empty YouTube field and remaining entrant declarations.

## Terminal alignment with the design PDF

The terminal now follows PDF pages 8 and 14–16: the room/live/decision layout, shared palette, text focus and saved-source cues, retained selected context above the editor, cursor editing, explicit multiline chat, title/body navigation, scoped handoff confirmation and private Markdown export. Drafts remain visible during a pending send; source previews survive live-cache eviction and terminal restart. Queued, checking, saved-with-announcement-pending, offline and revoked states remain distinct.

The expanded actual PTY journey covers 80×24 and 120×36 in color and ASCII/NO_COLOR, including three retained sources, two replies, export and gateway restart. [Terminal verification](terminal-verification.md) records the commands, captures and evidence limits.

## Follow-up 5/5 — durable client recovery and terminal verification

Own-message receipts and received source context now persist in SQLite independently of the 200-message live window. Kept terminal drafts persist in a private file bound to the gateway and workspace, including the original retry ID, selected sources and reply target. Submission waits for local persistence; truncated acknowledgements retain an immutable retry draft. Old outbox rows without payloads can confirm the original NNTP article or restore a supplied original whose legacy hash matches.

The actual PTY journey found and fixed an immediate-save/reply race. It checks 80×24 ASCII/NO_COLOR, 120×36 color, resizing, draft/process restart, source selection, reply and simulator continuation, source scrolling, export, search, gateway restart and Ctrl+C. Captured terminal cells are rendered to PNG under ignored `work/terminal-demo/`. See [terminal verification](terminal-verification.md).

Browser checks now include axe audits and explicit Telegram confirmation/uncertain-delivery retry. They found and fixed an invalid ARIA label, keyboard-inaccessible scrolling regions and lost focus when a background reply replaced a dialog's originating button. All 14 browser journeys pass (27.6 seconds), as do the actual PTY journey, Go race suite, vet, headless demo and independent Ergo/INN2 checks. Current browser/terminal evidence and their limits are recorded in the verification guide; the CI workflow runs both on every PR.

The baseline and all five follow-ups passed hosted CI and are integrated into `master`. See [five-PR work split](remaining-work.md).

## Follow-up 4/5 — incremental archive

Removed the 512-article limit, added bounded NNTP pages and an atomic persisted cursor, and indexed thread assembly with visible missing-root reconciliation. The HTTP archive endpoint pages/searches by Message-ID and the browser renders tabs in batches. Race tests pass with a 1,026-article archive, restart, sparse ranges and failed cache writes. All 12 browser journeys and independent Ergo/INN2 interoperability pass. See [archive synchronization](archive-sync.md) for behavior and the retained full-cache boundary. PRs #8 and #9 also passed hosted CI.

## Follow-up 3/5 — Telegram

Added explicit private-account pairing, owner confirmation, exact summary preview, provider receipt routing, persisted inbound cursor/update journal, stable reply operations, rate-limit recovery and honest uncertain delivery. Go race integration tests and all 10 browser journeys pass. A real browser → Telegram Desktop → NNTP → IRC round trip was observed using the newly created SpindleBot; the handoff was then revoked. See [Telegram setup and evidence](telegram.md). A physical-phone test remains distinct from this Desktop observation.

## Follow-up 2/5 — hosted owner and device sessions

Added explicit HTTPS deployment, owner sign-in, expiring hashed sessions, CSRF checks, bounded login attempts and one-use phone links. Devices receive only the chosen thread and lose access immediately when the handoff ends. CLI/TUI credentials require verified HTTPS and stay at the configured origin. Session persistence, replay, cross-thread denial, revocation and TLS credential containment pass Go race tests. The nine existing browser journeys still pass; the new separate-browser HTTPS journey is verified with this changeset.

See [hosted access](hosted-access.md) for deployment and pairing. PR #7's unit/browser and independent-server CI jobs passed.

## Follow-up 1/5 — authenticated protocols

Implemented IRC SASL PLAIN, NNTP AUTHINFO, private CA configuration and verified TLS. The independent server test found and fixed an NNTP header-folding incompatibility that the local fixture accepted. `bash scripts/test-interop.sh` now passes against Ergo v2.19.1 and INN2 2.7.1, including server-assigned IRC IDs, Unicode posting, reply References and a separate NNTP reader. The Go race suite and vet pass; certificate rejection, failed authentication and SASL chunking are covered. PR #6's hosted CI checks also passed.

See [protocol deployment](protocol-deployment.md) and the [five-PR work split](remaining-work.md). Human studies and real provider/device validation remain separate evidence requirements.

## Baseline Codex review — chat, onboarding and recovery

`master` was fast-forwarded to `2402b46`; the review changes are on `codex/chat-onboarding-journey`. This review was performed in Codex. The earlier phase entries below are historical implementation records, not evidence of new Kiro work.

- The outbox now persists the immutable article/source snapshot, verifies its Message-ID before retrying, recovers queued/uncertain/interrupted posts, and records archive completion and the separate announcement atomically. SQLite settings use the driver's supported pragma syntax, with migration for existing databases.
- The API reports unconfirmed durable work with HTTP 202 and `state: queued`; failed submitted drafts remain visible and have an explicit retry route. Saved articles do not become unsaved when an IRC announcement fails. Revoked phone handoffs cannot produce new queued posts or announcements.
- The browser has a first-use guide, explicit source review, tab-local draft retention, stable retry IDs, per-thread replies, independent connection states, searchable replies, and focus recovery. It labels fixture and simulator behavior explicitly.
- The phone view fetches only its selected thread. This is a loopback scope improvement; it is not hosted authentication.
- The TUI uses the same filtered thread for display and actions, pins reply targets across refreshes, keeps cancelled drafts within the UI session, and exposes source/export actions.
- Added `integration_tests/`, browser fixtures that start isolated gateways, TUI keyboard tests, storage migration tests, opaque-source-ID round trips, and a CI workflow.

See [implementation review](implementation-review.md) for findings, acceptance cases and remaining scope. Verification completed on macOS arm64 with Go 1.26.4, Node.js 20.20.0 and Playwright 1.65.0 using installed Chrome.

| Check actually run | Result |
| --- | --- |
| `go test -race -p 1 ./... -count=1 -timeout 90s` | PASS across all packages |
| `go test -race ./integration_tests ./internal/tui -count=1 -timeout 60s` | PASS, including the extended failure/retry and new-decision focus cases |
| `go vet ./...` | PASS |
| `PLAYWRIGHT_CHANNEL=chrome npm run test:browser -- --workers=1` | 9 passed, 17.1 s |
| `bash scripts/demo.sh --headless` | PASS, including idempotency, conflict, simulator, export and restart |
| `node --check internal/web/static/app.js` and `git diff --check` | PASS |
| Browser layout checks | No horizontal overflow and primary controls at least 44×44 px at 390, 768, 1280 and 1440 px |
| Visual inspection | Reviewed the generated 390 px and 1280 px workspace captures |

The 7 Go integration scenarios cover the complete journey, lost acknowledgement, source eviction, announcement recovery, revocation before recovery, conflicting archive content, and recovery while the gateway stays open. The 6 TUI tests exercise routing, drafts, queued feedback, search, bounded rendering and focus on a newly saved decision.

Initial verification attempts ran out of local disk space; after clearing generated Go build cache, the reported checks were rerun successfully. The bundled Chromium download failed with a network reset, so browser verification used the installed Chrome channel. The CI workflow is added but has not been run on GitHub in this review. Browser captures remain generated artifacts under ignored `test-results/`.

### Remaining product boundaries

- Authenticated Ergo/INN2 interoperability is now demonstrated by follow-up 1/5; hosted browser/device sessions are implemented by follow-up 2/5.
- Phone continuation supports one-use scoped HTTPS sessions as well as the local simulator. Telegram pairing and a live Desktop round trip are implemented and observed in follow-up 3/5.
- Archive reads now use bounded pages with a persisted cursor and orphan reconciliation; the local offline cache remains a complete retained view.
- Confirmed chat retries deduplicate from a durable SQLite ledger after live-cache eviction and restart. IRC delivery without a received/persisted echo can still be uncertain; transport-level exactly-once delivery is not promised.
- Browser drafts survive reloads in one tab; TUI drafts survive process restart in private device storage. Legacy pending operations can verify the remote original or restore exact original content against their stored hash. Lost text cannot be reconstructed.
- The local source journal retains received messages without automatic expiry so old selected drafts remain usable. It currently has no retention-management UI. Archive cache reads retain the full locally known archive, as documented in follow-up 4/5.
- User studies, independent accessibility review and submission materials are not complete.


---

# Historical phase records (12 November 2026)

The sections below record the first pass over each phase. Statements such as "JSON files", "no SASL", "P3 gaps" and "simulator only" were true then and are superseded by the sections above. They are kept as a record of what was tested at the time.

## Documentation baseline (P0)

Design and execution package complete. All D01–D17 sections authored; brand assets, diagrams, and PDF present.

## Protocol boundary work (P1, historical)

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

## Decision resurrection (P2, historical)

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

- Resolved by the Codex review above: recovery runs on Open and while the gateway remains open.
- WAL and foreign-key pragmas are now verified against the actual driver. Checkpoint/load tuning remains unmeasured.

## Terminal and browser experience (P3, historical)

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

- Resolved: Bubble Tea Update/View can be tested without a TTY; keyboard target, draft and layout tests were added.
- Resolved: real 80×24 and 120×36 PTY captures, including selected-context composition, were visually compared with the PDF. The current harness also interprets the terminal’s scrolling-region commands and cell background colors.
- Browser focus and journey coverage added with Playwright; see current verification results.
- Browser checks cover primary control bounds at 390, 768, 1280 and 1440 px; independent accessibility review remains open.

## Mobile handoff, simulator path (P4, historical)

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

## Media renderer (P5, historical)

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

## P6 validation tooling (historical)

**5 measurement tests** (`internal/measure/measure_test.go`, all pass):

| Metric | Observed (loopback, Apple M-series) | Target |
|---|---|---|
| Cold start | ~26 ms | < 3 s |
| Send latency | ~10 ms | < 1 s |
| Resurrect latency | ~29 ms | < 2 s |
| Independent NNTP reader | confirmed | readable |
| Reconnect: offline state surfaced | confirmed | < 5 s |

P6 user study requires human participants — run separately before submission.

## P7 submission materials (historical)

The current [README](../README.md), [Devpost story](devpost.md), [first-person Kiro report](kiro-development.md), [recording guide](demo-script.md) and [screenshot gallery](../assets/screenshots/README.md) document the project and available evidence. `bash scripts/demo.sh --headless` remains the reproducible smoke rehearsal.

Public repository access, an explicit license, the YouTube demo, judge access and final entrant declarations remain outstanding. A physical-phone run, user study and manual accessibility assessment remain distinct from the observed Telegram Desktop and automated tests. See [submission readiness](submission-readiness.md) for current state.
