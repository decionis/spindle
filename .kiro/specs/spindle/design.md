# Spindle design

Source of truth: `docs/briefs/brief.implement.md`. Design IDs refer to `docs/briefs/brief.design.md`. Requirement numbers refer to `requirements.md` in this folder. This document describes the system as built at v0.11.0 plus the parts still open; where code and this design differ, fix one of them in a task, do not leave both.

## 1. Overview

One gateway process joins one IRC room and one NNTP group, keeps a SQLite cache and outbox, and serves an HTTP API. Every client (TUI, browser, phone page, CLI) talks to the gateway over HTTP. The gateway is the only part that speaks IRC or NNTP.

```
 IRC server (Ergo)        NNTP server (INN2)        Telegram Bot API
        │ IRCv3/TLS              │ NNTP/TLS                 │ HTTPS (opt-in)
        ▼                        ▼                          ▼
 ┌───────────────────────────────────────────────────────────────────┐
 │ Gateway  (spindle serve | spindle demo)                           │
 │  wire.IRC   wire.NNTP   telegram   media   termshare/hub          │
 │                    workspace (state, outbox, handoffs)            │
 │                    store (SQLite: cache, outbox, mappings)        │
 │  web: HTTP API + SSE + embedded static     access: sessions/links │
 └───────────────────────────────────────────────────────────────────┘
        ▲ HTTP+SSE           ▲ HTTP                ▲ HTTP
   spindle tui          browser / phone page    spindle record|share|play
```

`spindle demo` starts the same gateway with loopback fixtures from `internal/lab` (IRC and NNTP) and labelled sample data. `spindle serve` connects to supplied servers. Hosted mode adds owner sign-in, TLS on the HTTP port and a public URL.

## 2. Components

| Package | Job | Key types and limits |
| --- | --- | --- |
| `cmd/spindle` | Commands: `demo`, `tui`, `serve`, `snapshot`, `export`, `recover`, `ascii`, `record`, `share`, `play`, `migrate`, `version`. Data-folder lock; first-run defaults | Default data folder in the user config dir |
| `internal/domain` | Message, Article, Thread, Decision, MediaRef, recording envelope; Message-ID rules; `Threads()` ordering (newest root first) | `MaxArticleBytes` 64 KiB, `MaxAttachments` 10 |
| `internal/wire` | IRC client (CAP, SASL, tags, backoff); NNTP client (AUTHINFO, POST, OVER, ARTICLE; ARTICLE by Message-ID for the uncertain-post lookup), MIME encode/decode, dot-stuffing | `ArchivePageSize` 64 |
| `internal/store` | SQLite (WAL, foreign keys, busy timeout), migrations on open, `SchemaCheck` | Only package with SQL |
| `internal/workspace` | Gateway core: snapshot, refresh loop, outbox, retries, uncertain-post check, announcements, handoffs, retention, removal | Refresh 3 s idle, 10 ms between pages while behind |
| `internal/access` | Owner session, device links, viewer links, rate limits and lockout | Links one-use, expiring |
| `internal/web` | HTTP routes, SSE (`/api/events`), share routes, static files | See §5 |
| `internal/client` | CLI/TUI client bound to a verified gateway origin | |
| `internal/tui` | Bubble Tea v2 model, views, editors, overlays, drafts file | 80×24 and 120×36 layouts |
| `internal/telegram` | Long polling (`getUpdates`), pairing, allowlist, update dedup, receipts | |
| `internal/media` | Image fetch, decode, preview (half-blocks, ASCII), store by hash | 10 MiB, 16 MP, 2 workers |
| `internal/termshare/cast` | asciicast v2 read/write with bounds; rejects input events | 5 min, 2 MiB |
| `internal/termshare/screen` | Isolated terminal emulator (`x/vt`) → frames with allowlisted attributes | 300×100 cells max |
| `internal/termshare/record` | PTY recorder (Unix), indicator, stop reasons | |
| `internal/termshare/scan` | Secret patterns; reports time and line only | |
| `internal/termshare/play` | Local and remote playback, seek, speed, text view | Frames every 250 ms |
| `internal/termshare/hub` | Live share fan-out, per-viewer bounded queue, skip-to-latest | 5 viewers, 5 min, 20 fps max |
| `internal/termshare/reason` | The one viewer text per stop reason | |
| `internal/lab` | Loopback IRC/NNTP fixtures, demo seed, study samples (`retry`, `cache`) | Never in hosted mode |
| `internal/measure` | Latency and archive-scale measurements | Enforces Req 20 budgets |

