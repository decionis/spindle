# Decision resurrection requirements

Prepared from the design baseline; no Kiro session is claimed.

- R1: When a user selects 1-12 live messages, Spindle shall preserve their server identities, attribution, time, and source text in a decision draft.
- R2: When the user saves, Spindle shall persist an operation ID and payload hash before posting an actual NNTP article.
- R3: When the same operation is retried, Spindle shall return or verify the existing logical result; conflicting content under the same key shall fail visibly.
- R4: When a reply arrives through an authorized paired account, Spindle shall retain its root thread via NNTP References and deduplicate provider updates.
- R5: When a transport is unavailable, Spindle shall show its specific status, retain unsent drafts, and distinguish cached data from confirmed writes.
- R6: When handoff is requested, Spindle shall show the selected thread and destination; idle presence alone shall not authorize forwarding.
- R7: When media or sharing is unavailable, the plain-text decision shall remain readable and portable.
- R8: The core task shall be usable by keyboard and on phone-sized screens without color-only status cues.
- R9: When an NNTP POST ends without a confirmed 240 reply (timeout, dropped connection, rejection or restart in the posting state), Spindle shall keep the operation in an uncertain state and look up the intended Message-ID on the server before any repost. It shall repost only when that lookup returns "not found". A lookup that fails for any other reason shall leave the operation queued and shall not post. A stored article with different content shall fail visibly and shall not be acknowledged.

Traceability: R1-R4 → D05-D09; R5 → D06/D14; R6 → D09; R7 → D10-D11; R8 → D07-D09/D13; R9 → D06.
Evidence for R9: `TestLostACKIsVerifiedAfterRestartWithoutReposting` and `TestConflictingArchiveContentIsNotAcknowledged` in `integration_tests/journey_test.go`. A Kiro CLI read-only review is recorded in `docs/evidence/kiro-run.md`.
