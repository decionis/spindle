# Remaining implementation work

The onboarding/recovery baseline is [PR #6](https://github.com/decionis/spindle/pull/6). Five follow-up PRs build on it in order, each targeting the previous branch so reviewers see only that changeset. Merge from the bottom of the stack and retarget the next PR to `master`.

1. **Authenticated protocols** — IRC SASL, NNTP AUTHINFO, verified TLS/private CA configuration, independent Ergo and INN2 round trip.
2. **Hosted sessions** — explicit HTTPS deployment, owner login, expiring sessions, one-use scoped phone pairing, revocation and CSRF protection.
3. **Telegram** — opt-in account pairing, exact chat/user mapping, durable inbound updates and cursor, explicit thread delivery, reply routing and revocation.
4. **Archive scale** — bounded overview pagination, incremental synchronization, missing-reference placeholders and reconciliation.
5. **Recovery and client validation** — durable chat receipts beyond the live cache, legacy-operation recovery, and actual terminal/browser journeys checked against D07/D13/D14.

Real provider credentials and a consenting device are necessary for an observed Telegram device round trip. A user study, assistive-technology assessment and competition publication require human evidence; automated checks do not stand in for those activities. Record actual verification with each PR.
