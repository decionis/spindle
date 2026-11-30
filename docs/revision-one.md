# Revision 1 gap closure

Reviewed and implemented on 12 November 2026 from the supplied `brief.revision1.html`, against the current code and the [design brief](briefs/brief.design.md). The user's partial source-identity and NNTP attachment changes were retained and completed through storage, APIs, clients and tests.

Source file SHA-256: `c5529cbdc07247dddaecb4222af5cab260580d30c3eb3e85a057a826f817c441`.

## Requirement disposition

| Contract | Result | Implementation or evidence |
| --- | --- | --- |
| D01: decision worth keeping | Verified | 1–12 selected messages, preserved source snapshots, decision and threaded replies; integration and PTY journeys |
| D02: build evidence | Human evidence pending | The actual [2:27 screen recording](https://github.com/decionis/spindle/blob/e060fff80b6061945bc45b72c730e5fbd2f28e1c/assets/demo/README.md) already exists. YouTube publication, a physical-phone observation and the 3–5 developer study remain unrecorded |
| D03/D04: stack and gateway | Verified | Go/Bubble Tea, browser clients and one IRC/NNTP/SQLite gateway; gateway survives a TUI restart |
| D05: identity survives | Implemented | Stable network ID, opaque server ID, network-scoped event ID, negotiated authenticated account mapping, SQLite migration and portable NNTP provenance |
| D06: saved means saved | Verified with new metadata | Immutable operation payloads and hashes include attachments; retries preserve identity, and altered references conflict |
| D07: quiet terminal | Implemented | Per-item `[new]` and aggregate unread count, `[x]` selection and `[saved]` cues; NO_COLOR and actual 80×24/120×36 checks |
| D08: room with a memory | Implemented | Landing page uses actual captured terminal output. Mobile provides Live room, Decisions and a dedicated selected-thread view with back/history and retained reply drafts |
| D08A: first 30 seconds | Verified | Existing guide and working CTA preserved; keyboard and first-use journeys pass |
| D09: take only the thread | Implemented; physical-phone evidence pending | Waiting, confirmation and expired pairing states with server-derived countdown; scoped image access and revocation. Random one-use codes and server expiry checks already existed |
| D10: media/terminal | Implemented with safe fallback | Durable envelope, private asset storage, bounded HTTPS/image jobs, browser and terminal cards/previews, cancellation, downloads and export. Optional Chafa CLI path; native Kitty/Sixel output stays disabled without verified support |
| D11: terminal sharing | Cut in revision 1; built later | Cut here as the revision allowed. Built afterwards in terminal-sharing tasks T1-T16 (see `docs/history/specs/terminal-sharing/` and `docs/evidence/kiro-run.md`) |
| D12: brand | Preserved | Existing palette, terminal framing and shared browser tokens |
| D13: predictable controls | Verified and clarified | Reply search already existed in all three clients/APIs. Regression coverage exercises it; failed Telegram delivery now explicitly says “Delivery failed” |
| D14: failure states | Extended and verified | Invalid/unavailable media leaves text intact; upload and preview errors, timeout, cancel, reconnect, missing originals and revoked access stay explicit |
| D15: smallest proof | Software verified; study/publication pending | Real protocol, terminal and browser checks pass; no human outcome is inferred from automated checks |
| D16: Kiro evidence | Unrecorded | Existing first-person author report retained. No session/version or executed-hook results supplied; the prepared hook remains disabled |
| D17: package sources | Updated | README, media guide, terminal verification and evidence collection templates are organized and linked |

## Source identity and compatibility

`Message.ID` remains the server's original case-sensitive msgid. `EventID` hashes the stable network namespace and that ID. `ActorID` is populated only from a server account tag after `account-tag` was negotiated; a display nickname never becomes an authenticated account. `--irc-network team-irc` keeps the network identity stable when its endpoint changes. This structures receipts across network histories; it does not introduce simultaneous connections or multiple workspace owners.

New clients submit `source_event_ids`. The gateway resolves them only from that workspace's durable source journal. New NNTP articles retain both the legacy source ID list and folded `X-Spindle-Source-Event` snapshots. Existing SQLite sources are migrated in bounded batches. Legacy drafts, `message_ids` requests, articles and outbox operations remain readable and retain their retry identity. Older articles retain their saved-source markers where the raw ID maps to one visible event; ambiguous IDs from different networks are not marked as saved without structured provenance.

The [media guide](media.md) describes storage, access boundaries and format limits. Uploads use owner-only `POST /api/media`; save/reply requests accept uploaded `attachment_ids`, rather than client-provided URLs or claimed metadata. Phone reads require the exact authorized handoff and article, including on cached previews.

## Verification performed

| Check | Result |
| --- | --- |
| `go test -race -p 1 ./...` | Pass, including source migration, identity collisions, archive retries, image integrity, worker deadlines, destination policy and phone authorization |
| `go vet ./...` | Pass |
| Browser suite | 17 passing journeys, including axe, explicit preview/cancel/focus, original download, image replies, phone revocation, pairing expiry and 390 px selected-thread navigation |
| `scripts/test-terminal.py` | Pass in real PTYs at 80×24/120×36: three sources, one decision, two replies, image upload, preview, cancellation, private download, export and reconnect |
| `scripts/test-interop.sh` | Pass with Ergo v2.19.1 and INN2 2.7.1 over verified TLS. A separate reader verified folded Unicode source/attachment headers and authenticated actor identity |
| `scripts/demo.sh --headless` | Pass through save, reply, handoff, revocation and gateway restart using isolated fictional data |
| Screen recording | Existing 2:27 capture of the terminal workflow and written Kiro report; it predates these image controls |

Local diagnostic logs are under ignored `work/revision1/`; repeatable PTY captures are under `work/terminal-demo/`. Committed examples are linked from the [capture gallery](../assets/screenshots/README.md). The normal checks use fictional data and do not poll the real Telegram bot.

## Evidence still to collect

The user confirmed that no physical-phone, developer-study or Kiro execution results are recorded yet. [Collection templates](evidence/README.md) make those remaining observations reviewable without inventing results. The existing Telegram Desktop observation and first-person Kiro account remain separately attributed. Repository publication, a license, YouTube upload and entrant declarations remain tracked in [submission readiness](submission-readiness.md).
