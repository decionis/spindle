---
inclusion: always
---

Target: Go gateway and Bubble Tea TUI, small semantic web UI, IRCv3, private NNTP, SQLite cache/outbox. The draft uses simpler storage and fixtures; review it against the design before reuse.

Protocol facts and contracts are in brief.design.md D04-D06 and docs/starter/protocol-contracts.md. Preserve server IDs and References. Persist idempotency keys and payload hashes. Verify uncertain posts. Separate archive success from announcement delivery. Use TLS, bounded inputs, and explicit identity mapping. Never expose unauthenticated fixtures or relay a private channel by default.

Run checks appropriate to the changed boundary. Prioritize retry/replay, MIME, restart, and independent-server interoperability over trivial snapshot tests. Never log credentials.