## 3. Data model

SQLite tables (names indicative; `internal/store` is authoritative):

| Data | Holds |
| --- | --- |
| messages | Network, server `msgid`, event ID, author, server time, text, retention flag |
| articles | Message-ID, number, subject, author, time, References, body, origin |
| archive cursor | Source server, last number, high mark |
| operations | Operation ID, kind (decision, reply), payload hash, payload, state, Message-ID, error, timestamps |
| sources | Decision Message-ID → source event IDs (immutable snapshot) |
| pending deliveries | IRC announcements and phone receipts still to send |
| handoffs and mappings | Handoff ID, thread, destination, state; Telegram chat ↔ thread; seen update IDs |
| hidden decisions | Removed decisions and their restore data (Req 17) |
| settings | Retention, workspace ID |

Files beside the database: media and recordings by content hash, recording scan results, `sample.json` for study folders, `shares.json` viewer ledger (token hashes only, 0600).

Identity rules:

- A live message is identified by `(network, msgid)`; the gateway also assigns a stable event ID used in sources.
- A decision's Message-ID is derived from its operation ID in the workspace's namespace; display text never enters it.
- A reply's `References` is its parent's `References` followed by the parent's Message-ID: root first, direct parent last. The parent is the root or any visible reply of the same thread; the first Message-ID always names the thread. Past 20 Message-IDs the root and the 19 most recent stay (RFC 5537 section 3.4.4).
- The operation hash covers the root, text and, for a reply to a reply, the parent, so one operation ID with another parent is a conflict. `POST /api/replies` takes an optional `parent` (default: the root); `GET /api/state` gives each reply a derived `parent` (an uncached parent shows as the root). Phone and Telegram replies answer the root.

## 4. Operation state machine (Req 6, 8)

```
draft ──save──▶ queued ──send──▶ posting ──240──▶ saved
                  ▲                 │
                  │        timeout / drop / restart
                  │                 ▼
                  │             uncertain ──ARTICLE found, same content──▶ saved
                  │                 │──ARTICLE found, different content──▶ failed (conflict)
                  └──lookup error───┤
                                    └──ARTICLE not found─▶ queued (repost once)
```

- The operation row (ID, hash, payload) is committed before `posting`.
- `failed` keeps the payload so the user can retry or recover it.
- The IRC announcement is a separate pending delivery. Its failure never changes `saved`.

## 5. HTTP API

| Group | Routes |
| --- | --- |
| State | `GET /api/state`, `GET /api/events` (SSE), `GET /api/health`, `POST /api/refresh` |
| Chat and decisions | `POST /api/messages`, `POST /api/resurrect`, `POST /api/replies`, `GET /api/article`, `GET /api/export`, `GET /api/archive`, `POST /api/archive/rescan` |
| Operations | `GET /api/operations/template`, `POST /api/operations/retry`, `POST /api/operations/recover` |
| Data control | `POST /api/decisions/forget`, `POST /api/decisions/restore`, `GET /api/decisions/hidden`, `GET`/`POST /api/settings/retention` |
| Media | `POST /api/media`, `GET /api/media/preview`, `GET /api/media/original` |
| Recordings | `POST /api/recordings`, `GET /api/recordings`, `GET /api/recordings/frames` |
| Handoff | `GET`/`POST /api/handoff`, `POST /api/handoff/reply`, `POST /api/handoff/revoke`, `GET /api/handoff/media/*` |
| Access | `POST /api/login`, `POST /api/logout`, `GET /api/session`, `POST /api/device-links`, `GET`/`POST /api/device-session` |
| Telegram | `GET /api/telegram/status`, `GET /api/telegram/preview`, `POST /api/telegram/{action}` |
| Shares | `POST /api/shares`, `GET /api/shares`, `GET /api/shares/{id}`, `POST /api/shares/{id}/{output,resize,links,stop}`, `POST /api/shares/{id}/viewers/{vid}/remove`, `GET /api/shares/{id}/watch` (SSE), `POST /api/share-session` |

