# Spindle implementation plan

Design baseline v1.0 · 12 November 2026

Read brief.concept.md, then brief.design.pdf / brief.design.md. IDs D01-D17 are stable references: the PDF cover is page 1, and D01 begins on page 2. This plan starts with documentation and does not mark exploratory code as completed work.

## Delivery principles

Ship one coherent chat-to-decision-to-phone experience before adding media or another bridge. Use real IRC and NNTP connections. Label fixtures. Record measured results and actual Kiro contributions; omit unverified pitch claims.

Dates are estimates for one experienced builder. Shift them within the buffer as needed. If capacity tightens, cut media and sharing before weakening identity, persistence, or the demo.

## P0 — Design baseline

**Target:** 12-14 November. **Design:** D01-D03, D07-D09, D12-D17. **Depends on:** nothing.

Deliver the named briefs, editable design source, brand assets, desktop and phone mockups, architecture diagrams, input controls, and this plan. Keep consequential open decisions explicit: hosting budget, independent IRC/NNTP test environment, and access to a Telegram test identity.

**Exit:** every requested documentation item maps to an artifact; assets match the palette and controls; the PDF is rendered and visually checked; implementation status distinguishes planning from working code. This completes preparation, not application acceptance.

## P1 — Reproducible protocol foundation

**Target:** 15-17 November. **Design:** D04-D06, D14. **Detail:** docs/starter/protocol-contracts.md. **Depends on:** P0.

- Review the scaffold against the contracts; keep useful isolated code and record deviations.
- Establish a GitHub-ready repository, selected open-source license, reproducible dependencies, build command, and versioned configuration. Track .kiro/; exclude tokens and runtime data.
- Use Go for the gateway and Bubble Tea client. Separate protocol adapters from presentation.
- Use local fixtures for fast tests, then independent Ergo and NNTP servers for interoperability. Prefer private INN2 with a dedicated test group; verify its distribution-specific authentication and TLS configuration.
- Implement capability negotiation, timeouts, reconnect/backoff, TLS verification, and authenticated sessions. Keep credentials out of source and logs.
- Add SQLite migrations for identities, cached articles, source links, operation IDs, pending deliveries, and bridge mappings. NNTP remains authoritative for posted articles.

**Exit:** two clients exchange a real IRC message; its server ID is recorded; a UTF-8 NNTP article round-trips with MIME and dot-stuffing intact; restart preserves cache; unsupported capabilities produce a clear error.

**Evidence:** setup transcript, exact versions, sanitized wire receipts, and an actual Kiro session addressing a protocol boundary. Do not claim a speedup without comparison.

## P2 — Decision resurrection and durable replies

**Target:** 18-20 November. **Design:** D05-D07, D14. **Depends on:** P1.

Implement selection, a human-edited title/body, and an immutable source snapshot. Persist an operation ID before sending and reuse it on retry; compare payload hashes to reject conflicting reuse. Derive Message-ID from the operation namespace, not display text. Preserve References for replies and the source-to-article map.

Drive draft → queued → posting → saved or failed. If an acknowledgement is lost, verify the intended Message-ID before reposting. Report archive success separately from failed IRC announcements. Add restart recovery, orphan-reference display, local cache, and Markdown export.

**Exit:** the golden path survives restart; five retries yield one logical decision; changed content under the same operation ID conflicts; a replayed phone update yields one correctly threaded reply; failed archive writes never appear saved. An intentional new operation may use the same source messages.

**Evidence:** integration tests for partial failures and identity, plus a Kiro spec/correctness session with a concrete finding and fix.

## P3 — Terminal and browser experience

**Target:** 20-23 November. **Design:** D07-D09, D12-D14. **Assets:** assets/design/ui-*.svg and assets/brand/tokens.css. **Depends on:** P2; visual work can begin once its contracts are stable.

Implement TUI command/typing modes, focus, selection count, source disclosure, and separate connection status. At narrow widths use one pane with tab switching. Support NO_COLOR and safe Unicode.

Build the website and browser workspace from the same tokens and vocabulary. Use semantic HTML, forms, dialogs, searchable decisions, export, and responsive layouts. Retain unsent text on reconnect. Keep protocol details behind an optional disclosure.

**Exit:** complete the core task by keyboard; no overflow at 390, 768, 1280, and 1440 px; readable TUI at 80×24 and 120×36; dialog focus restoration; loading, empty, offline, failed, saved, and retry states; primary touch targets at least 44×44 px; status communicated beyond color.

