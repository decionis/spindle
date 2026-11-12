# Feature design

Use brief.design.md D04-D09 and D14 as the source of truth, plus docs/starter/protocol-contracts.md. Do not duplicate and gradually diverge from that design here.

One personal gateway owns an IRC identity, NNTP access, SQLite cache/outbox, and paired phone mapping. Thin TUI/web clients render confirmed and pending states. A stable operation namespace links source messages to an NNTP article; References link replies. Provider receipts are mapped explicitly. Separate delivery records track NNTP posts, IRC announcements, and mobile sends.

The local fixture is for reproducibility. Acceptance also requires independently implemented protocol servers and an independent NNTP reader. Prepared assets and mockups do not satisfy that proof.

Correctness properties to exercise in a real Kiro session: stable effect under replay, payload conflicts, uncertain acknowledgement recovery, Unicode/MIME round trip, missing parents, and revoked mobile mappings. Record the actual session result in docs/implementation-status.md.