Rules: every unsafe request needs the same-origin client header (and the CSRF value with a cookie); JSON bodies are size-bounded; errors are `{"error": text, "reason": code}` with no secret; viewer cookies are scoped to their own watch path.

## 6. Clients

**TUI** (Req 9, 11, 21): one Bubble Tea model with modes (navigate, chat editor, decision editor, reply editor, search, overlays). Layout picks three panes at 120×36 and one pane with Tab at narrower sizes. Drafts are stored in one file per gateway so `demo --tui` and `tui --url` share them. Colour comes from the brand tokens; `NO_COLOR` and `SPINDLE_ASCII` switch to ASCII. Every key is listed in the `?` guide from one table that also feeds the footer.

**Browser** (Req 10, 11, 21): `app.html` + `app.js` for the workspace, `phone.html` + `mobile.js` for a paired device, `watch.html` + `watch.js` for viewers, `login.html`. DOM is built with `createElement`/`textContent`. One polite live region per view. Dialogs use `<dialog>` with focus return. Drafts are kept in `sessionStorage`.

**CLI** (Req 15, 16, 21, 22): `record`, `share`, `play` use the same PTY code; `Ctrl+]` stops and is never passed to the command. Commands that need a terminal check for one first.

## 7. Mobile handoff (Req 12, 13)

- The owner picks one thread and a destination; the review screen shows both.
- Device links and Telegram pairing codes are one-use and expire.
- Telegram updates are deduplicated by update ID and accepted only from allowlisted chats for the mapped thread.
- A reply becomes one NNTP article; one receipt goes to the terminal.
- Revocation removes the mapping; later updates are dropped without an article or receipt.
- The local simulator is labelled "phone simulator" wherever it appears.

### Telegram transport when hosted (Req 12.3, task 4.5)

**Decision: keep long polling (`getUpdates`) on the hosted gateway. Do not build a webhook now.** Checked on 23 November 2026 against the code, `deploy/`, and the Bot API docs (`setWebhook`, `getUpdates`).

| Point | Long polling (built) | HTTPS webhook (not built) |
| --- | --- | --- |
| Inbound exposure | None. The gateway makes an outbound HTTPS call to `api.telegram.org` (`internal/telegram/api.go`, `getUpdates` with `timeout: 10`, `allowed_updates: ["message"]`). | A new public POST route on the gateway, reachable by anyone on the internet, parsing JSON before it is authenticated. |
| Authentication | The bot token is in the request URL path of an outbound call; only Telegram's real server answers it. Nothing inbound to forge. Replies are still accepted only from the paired user and chat (`Drain`). | `setWebhook` takes `secret_token`; Telegram then sends header `X-Telegram-Bot-Api-Secret-Token`. The route would need a constant-time compare, a body limit, and a 401 with no side effect on mismatch. All of this would be new code and tests. |
| Restart and duplicates | Covered. `Receive` writes cursor and full updates to the journal before the next `getUpdates(offset)`; `Open` reloads both; `update.ID < Cursor` is skipped; the reply key is `telegram_<bot>_<update_id>`. Telegram keeps unconfirmed updates until the offset moves past them. Tests: `TestTelegramPairDeliverRouteReplayRestartAndRevoke`, `TestTelegramFailedJournalDoesNotAcknowledgeUpdate`. | The same `Receive` and `Drain` would apply, so dedup is reused. But Telegram retries "a reasonable amount of attempts" after a non-2xx and then gives up, so the route must answer 200 only after `Receive` has saved. While the gateway restarts, updates queue only for Telegram's retry window. |
| Delay, phone reply to article | Up to one poll cycle. Telegram returns a long poll as soon as an update exists; the loop then waits 1 s (`Run`, `1<<failures` with failures 0). Typical delay is about 1 s plus NNTP post time. Not measured here. | Push, no loop wait; saves about 1 s. Not measured here. |
| Public URL or certificate change | No effect. Telegram never connects to the gateway. A certbot renewal restarts the gateway (`cloud-init.yaml` hook); polling resumes from the saved cursor. | A new hostname or an expired or invalid certificate stops delivery until `setWebhook` is called again. Telegram checks the certificate; `getWebhookInfo` would be needed to see `last_error_message`. |
| Hosted network | Needs nothing inbound. | Fits: Telegram supports 443, 80, 88 and 8443, and the NSG allows 443 and 80 (`deploy/azure/main.bicep`). The gateway is already on 443 with a public certificate. |
| Work and risk | None. Already built. | New route in `internal/web`, secret generation and storage in `deploy/judge/.env`, a `setWebhook`/`deleteWebhook` call at startup, a mode switch, and tests for forged, oversized, duplicate and restart cases. The main risk is a public pre-authentication endpoint on a gateway that otherwise has none for providers. Polling and webhook cannot run together ("You will not be able to receive updates using getUpdates for as long as an outgoing webhook is set up"). |

