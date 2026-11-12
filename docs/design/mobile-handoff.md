# Mobile handoff and bridge setup

Supports D09 and P4. No provider resources have been created by this documentation package.

## Initial experience

The developer opens a saved decision and chooses Continue on phone. The interface names the destination and shows exactly which thread will be shared. Only after that explicit action does the gateway enqueue a delivery. Idle detection can suggest handoff, but never authorizes it.

The phone view shows the decision, its author, and subsequent replies. Original selected context is available on demand. A reply preserves the root Message-ID. The terminal shows a clearly attributed bridge message; it does not impersonate a separate IRC user.

A local simulator exercises this mapping without external delivery. Its UI and any demonstration must say “Phone simulator.” A simulator proves the mapping, not mobile provider integration.

## First real provider: Telegram Bot API

1. **Provision deliberately.** The project owner creates a bot using the official Telegram flow and chooses a personal test account or consenting participant. Store its token in a secret store or local environment excluded from Git. Do not paste it into logs, source, screenshots, or a public URL.
2. **Run a gateway.** Use a private local process for long polling, or an HTTPS endpoint with normal TLS verification for webhooks. Pair this transport with the same persistent operation store used by NNTP. Do not expose the unauthenticated local fixture.
3. **Pair identities.** Generate a single-use pairing code in the authenticated Spindle session. Show its short expiry (proposed 10 minutes). The user starts the bot and supplies the code. Bind the exact provider account/chat ID to the authenticated Spindle account; do not match names. Require confirmation of the named destination before the first thread is shared.
4. **Choose receive mode.** For local development use getUpdates with a persisted cursor. Acknowledge only after the update is durably recorded. For hosted mode configure setWebhook with secret_token and check X-Telegram-Bot-Api-Secret-Token. Choose one receive mode; do not assume polling and webhooks operate simultaneously.
5. **Store the mapping.** On sendMessage success, persist the provider's message ID with chat/account scope and the NNTP root ID. Telegram reply_to_message identifiers route the response back to the chosen root. Preserve update_id for replay protection. Do not infer the target from the latest active thread.
6. **Return the reply.** Validate the allowlist and live pairing, durably record the incoming update, reserve an operation, post an NNTP reply with References, then enqueue one IRC announcement. A failed announcement must not erase the successful article.
7. **End or revoke.** Revoking a pairing or thread handoff prevents new deliveries through it. Show that existing copies already delivered to a provider may remain there. Ended handoffs leave the local archive intact.

Private bot chats are the simplest test environment. In groups, bot permissions and privacy mode affect which messages it receives; prove the exact configured reply behavior. A bot can only participate where it has the required access. Treat provider availability, rate limits, and retries as ordinary failure states.

## Phone browser view

Use a short-lived, single-use pairing link to establish an authenticated device session, then remove the credential from the address bar. Bind the session to the allowed account and thread scope. Use secure, HttpOnly cookies for a hosted web session, CSRF protection for writes, and explicit logout/revocation. A raw thread ID is not an authorization token.

For the local simulator, remain on loopback and state that it is not reachable by a separate physical phone. A hosted real-phone view requires the authenticated HTTPS deployment milestone.

## Privacy and reliability choices

No full-channel mirroring by default. Show the destination, selected sources, and any attached content before sharing. Mark which transport a reply came through. Keep personal identifiers out of public traces. Store credentials separately from thread content.

Do not claim that a bot/bridge path preserves end-to-end encryption. The gateway and provider may process message content. The useful promise is explicit scope and portable context, not a new encryption property.

Proposed retry policy: bounded exponential backoff with jitter; distinguish retryable transport/rate errors from permanent authorization or revoked-target errors. Persist the next attempt time. Show pending/failed state and an explicit retry action. Store provider receipt IDs so uncertain sends can be investigated instead of silently multiplied.

## Later providers

| Provider | Feasible direction | Why later |
| --- | --- | --- |
| Matrix | Authenticated bot or supported bridge, documented room/account mapping | Another identity and encryption boundary to operate |
| WhatsApp | Official Business Platform where its account model and rules fit | Not a general official API for mirroring personal consumer conversations |
| SMS | Selected provider with explicit consent and destination validation | Delivery costs, weak context, no comparable E2E claim |
| iMessage | User-owned Mac relay after separate evaluation | Host dependency, operational fragility, and limited official integration surface |

These are architectural possibilities, not integrations included in the current package. Do not add their logos to a working-feature list.

## Acceptance checks

Verify successful private-chat pairing, expired/reused pairing code, unrelated chat rejection, correct reply target when multiple threads exist, repeated update_id, crash before acknowledgement, provider timeout after a send, revoked mapping, and a phone reply visible exactly once in the NNTP thread. Record a real-device round trip before claiming it in the competition video.

References: [Telegram Bot API](https://core.telegram.org/bots/api), [Bots FAQ](https://core.telegram.org/bots/faq), [webhooks](https://core.telegram.org/bots/webhooks). Integration design checked 12 November 2026; verify the current account and API requirements during P4.
