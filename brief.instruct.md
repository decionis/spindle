# Spindle execution instructions

Design baseline v1.0 · 12 November 2026 · for Kiro, Codex, and Claude

## Current assignment and reading order

Application implementation and review are active. The current focus is the P2/P3 chat-to-decision journey, onboarding, recovery, and meaningful unit/integration tests. Follow the design contracts and the current implementation status; code existence alone is not evidence that an entire phase is complete.

Read only the context needed for the assigned phase, in this order:

1. brief.concept.md — audience, category, scope, and language decision.
2. brief.design.md — the source for D01-D17; use brief.design.pdf for visual intent.
3. brief.implement.md — the assigned phase, its dependencies, and exit criteria.
4. The relevant supporting document in docs/design/ or docs/starter/.
5. docs/implementation-status.md and the actual current files/diffs.

The user's current directions override this package. Resolve routine implementation choices within the assigned scope. Ask about a consequential missing preference or destructive/external action only when the session does not already authorize it.

## Shared engineering contract

- Keep protocol, domain, persistence, and UI responsibilities separate. UI components never fabricate protocol acknowledgements.
- Preserve original server IDs and timestamps. Local IDs are namespaced; NNTP Message-ID and References retain identity across surfaces.
- Persist an operation ID and canonical payload hash before network side effects. Retry the same operation with the same ID; reject a conflicting payload. Do not promise transport-level exactly-once delivery.
- Mark an article saved only after NNTP confirmation or successful verification of the intended Message-ID. An IRC announcement is a separate delivery with its own pending/failed state.
- Never rely on user-controlled display names for authentication. Keep personal gateway identity, server account, paired mobile account, and provider receipt mappings explicit.
- Preserve drafts while offline. Clearly distinguish cached data, pending writes, confirmed articles, and failed announcements.
- Use real protocol adapters for the judged workflow. Label local fixtures, sample conversations, mockups, and simulated phone paths.
- Keep terminal input safe and HTTP output escaped. Decode media under explicit bounds. Never execute an attachment, terminal recording, or network message as code.
- Keep tokens, runtime databases, chat identifiers, and personal transcripts out of public artifacts. Do not send messages to other people, create provider resources, publish, or submit to Devpost unless the user authorizes that action.
- Do not invent Kiro use, user feedback, benchmark results, availability checks, or test outcomes. Record unknowns as unknowns.

## Efficient phase execution

Work on one bounded phase or acceptance problem at a time. Before editing, identify the observable result and the smallest meaningful check. Use targeted file searches, batch independent reads, and avoid loading every library or all documentation into context.

After editing, run the checks relevant to the change. Use protocol round trips, replay/retry tests, and restart tests for the risky boundaries; use visual and interaction checks for UI. Do not generate tests that merely repeat markup or mirror a function's implementation. Broaden the test run when a change crosses a boundary, a failure appears, or a phase reaches its exit gate.

Keep one editing owner per area. If switching between Kiro, Codex, and Claude, finish with a concise handoff: phase/design IDs, files changed, commands actually run, observed outcomes, remaining defects, and the next concrete step. Do not have multiple tools independently rewrite the same files.

After a scope change, update the concept/design/plan before continuing the affected implementation. Track the actual status in docs/implementation-status.md and .kiro/specs/resurrection/tasks.md. Check a task only when its exit condition is demonstrated.

## Kiro — implementation and genuine evidence

Use Kiro for substantive development work, not just to open a repository after it is finished. The prepared .kiro/ files are inputs. They are not proof of Kiro-generated work.

Suggested first implementation prompt, after the documentation phase:

> Read brief.concept.md, brief.design.md sections D04-D06 and D14, brief.implement.md phase P1, docs/starter/protocol-contracts.md, and docs/implementation-status.md. Review the existing scaffold against those contracts. Identify the smallest protocol boundary to implement or correct, update the feature spec as needed, and complete that bounded work with a real round-trip check. Preserve unrelated edits. Report the actual result, remaining gaps, and which Kiro capabilities you used. Do not claim a phase or capability was validated without evidence.

Use specs for requirements/design/tasks; steering for persistent scope and engineering constraints; a hook for a repeatable check that saves real work. The prepared hook follows the current Kiro IDE 1.x / CLI V3 JSON format and is disabled during the documentation phase. Enable it deliberately when code work resumes, verify it in the installed Kiro version, and record one real invocation. Older Kiro versions use different hook formats.

Useful correctness topics for an actual Kiro session: duplicate posts after a lost acknowledgement, case-sensitive opaque message IDs, out-of-order References, Unicode/MIME round trips, and replayed Telegram updates. Record a failing example and the verified fix when one is found. Use MCP or another capability only if it solves a real development need; feature count alone is not meaningful tool use.

Create an evidence entry only after a real session. Record: date, Kiro version/surface, task, relevant spec/hook/steering file, accepted code change, validation, and one observed lesson. Attach a sanitized screenshot or transcript excerpt if useful. Label contributions from other tools accurately.

## Codex — implementation, verification, and packaging

Suggested prompt when assigning a phase:

> Continue Spindle phase [P#] from brief.implement.md. Read the linked design sections and current implementation status first. The existing scaffold is unreviewed. Implement only the assigned behavior, preserve other work, and run the meaningful acceptance checks for it. Use the canonical brand assets and tokens. Update status with observed results and unresolved issues; leave external publishing and messaging to an explicitly authorized step.

Use Codex for repository review, bounded fixes, reproducible builds, visual verification, and packaging. During the current review, implement and verify the authorized application changes and record remaining acceptance gaps. When assembling a PDF, render and inspect the final pages; extracting text alone is insufficient to verify layout.

## Claude — architecture review or a bounded implementation task

Suggested review prompt:

> Review Spindle design sections [D##] and phase [P#] against the current files. Focus on a small number of concrete failures in identity, acknowledgement, privacy scope, interoperability, or keyboard usability. Distinguish a design requirement from an assumption and an observed implementation defect. Cite the relevant file and acceptance condition. Do not rewrite the project or mark untested claims as facts.

If assigned implementation instead, use the same phase contract and validation rules as Kiro/Codex. Ask for one explicit ownership boundary rather than duplicating another tool's ongoing changes. A review should lead with actionable defects, not stylistic preferences or speculative feature growth.

## Completion and handoff record

For each phase, record a short factual entry:

| Field | Required content |
| --- | --- |
| Scope | Phase and design IDs, concrete behavior |
| Changes | Files and rationale, including any design deviation |
| Verification | Commands/checks actually performed and their result |
| Evidence | Relevant screenshots, receipts, or session material |
| Remaining | Defects, untested platforms, and exact next step |

Do not mark “complete” because time ran out or files were created. A partial feature is partial. A simulator is a simulator. Documentation readiness, build success, integration success, and submission readiness are different states.

## Source documentation

Kiro configuration was checked against [specs](https://kiro.dev/docs/specs/), [steering](https://kiro.dev/docs/steering/), and [hooks](https://kiro.dev/docs/hooks/) on 12 November 2026. Recheck the installed version before enabling the prepared hook. Submission obligations are defined by the [Kiroween rules](https://kiroween.devpost.com/rules), not by this instruction file.