**Reasons.** The gateway has one bot, one paired chat and a human-paced reply flow, so a delay of about a second does not matter. Polling adds no public route and no new secret, and its restart and duplicate behaviour already has tests. The webhook's one real advantage is push delivery, which this product does not need. The hosted stack also does not enable Telegram today (`deploy/judge/README.md`: "Telegram is off"; `compose.yml` passes no token), so a webhook would be code for a path that is not deployed.

**Condition that would change this.** Move to a webhook if the hosted gateway must run where it cannot make long outbound requests, if one gateway must serve many bots or chats so that per-bot polling loops cost too much, or if a measured round trip shows the poll wait breaks a stated latency target. Then build it as a separate task: route `POST /telegram/webhook/<random path>`, `secret_token` from `deploy/judge/.env` compared in constant time, 64 KiB body limit, `Receive` before 200, and tests for a wrong secret, a duplicate, a restart between save and 200, and an oversized body.

**Not verified.** No real-phone round trip was run for this decision, and no delay was measured. The delay figures come from the loop code.

## 8. Media, recording and sharing (Req 14-16)

- Bytes live in the data folder by content hash; NNTP carries only the envelope.
- Rendering runs in a bounded worker pool with a timeout; chat and save requests never wait on it.
- Recording: PTY → `cast` writer with output and resize only → limits → private storage → scan → user confirms → envelope.
- Playback and sharing: bytes → `screen` emulator → frames (text plus allowlisted attributes) → TUI cells or DOM text. No captured byte reaches a terminal or HTML.
- Share hub: one publisher, ≤5 viewers, a bounded queue each; a full queue drops to the latest full frame and marks "skipped". Stop closes every stream within 1 s with the `reason` text.

## 9. Error handling (Req 3, 11)

| Situation | Shown to the user | Kept |
| --- | --- | --- |
| IRC down | "IRC offline", reconnecting with backoff | Drafts, cached room |
| NNTP down | "Archive offline", last confirmed copy | Drafts, queued operations |
| Uncertain post | "Checking whether the archive has it" | Operation, payload |
| Conflict | "Already saved with different content" | Both versions |
| Bad credentials / TLS | Transport, cause, setting | Configuration |
| Limit hit (media, recording) | Which limit, plain-text fallback | Decision text |
| No gateway (TUI) | No gateway at URL, run `spindle demo` | Drafts |

## 10. Testing strategy (Req 18)

| Property | Proof |
| --- | --- |
| Identity, retry, conflict, lost ACK, restart | `integration_tests/journey_test.go`, `recovery_test.go`, `internal/workspace` tests |
| MIME, dot-stuffing, References | `internal/wire` round-trip tests |
| Independent servers and reader | `scripts/test-interop.sh` (Ergo 2.19.1, INN2 2.7.1), `integration_tests/independent_test.go` |
| Phone routing | `integration_tests/telegram_test.go`, `internal/telegram` tests |
| Bounded media | `integration_tests/media_test.go`, `TestStalledImageUploadsDoNotBlockChatOrDecisions` |
| Safe terminal bytes | `internal/termshare/*` tests, `FuzzScreenWrite`, HTML-injection tests in `internal/web` |
| TUI at real sizes | `scripts/test-terminal.py` (PTY, 80×24 and 120×36, ASCII and colour) |
| Browser UX and access | `integration_tests/browser/*.spec.mjs` with axe, four widths, focus checks |
| Hosted stack | `deploy/judge/smoke.sh`, `smoke-share.sh` |
| Scale | `internal/measure` (`TestMeasure_ArchiveScale`) |

