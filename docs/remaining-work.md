# Five implementation follow-ups

The onboarding/recovery baseline is [PR #6](https://github.com/decionis/spindle/pull/6), now merged into `master`. The five follow-ups were submitted as a stack so each could be reviewed separately. PRs #7–#10 were merged into their parent feature branches; [PR #11](https://github.com/decionis/spindle/pull/11) targets `master` and carries the complete follow-up implementation into the main branch.

1. **[Authenticated protocols — PR #7](https://github.com/decionis/spindle/pull/7)** — IRC SASL, NNTP AUTHINFO, verified TLS/private CA configuration, independent Ergo and INN2 round trip.
2. **[Hosted sessions — PR #8](https://github.com/decionis/spindle/pull/8)** — explicit HTTPS deployment, owner login, expiring sessions, one-use scoped phone pairing, revocation and CSRF protection.
3. **[Telegram — PR #9](https://github.com/decionis/spindle/pull/9)** — opt-in account pairing, exact chat/user mapping, durable inbound updates and cursor, explicit thread delivery, reply routing and revocation. The real Telegram Desktop round trip passed; its handoff was revoked afterward.
4. **[Archive scale — PR #10](https://github.com/decionis/spindle/pull/10)** — bounded overview pagination, incremental synchronization, missing-reference placeholders and reconciliation. Verified with 1,026 articles and independent servers.
5. **[Recovery and client validation — PR #11](https://github.com/decionis/spindle/pull/11)** — durable chat receipts and source context beyond the live cache, original-hash legacy recovery, private terminal drafts across restart, and actual terminal/browser journeys checked against D07/D13/D14. See [client recovery](client-recovery.md) and [terminal verification](terminal-verification.md).

A physical-phone run remains separate from the observed Telegram Desktop test. A user study, assistive-technology assessment and competition publication require human evidence; automated checks do not stand in for those activities. The full retained archive cache and local source-history retention boundaries are documented with their implementations.
