# Evidence still to collect

The [Kiro session log](kiro-run.md) contains 53 numbered sessions. The physical-phone observation, developer study and manual screen-reader assessment are still open. Publish only consenting participants’ anonymized observations.

## Physical-phone Telegram round trip

Use the existing authorized test bot and a fictional decision. Only one gateway may poll that bot. Follow [Telegram setup](../telegram.md); do not copy the token into a report, command line, screenshot or repository.

1. Record the code revision, date, gateway mode, phone model/OS and Telegram app version.
2. Pair on the physical phone. Observe the waiting countdown, exact pending account/private-chat destination and owner confirmation before sharing.
3. Preview and send one named decision. Record its NNTP Message-ID and the sanitized provider receipt reference; verify that an unrelated thread is absent.
4. Reply to that exact bot message on the phone. Verify one NNTP reply referencing the original root and one attributed IRC announcement. Restart the gateway and verify that the reply remains singular.
5. Revoke the handoff. Verify that later replies/access are rejected while the archived decision stays readable. Note that copies already delivered to Telegram may remain there.
6. Record observed failures as failures, retain a private screen recording if consented, and add its redacted artifact reference. Telegram Desktop and the browser phone simulator do not qualify as a physical-phone observation.

Report fields: `date`, `revision`, `operator alias`, `device/OS/app`, `root Message-ID`, `reply Message-ID and References`, `sanitized receipt reference`, `unrelated-thread check`, `restart/replay check`, `revocation result`, `artifact reference`, `limitations`.

## Developer study

The full session plan, tasks and setup are in [Developer study plan](../developer-study-plan.md).

Recruit three to five consenting developers. Compare finding the rationale for a decision in a plain transcript and in Spindle using two comparable fictional discussions. Counterbalance order: alternate which condition participants see first, and use a different discussion in the second condition to reduce memorization. Use the same task wording and stop conditions. Do not treat the automated latency measurement as a usability study.

Ask each participant to find the decision, cite the messages explaining why, and add an edge-case reply to the correct thread. Record completion, elapsed time, hesitation, assistance, source confidence and willingness to use it again. Keep incomplete tasks in the report. Report individual observations and the small sample size; do not generalize a speedup from a handful of participants.

Copy this empty table into a private results file:

| Participant alias | Consented | Condition/order | Task completed | Seconds | Assistance/hesitation | Source confidence | Would reuse | Observation |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |

Record the revision, discussion fixtures, task wording, measurement method and limitations alongside the table. No participant observations are filled in yet.

## Kiro capability report

The [session log](kiro-run.md) records the CLI version, observed Stop hook and independently checked changes. The [first-person report](../kiro-development.md) describes the author's experience with Crew, specs, steering and review.

For a new session record the date, exact surface and version, task, named inputs, change accepted or rejected, independent check and commit. For a hook, distinguish a registered trigger from an observed invocation and captured output.
