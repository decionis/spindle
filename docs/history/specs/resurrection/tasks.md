# Tasks

Phase gates close only when both the code exit and the required evidence are observed. Each phase below is split in two. The 21 November 2026 review ([P0-P7 review](../../../../docs/p0-p7-review.md)) set the boxes from the evidence on hand. Kiro evidence is limited to what `docs/evidence/kiro-run.md` records.

- [x] P0: Review the completed design package and record the implementation baseline.
- P1: Authenticated IRC/NNTP adapters and durable cache/outbox.
  - [x] Code exit: SASL, AUTHINFO, verified TLS, SQLite, reconnect backoff, Ergo and INN2 round trip.
  - [x] Evidence: a Kiro session on a protocol boundary. Kiro CLI found and fixed the R10 transport-error gap, with tests that fail first (`ba69a96`).
- P2: Resurrection, reply identity, retry recovery and export.
  - [x] Code exit: five retries give one article, conflicts fail, lost ACK is verified, restart recovers.
  - [ ] Evidence: a Kiro correctness session with a concrete finding and fix *in resurrection code*. Not met. Kiro's P2 review of the lost-acknowledgement path found no defect. Kiro's real findings and fixes are elsewhere: transport errors (R10, P1) and four defects in terminal sharing (see docs/evidence/kiro-run.md). Do not count those toward this line.
- P3: TUI, browser and phone UX against D07-D14.
  - [x] Code exit: 80x24 and 120x36 PTY, browser journeys at four widths, 44 px targets, status beyond color.
  - [ ] Evidence: a walkthrough by another person and a manual screen-reader review.
- P4: One real Telegram phone round trip and revocation.
  - [x] Code exit: pairing, dedup, wrong-thread and revocation handling, observed on Telegram Desktop.
  - [ ] Evidence: a physical-phone round trip and sanitized provider receipts.
- P5: Bounded media; read-only sharing only if the core is reliable.
  - [x] Code exit for media: bounded fetch and render, two workers, NO_COLOR. Sharing (D11) is cut on purpose.
  - [x] Evidence: `TestStalledImageUploadsDoNotBlockChatOrDecisions` (R14). It found and fixed a stalled upload that never ended.
- P6: Independent interoperability, fresh-start demos and user evaluation.
  - [x] Code exit: independent NNTP reader and loopback latency measured.
  - [x] Archive-scale and heap measurement recorded (R12), see `docs/implementation-status.md`.
  - [x] R12 limits enforced and background catch-up fixed; R16 machine install time measured (`scripts/measure-install.sh`).
  - [ ] Evidence: a 3 to 5 developer study, including the observed install time for a person (R16).
- P7: Factual Kiro evidence and judge-ready materials.
  - [ ] Public repository, license on `master`, YouTube upload, judge access, entrant declarations, first-person Kiro record.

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