CI workflows: `test.yml` (`test`, `interoperability`), `secrets.yml` (`gitleaks`), `packaging.yml` (`snapshot`, `unix-install`, `windows-install`, `homebrew-cask`, `deb-install`, `rpm-install`, `judge-stack`), `release.yml` (`tag`, `goreleaser`), `deploy.yml` (`infra`, `build-image`, `run-migrations`, `deploy-cloud`).

## 11. Performance design (Req 20)

- Archive sync reads one 64-article page per refresh, releases the lock, and pauses 10 ms between pages while behind.
- Shared slices are copy-on-write; no handler copies the whole archive.
- Snapshots are built under a short lock; JSON encoding happens after the lock is released.
- Media and recording work runs in bounded pools with timeouts.
- The budgets in `.kiro/steering/performance.md` are enforced by `internal/measure` and named tests.

## 12. Validation design (Req 19)

- Study materials: `spindle demo --sample retry|cache`, `docs/study/*.txt`, `docs/study/answer-key.md`, plan in `docs/developer-study-plan.md`.
- Each person-run check is recorded in `docs/evidence/` with date, revision, device, method, results and limits.

## 13. Distribution and hosting design (Req 22, 23)

**Build:** GoReleaser, `CGO_ENABLED=0`, `-trimpath`, version via `-ldflags -X main.version`. Targets: darwin, linux, windows × amd64, arm64. Archives: tar.gz and zip. Packages: deb, rpm, apk. Homebrew cask and Scoop manifest pushed to `decionis/packages`. `checksums.txt` for every artifact.

**Release:** `release.yml` is dispatched on `master` with a version; the `tag` job refuses unless `Tests` passed on that commit; `goreleaser` publishes. After it, `release.yml` calls `winget.yml` (also `workflow_dispatch` with a `version` for an existing release; fails if the Windows zips or `checksums.txt` are missing), whose job (windows-latest) runs only for a published, non-`-rc` release and only when `WINGET_TOKEN` is set (otherwise a notice, not a failure). It checks `microsoft/winget-pkgs` for `Decionis.Spindle`: if present it runs `wingetcreate update`; if absent (first submission) it renders `packaging/winget/template` with `scripts/winget_manifest.py`. It uploads the manifests as an artifact, validates them (`winget validate` when the client exists, JSON schemas for rendered files), then `wingetcreate submit`. `wingetcreate.exe` is pinned by version and SHA-256, and the token is passed only as `WINGET_CREATE_GITHUB_TOKEN`. The `Packaging` check `winget-manifests` renders a fake version and validates it on pull requests.

**Hosting:**

| Part | Choice |
| --- | --- |
| Host | One Ubuntu 24.04 VM in `decionis-rg` (`deploy/azure/main.bicep`), size by parameter |
| Data | Separate managed disk at `/data`; SQLite on local disk (not an SMB share) |
| Network | Static IP; inbound 443 and 80 only; no SSH |
| Stack | `deploy/judge/compose.yml` + `deploy/azure/compose.azure.yml` (GHCR images by commit SHA) |
| TLS | Let's Encrypt via certbot; private CA for internal IRC and NNTP links |
| CI access | GitHub OIDC; `production` environment limited to `master` |
| Deploy | `infra` → `build-image` (waits for Tests) → `run-migrations` (backup, `spindle migrate`) → `deploy-cloud` (compose up, `smoke.sh` PASS) |

## 14. Open design items

| Item | Requirement | Note |
| --- | --- | --- |
| Recording and sharing on Windows | 15.10 | Needs ConPTY; today the commands say "not available" |
| Recording player on the phone page | 15, 12 | Phone page shows a card only; frames route refuses devices |
| Signed binaries | 22 | Needs paid certificates (owner) |
| winget | 22.2 | Pipeline written, never run. Needs the `WINGET_TOKEN` secret (owner) and a Microsoft reviewer for the first pull request |
| Telegram webhook when hosted | 12.3 | Decided (task 4.5): keep long polling when hosted. It needs no inbound route or new secret, and its restart and duplicate handling is tested. See §7 for the condition that would reopen it |