**Evidence:** desktop/phone captures, terminal capture, and a walkthrough by another person.

## P4 — One real mobile handoff

**Target:** 23-26 November. **Design:** D09, D14. **Detail:** docs/design/mobile-handoff.md. **Depends on:** P2 and P3 phone view.

Use a labeled local simulator to test mapping. Then add the official Telegram Bot API: explicit pairing, allowed chat IDs, selected-thread sharing, incoming update deduplication, receipt mapping, and revocation. Use long polling locally or an authenticated HTTPS webhook when hosted.

Use an explicitly chosen test account or consenting participant. Never relay a whole private channel when someone becomes idle. Do not assume bot conversations are end-to-end encrypted or associate identities by display name.

**Exit:** a real phone receives the selected decision; a reply yields one NNTP article with correct References; the terminal gets one attributed receipt; unrelated chats, duplicates, wrong threads, and revoked mappings are handled. If incomplete, identify the phone path as a simulator everywhere.

**Evidence:** sanitized provider receipts and a real-device round trip. Keep tokens and personal identifiers out of the public repository.

## P5 — Optional media and terminal sharing

**Target:** 26-28 November, after P4 is reliable. **Design:** D10-D11. **Detail:** docs/design/media-and-sharing.md. **Depends on:** P2-P4.

Start with bounded local PNG/JPEG previews. Default to text/alt text, with requested color half blocks or ASCII fallback. Enforce byte, pixel, timeout, and concurrency limits. Keep bytes outside NNTP and include metadata plus content hash in the article.

For sharing, begin with local asciicast playback or a read-only terminal stream, explicit start/stop, visible consent indicator, and expiring access. Never replay arbitrary terminal escapes or grant remote control. GUI video, WebRTC-to-braille, PAR2, libp2p, and extra messenger bridges remain out of scope.

**Exit:** invalid/oversized input falls back safely; rendering does not freeze chat; stopping ends the stream; exports remain useful without graphics. Cut the feature from the demo if it obscures the main task.

## P6 — Independent validation and impact

**Target:** 28-30 November. **Design:** D01-D02, D14-D15. **Depends on:** P4; P5 optional.

With three to five consenting developers, compare finding a decision's rationale in a plain transcript versus Spindle. Counterbalance order. Record completion, time, hesitation, trust in sources, and willingness to reuse it. Report the small sample honestly.

Measure install time, cold start, memory, local action latency, reconnect recovery, and keyboard completion on a documented machine/dataset. Targets are not results. Run meaningful unit, integration, race, and interoperability checks; broaden testing only when findings warrant it.

**Exit:** three repeatable clean-data demos; an independent NNTP reader can read the archive; browser and terminal agree on identity; no known failure claims success while losing an article. Record limitations and select the category based on the demonstrated product.

## P7 — Judge-ready materials

**Target:** 30 November-2 December; keep 3-4 December as buffer. **Design:** D02, D15-D17. **Depends on:** P6.

Prepare the sub-three-minute demo, product explanation, fresh-install guide, public GitHub repository with license and .kiro/, and working test access. Build the Kiro writeup from real session evidence. Never invent logs, screenshots, feature usage, user outcomes, or performance.

Suggested 150-second story: 0-20 problem; 20-55 live discussion and Resurrect; 55-85 sources and an independent NNTP reader; 85-115 phone reply and terminal return; 115-140 meaningful Kiro contribution; 140-150 audience and observed result.

**Exit:** demo claims are reproducible; links and fresh installation work; secrets and asset attribution are checked; entrant verifies current rules and eligibility. Publishing, participant outreach, and contest submission are separate explicit actions.

## Acceptance traceability

| Requirement | Design | Minimum proof |
| --- | --- | --- |
| Stable identity | D05-D06 | Retry, conflicting-payload, and orphan-reference tests |
| Real protocol use | D04-D05 | Independent IRC/NNTP server and reader round trip |
| Durable acknowledgement | D06, D14 | Lost receipt, failed write, restart recovery |
| Keyboard/responsive UX | D07-D09, D13 | Core task at specified sizes without a mouse |
| Mobile scope/routing | D09 | Pairing allowlist, replay, wrong-thread, and revocation tests |
| Bounded media/sharing | D10-D11 | Size, timeout, escape, and stop checks |
| Competition evidence | D02, D15-D16 | Real Kiro work, real demo, measured or explicitly unmeasured outcomes |

Do not substitute trivial markup snapshots for these properties. Exploratory code has not passed these gates merely by existing.
