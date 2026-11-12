# Implementation review — 12 November 2026

Scope: D05–D09 and D13–D14; P2/P3 reliability and first-use experience, with the local P4 simulator. The work starts from merged `master` at `2402b46`. Existing design and protocol fixtures remain the baseline.

## Findings addressed

| Gap | Resulting behavior | Proof |
| --- | --- | --- |
| Outbox stored identity/hash but no recoverable article; no worker used it | Persist the complete immutable article and sources before sending; recover on startup and reconnect | Queued source eviction and live reconnect integration tests |
| A crash in `posting` was omitted from recovery; retry posted before verification | Include interrupted posts and query the exact Message-ID first; verify content before acknowledging it | Real NNTP proxy drops a successful receipt, then recovery issues no second POST |
| Successful announcements were never marked sent; completion and queueing were separate | Atomically complete the archive operation and queue one workspace-scoped delivery; retain and retry only pending receipts | Migration/transaction tests and announcement restart test |
| Valid opaque IRC IDs were rejected as invalid client request IDs | Preserve server ID case and punctuation, with separate header validation | Independent NNTP round trip with slash, plus, padding and mixed-case IDs |
| Browser decision drafts reset on reopening and reply drafts followed whichever thread was active | Keep tab-local drafts, original source selection and operation identity; separate reply drafts by thread | Reload, lost-response and navigation-during-send browser tests |
| TUI search changed the displayed thread without changing reply/handoff targets | Use one filtered collection and pin an in-progress reply to its selected root | Keyboard events followed by a real HTTP request |
| First launch had no guided path or source review | Provide a dismissible guide, source preview, human-authored draft, explicit simulator action and recovery feedback | Browser journey against a fresh gateway |
| Connection and saved states could be misleading after failure | Distinguish offline, queued, failed, confirmed and announcement-pending states; retain unconfirmed drafts | API and browser failure cases |
| Phone view downloaded the full workspace | Fetch only the ticket's selected thread; reject revoked/expired reads and writes | Scope, revocation and full journey integration tests |
| README/tooling overstated phase completion and the supported Go version | Correct installation requirements, document reproducible commands, and retain unresolved phase gates | See implementation status for checks actually run |

## Reviewable journey

Run `go build -o bin/spindle ./cmd/spindle`, then `./bin/spindle demo`. Open the printed workspace URL.

1. Use the first-use guide to choose sample messages, or select your own context.
2. Open Resurrect. Review the original messages and write a title and decision.
3. Close and reopen the draft, or reload the page; the draft stays in that tab.
4. Save. Only an NNTP confirmation or verified article is called saved. A durable unconfirmed submission is queued and can recover with the gateway.
5. Reply, search by reply text, change decisions and return to each separate reply draft.
6. Open the local phone simulator, reply to the selected thread, end the handoff and export Markdown.
7. Restart the gateway using the same data directory; confirmed articles, tickets and submitted operations retain their identity.

The browser's unsubmitted drafts live in session storage. The gateway's submitted operations live in the private SQLite outbox. The terminal now keeps unsubmitted drafts in a private file bound to the gateway and workspace, including both decision fields and selected source snapshots; see [client recovery](client-recovery.md). Those are separate lifetimes, and the interface/documentation identifies them.

## Verification commands

```sh
go test ./...
go test -race ./...
go test ./integration_tests -count=1
go vet ./...
npm ci
npx playwright install chromium
npm run test:browser
bash scripts/demo.sh --headless
```

Browser tests create isolated temporary gateway data and exercise the actual HTTP/IRC/NNTP path. Transport fault injection forwards NNTP traffic to the real fixture, dropping a receipt rather than fabricating a successful post. Loopback interoperability is not independent-server interoperability.

Actual results, environment limitations and outstanding production scope are recorded in [implementation status](implementation-status.md).

## Remaining gaps

- **Remote deployment:** IRC SASL, NNTP authentication, independent Ergo/INN2 compatibility and certificate tests need a separate verified integration. Hosted browser/phone access also needs authenticated sessions; the current server is restricted to loopback.
- **Real mobile delivery:** Telegram pairing, exact account mapping, provider receipt ingestion and real-device delivery remain unimplemented. The phone UI is a simulator.
- **Archive scale and references:** reads are capped at 512 articles; orphan References are not yet displayed as recoverable threads.
- **Delivery limits:** IRC has no transactional exactly-once guarantee. Cached receipts reduce duplicate announcements, but a lost receipt combined with cache loss can still repeat a delivery. The bounded chat cache is not a permanent request ledger.
- **Legacy drafts:** earlier outbox rows have no full payload; automatic recovery cannot reconstruct missing user text. They are retained for a manual retry instead of inventing a decision.
- **Validation beyond this review:** real user onboarding studies, screen-reader assessment, broader platform captures and competition publication remain open. The CI workflow is authored here; a hosted CI run is not implied by local results.
