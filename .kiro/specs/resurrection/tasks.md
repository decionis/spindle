# Tasks

Phase gates remain open unless all required evidence is demonstrated. The 12 November Codex review adds focused P2/P3 improvements; see docs/implementation-status.md.

- [ ] P0: Review the completed design package and record the implementation baseline.
- [ ] P1: Review scaffold; establish authenticated IRC/NNTP adapters and durable cache/outbox.
- [ ] P2: Implement resurrection, reply identity, retry recovery, and export.
- [ ] P3: Implement and verify TUI, browser, and phone UX against D07-D14.
- [ ] P4: Validate one real Telegram phone round trip and revocation.
- [ ] P5: Add bounded media / read-only sharing only if core is reliable.
- [ ] P6: Run independent interoperability, fresh-start demos, and user evaluation.
- [ ] P7: Prepare factual Kiro evidence and judge-ready materials.

Detailed exits and dependencies are in brief.implement.md. Check a task only after observed evidence satisfies its exit.

## Focused P2/P3 review acceptance

- [x] Verify immutable outbox payloads, interrupted/lost-ACK recovery, and independent announcement delivery.
- [x] Verify chat → decision → reply → scoped phone simulator → export → restart through HTTP and wire adapters.
- [x] Verify first-use guidance, source review, draft reload/retry, search targeting and keyboard focus in the browser.
- [x] Verify TUI filtered actions, cancelled draft retention, and supported viewport sizes.
- [x] Run the complete Go suite with race detection, browser journey suite, vet, and demo smoke checks.

These were the focused review checks. Subsequent follow-ups added independent-server interoperability and an observed Telegram Desktop round trip; physical-phone validation, a user study and publication readiness remain open. See docs/submission-readiness.md.

## Submission preparation

- [x] Refresh the README and Devpost story from demonstrated implementation behavior.
- [x] Add actual terminal captures and separate Kiro attribution, demo script and readiness guides.
- [x] Save and verify the revised Devpost project page and capture the actual terminal workflow as a captioned screen recording. The required YouTube upload remains open.
- [x] Save the first-person Kiro capabilities report, challenges and feedback on Devpost; verify the judge-facing Kiro answer and add the written report to the screen recording.
- [ ] Complete the license, public repository, YouTube upload, judge access and final Devpost fields.

P7 remains open until all required submission materials are ready.
