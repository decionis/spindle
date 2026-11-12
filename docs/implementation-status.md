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

### Not done / not claimed

No live Telegram or other messaging integration has been configured or tested. No messages sent to external people. The Kiro configuration is prepared material; this session is the first actual Kiro execution session. Design mockups are illustrations of intended behavior, not screenshots of a validated application. The local protocol fixture must remain labeled as a fixture.
