# Five implementation follow-ups

The onboarding/recovery baseline is [PR #6](https://github.com/decionis/spindle/pull/6). The five follow-up PRs below were reviewed as a stack and are now integrated into `master`. The separate terminal design alignment continues D07/D12/D13/D14; its behavior and repeatable checks are in [terminal verification](terminal-verification.md).

1. **[Authenticated protocols — PR #7](https://github.com/decionis/spindle/pull/7)** — IRC SASL, NNTP AUTHINFO, verified TLS/private CA configuration, independent Ergo and INN2 round trip.
2. **[Hosted sessions — PR #8](https://github.com/decionis/spindle/pull/8)** — explicit HTTPS deployment, owner login, expiring sessions, one-use scoped phone pairing, revocation and CSRF protection.
3. **[Telegram — PR #9](https://github.com/decionis/spindle/pull/9)** — opt-in account pairing, exact chat/user mapping, durable inbound updates and cursor, explicit thread delivery, reply routing and revocation. The real Telegram Desktop round trip passed; its handoff was revoked afterward.
4. **[Archive scale — PR #10](https://github.com/decionis/spindle/pull/10)** — bounded overview pagination, incremental synchronization, missing-reference placeholders and reconciliation. Verified with 1,026 articles and independent servers.
5. **[Recovery and client validation — PR #11](https://github.com/decionis/spindle/pull/11)** — durable chat receipts and source context beyond the live cache, original-hash legacy recovery, private terminal drafts across restart, and actual terminal/browser journeys checked against D07/D13/D14. See [client recovery](client-recovery.md) and [terminal verification](terminal-verification.md).

A physical-phone run remains separate from the observed Telegram Desktop test. A user study, assistive-technology assessment and competition publication require human evidence; automated checks do not stand in for those activities. The full retained archive cache and local source-history retention boundaries are documented with their implementations.

## Revision 1

The subsequent [revision gap closure](revision-one.md) completes structured source identities, durable image attachments/previews, mobile selected-thread navigation and pairing feedback. [Evidence templates](evidence/README.md) cover the unrecorded physical-phone, developer study and Kiro execution observations. The earlier five-PR split above remains integrated.
