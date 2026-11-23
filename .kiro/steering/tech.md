---
inclusion: always
---

# Tech

## Stack

| Part | Choice |
| --- | --- |
| Language | Go (version in `go.mod`), one static binary, `CGO_ENABLED=0` |
| Terminal UI | Bubble Tea v2 and Lip Gloss v2 (`charm.land/*`), `charmbracelet/x/vt` for the terminal emulator |
| Storage | SQLite through `modernc.org/sqlite` (pure Go); WAL; migrations run on open |
| Live chat | IRCv3 over TLS: CAP negotiation, SASL PLAIN, `server-time`, `message-tags`, `msgid` |
| Archive | NNTP over TLS: AUTHINFO, POST, OVER, ARTICLE; UTF-8 MIME with dot-stuffing |
| Browser | Plain HTML, CSS and JavaScript served from `internal/web/static` (embedded). No framework, no build step |
| Phone | Official Telegram Bot API, opt-in pairing; a labelled local phone simulator |
| Packaging | GoReleaser, Homebrew cask, Scoop, deb, rpm, apk, install scripts |
| Hosting | One Azure VM running `deploy/judge` (gateway, Ergo, INN2) behind HTTPS |

Add a dependency only when the standard library cannot do the job well. Run `go mod tidy -diff` after any change to `go.mod`.

## Protocol contracts

Details are in `brief.design.md` D04-D06 and `docs/starter/protocol-contracts.md`.

- Keep IRC server message IDs and NNTP Message-IDs exactly as received. Never key identity on display text or nicknames.
- Derive a decision's Message-ID from its operation ID. Keep `References` on every reply.
- Persist the operation ID and payload hash **before** posting. The same ID with a different payload is a visible conflict.
- After an uncertain POST (timeout, drop, restart while posting), look up the intended Message-ID before any repost. Repost only on "not found".
- The NNTP server is authoritative for posted articles. SQLite is a cache and an outbox.
- Attachment and recording bytes never go into NNTP. The article carries a hash, size and alt text or caption.

## Security rules

- TLS with verification for every non-loopback IRC and NNTP connection. Plaintext is allowed only to loopback fixtures.
- Hosted mode requires owner sign-in. Fixtures are never exposed unauthenticated.
- Never log, print or return a credential, token or cookie value. Error text names the transport, the cause and the setting to check.
- Bound every input: bytes, pixels, rows, columns, durations, queue lengths, request rates.
- Never write captured terminal bytes to a terminal or into HTML. Render through the emulator and an attribute allowlist.
- New browser code builds DOM with `textContent` and `createElement`. No new `innerHTML`, `insertAdjacentHTML`, `eval` or `new Function`. Older templated `innerHTML` remains in `app.js`, `media.js` and `telegram.js`, with every value passed through `esc()`; task 3.10 tracks replacing it. Do not add to it.
- Secrets live in environment variables or `deploy/judge/.env` (mode 600) on the host, never in the repository. `gitleaks` runs in CI.
