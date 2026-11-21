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
- R10: When a transport rejects credentials or TLS verification, Spindle shall name the failing transport (IRC or NNTP), the cause, and the setting to check. It shall never include a credential in an error, log or API response.
- R11: When a hosted device session expires or its handoff is revoked, Spindle shall deny that device on its next request and shall keep the archive intact.
- R12: When the archive grows, startup time and memory shall be measured at stated sizes on a documented machine. Limits are set from the first measurement and are not assumed beforehand.
- R13: When an attachment is added, the NNTP article shall carry its content hash and alt text. The bytes shall stay outside NNTP.
- R14: When an image fetch or render is slow, fails or exceeds a limit, chat input and decision saving shall stay responsive, and the plain-text decision shall stay readable.
- R15: When a Telegram update repeats, comes from an unpaired chat, or names a thread that is not the paired one, Spindle shall create no article and no receipt.
- R16: When a first-time user installs on a clean machine, the time to a first saved decision shall be observed and recorded. A target is set only after the first observed run.
- R17: When the owner removes a decision from the workspace, Spindle shall ask first and say that the NNTP articles and any copies sent to a phone or Telegram chat remain. It shall then hide the decision and its replies from every view, search and export, delete its local attachment bytes, end its handoffs, and keep it hidden across restart and archive rescan. Restore shall bring back the text, not the deleted bytes.
- R18: The owner shall be able to set how long received chat messages are kept (forever by default). Spindle shall show how many it keeps, and shall never remove a message that a decision or an operation uses.

Traceability: R1-R4 → D05-D09; R5 → D06/D14; R6 → D09; R7 → D10-D11; R8 → D07-D09/D13; R9 → D06; R10 → D05/D14; R11 → D09; R12 → D04/D15; R13-R14 → D10; R15 → D09; R16 → D08A/D15; R17-R18 → D14.
Evidence for R9: `TestLostACKIsVerifiedAfterRestartWithoutReposting` and `TestConflictingArchiveContentIsNotAcknowledged` in `integration_tests/journey_test.go`. A Kiro CLI read-only review is recorded in `docs/evidence/kiro-run.md`.
