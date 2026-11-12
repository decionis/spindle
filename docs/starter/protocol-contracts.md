# Starter architecture and implementation contracts

Supports brief.design.md D04-D06. The interfaces below are reference design material. The current [revision record](../revision-one.md#source-identity-and-compatibility) documents implemented network/event/account identities, source migration and portable provenance.

## Deployment boundary

The first build has one personal gateway identity. It owns the authenticated IRC connection, NNTP reader/poster, local cache/outbox, and one paired phone account. The TUI is a client of that gateway. Closing the TUI must not imply that a separately running gateway stops.

For local development, bind fixtures and HTTP to loopback. For phone/provider access, host the gateway behind HTTPS and authenticated device sessions. Never expose the unauthenticated local fixture as a public demo. Team accounts require isolated sessions and authorization; they are not assumed to exist in the first single-owner build.

Suggested modules: domain/ for identity and operation state; adapters/irc and adapters/nntp for wire handling; store/ for SQLite and migrations; bridge/ for pairing and provider receipt mapping; app/ for commands; tui/ and web/ for views. A separate lab/ package owns fixtures and synthetic data.

## Minimal Go contracts

The following is starter code to adapt in P1. Keep connection configuration and authentication outside the domain model.

```go
type SourceRef struct {
    NetworkID  string // configured server/network identity, not a display name
    ServerID   string // original opaque, case-sensitive IRC msgid
    EventID    string // locally namespaced identifier
    ActorID    string // authenticated mapping when available
    Display    string // attribution only
    SentAt     time.Time
    Text       string
}

type Article struct {
    MessageID  string
    References []string // oldest root through immediate parent
    Group      string
    Subject    string
    Body       string
    Sources    []SourceRef
}

type LivePort interface {
    Events(context.Context) (<-chan SourceRef, <-chan error)
    Send(context.Context, OutgoingMessage) (LiveReceipt, error)
}

type ArchivePort interface {
    Lookup(context.Context, string) (Article, bool, error)
    Post(context.Context, Article) (ArchiveReceipt, error)
    Overview(context.Context, GroupCursor) (ArticlePage, error)
}

type Outbox interface {
    Reserve(context.Context, Operation) (Reservation, error)
    Pending(context.Context, int) ([]Operation, error)
    Confirm(context.Context, string, ArchiveReceipt) error
    Fail(context.Context, string, RetryState) error
}
```

OutgoingMessage, receipts, cursors, Operation and retry types must be defined with explicit fields during P1. These interfaces describe the seam; they are not a complete compilable package.

## Stable operation implementation

1. The client generates an operation ID when a decision draft is created. It retains the ID after timeout/reconnect.
2. The gateway canonicalizes the selected source snapshot and edited decision, then computes a payload hash.
3. In one SQLite transaction, reserve (workspace ID, operation ID) with a unique index, hash, intended Message-ID, source snapshot, and state=queued. If the key exists, return its result or pending status. Reject the same key with a different payload.
4. A worker looks up the intended Message-ID before retrying an uncertain post. An existing article must match the expected operation and content; an unrelated collision is an error.
5. Post over NNTP if needed. Persist the receipt and saved state. Enqueue the IRC announcement as a separate delivery.
6. On restart, resume queued/uncertain operations from the database. Never regenerate their IDs.

One implementation for the intended Message-ID is `<hex(sha256(workspaceID + NUL + operationID))@configured-owned-domain>`. Use an explicit development domain in local fixtures and an owned or configured namespace when hosted. Do not use the title or just the selected source IDs as an idempotency key: an intentional second decision can cite the same conversation.

This gives idempotent application effects under retries. It does not make every transport exactly once or atomically commit NNTP, IRC, and Telegram together.

## IRC adapter

Negotiate CAP before assuming features. Require message-tags and echo-message for the first interoperable path; request server-time when available. Preserve the server's msgid; if a server cannot supply one, either support an explicitly labeled best-effort mode or reject the unsupported configuration. Do not silently pretend a locally invented receipt came from the server.

Implement PING/PONG, registration errors, SASL where configured, reconnect/backoff, and cancellation. Only use history replay after negotiating the server's advertised history capability. Bouncers can provide history; Spindle's value is selective durable decisions.

Use the registered `+reply` client tag when supported, rather than assuming the old `+draft/reply` name. Vendor-specific metadata uses a vendor prefix. Client tags can be lost or stripped; correlate server echoes carefully and never treat a tag as proof of user authorization.

Enforce the negotiated protocol's byte limits, including tags and command framing. Split only at UTF-8 boundaries. Do not use rune count as a byte budget. Sanitize control sequences for display without changing the original archived source silently; retain raw metadata only in a safe representation.

## NNTP adapter

Use an independent NNTP server as the final interoperability target. Implement connection greeting, CAPABILITIES, authentication/TLS as configured, GROUP, overview pagination, ARTICLE retrieval, and POST. Honor server responses instead of inventing successful posts.

Store human text as MIME. Encode non-ASCII headers correctly, preserve text/plain code blocks, and use a supported transfer encoding. Let a mail/MIME library serialize headers; reject CR/LF injection in user metadata. Apply dot-stuffing and dot-termination through a tested protocol writer. Do not make unsupported claims of complete RFC conformance.

For a reply, append the immediate parent's Message-ID to its inherited References chain. Build the tree from identities, not subject text. Display an explicit missing-parent placeholder when an article arrives out of order, and attach it when the parent becomes available.

Illustrative wire exchange (identifiers and conversation are synthetic):

```text
C: POST
S: 340 Send article
C: From: Developer <dev@example.invalid>
C: Newsgroups: spindle.decisions
C: Subject: Keep deploy retries idempotent
C: Date: Thu, 12 Nov 2026 12:00:00 +0000
C: Message-ID: <operation-7@example.invalid>
C: MIME-Version: 1.0
C: Content-Type: text/plain; charset=utf-8
C:
C: Reuse the original key on every retry.
C: .
S: 240 Article received

Reply header:
References: <operation-7@example.invalid>
```

The production serializer adds all headers required by the chosen posting server and news format. The abbreviated example is not a universal accepted server transcript.

## Local schema outline

Tables: accounts, source_events, articles, article_sources, operations, deliveries, bridge_pairs, provider_receipts, inbound_updates, and cache_cursors. Unique constraints cover (network, server_msgid), (workspace, operation_id), message_id, (provider, account, update_id), and provider receipt identifiers within their chat/account scope.

The source-event cache is bounded and configurable. Once selected, its immutable snapshot survives as article provenance. Article content remains readable independently over NNTP. SQLite stores local delivery state and cached views; a corrupt or unavailable NNTP server must not be hidden by a successful cache write.

## Essential failure cases

Test before/after every network acknowledgement; uncertain post after restart; changed payload with reused operation ID; duplicate provider update; stripped client tag; orphan reference; CR/LF header injection; multibyte text near line limits; protocol disconnect during posting; and local write failure after server acceptance.

Primary references: [IRCv3 tags](https://ircv3.net/specs/extensions/message-tags.html), [message IDs](https://ircv3.net/specs/extensions/message-ids.html), [reply tag](https://ircv3.net/specs/client-tags/reply.html), [NNTP](https://www.rfc-editor.org/rfc/rfc3977.html), and [Netnews article format](https://www.rfc-editor.org/rfc/rfc5536.html).
