# P0-P7 review against brief.design.md

Reviewed 21 November 2026 on branch `codex/apache-license-kiro-evidence`. No code was changed. This report proposes work and waits for approval.

**How this was checked.** I read `brief.implement.md` (exit and evidence lines for each phase), `docs/implementation-status.md`, `docs/remaining-work.md`, `docs/history/specs/resurrection/`, `internal/measure/measure.go`, `internal/media/`, and the CI workflow. I did not rerun the full test suite for this report. Earlier in this session I ran the two lost-acknowledgement tests, and PR 18's CI passed (Go race, vet, 17 browser journeys, PTY, Ergo/INN2). The repository has 126 Go test functions.

## 1. Verdict per phase

"Code" means the exit line is met by working code and tests. "Evidence" means the extra proof the brief asks for (human study, real device, Kiro session).

| Phase | Code exit | Evidence still missing |
|---|---|---|
| P0 Design baseline | Met | None for code. `tasks.md` still shows it unchecked. |
| P1 Protocol foundation | Met. Ergo v2.19.1 and INN2 2.7.1 round trip passes in CI. Backoff merged in PR 18. | An actual Kiro session on a protocol boundary: one read-only review today, with no change and no test run by Kiro. |
| P2 Resurrection and replies | Met. Five retries give one article, conflict gives 409, lost ACK is verified after restart. | "A Kiro spec/correctness session with a concrete finding and fix." Today's review found no defect, so this is not met. |
| P3 Terminal and browser | Met. 17 browser journeys, PTY at 80x24 and 120x36, axe audits, 44 px targets. | "A walkthrough by another person." Manual screen-reader review. |
| P4 Mobile handoff | Met on Telegram Desktop with pairing, dedup, revoke. | A physical phone. Sanitized provider receipts are not in the repo. |
| P5 Media and sharing | Media met: bounded fetch and render, 2 workers, 1 s budget, NO_COLOR. Sharing (D11) cut on purpose. | None required. The cut is allowed. |
| P6 Validation | Interop and independent reader met. Latency measured (cold start 26 ms, send 10 ms, resurrect 29 ms, loopback). | 3 to 5 developer study. Memory, install time and keyboard completion are explicitly unmeasured. |
| P7 Judge-ready | README, demo script, 2:27 recording, Devpost entry exist. | Public repo, license merged (PR 19), YouTube upload, judge access, final declarations, real Kiro contribution. |

## 2. Gaps

Ranked by risk to the submission. Items marked **You** need a human.

| # | Gap | Phase | Design | Who |
|---|---|---|---|---|
| G1 | Kiro evidence is thin. One read-only review and one hook run exist. No Kiro-made change with a test. The earlier "built in Kiro" claim in PR #5 is false. | P1, P2, P7 | D16 | Plan below |
| G2 | PR 19 is not merged, so the license is absent from `master`. (PR 18 was already merged; this review first said otherwise.) | P1, P7 | D02, D17 | You (merge) |
| G3 | Repo is private. No judge-accessible app route. YouTube upload missing. | P7 | D02 | You |
| G4 | No developer study. | P6 | D02, D15 | You |
| G5 | No physical-phone run. No sanitized provider receipts. | P4 | D09 | You |
| G6 | No manual screen-reader review. | P3 | D14 | You |
| G7 | `docs/implementation-status.md` contradicts itself. Its P1 to P7 sections, written earlier in this project, say storage is JSON, SASL is missing and P3 gaps are open. Newer sections say the opposite. A judge reading top to bottom sees both. | All | D17 | Doc fix |
| G8 | `docs/history/specs/resurrection/tasks.md` has every phase unchecked, and its header says "no Kiro session is claimed". It does not match the evidence now on hand. | All | D16 | Doc fix |
| G9 | The spec is thin. `requirements.md` has R1 to R9. It has nothing on auth, hosted sessions, archive scale, Telegram pairing, attachments or performance. `design.md` is 9 lines. | All | D04-D10 | Spec work |
| G10 | Three open limits are documented but not bounded: source journal and images have no retention control, and the offline cache keeps the whole archive. | P2, P5 | D06, D10 | Code, optional |

## 3. Performance

What is measured: cold start, send, resurrect, reconnect state. All on loopback, on one Apple machine, with a small dataset. The harness says plainly that install time and keyboard completion are not measured.

| Question | State | Risk |
|---|---|---|
| Memory at idle and under load | Not measured. | The P6 exit asks for it. |
| Archive scale | Correctness proven with 1,026 articles. Timing is not recorded. The cache keeps the full archive, so memory and start time grow with the group. | Medium. Unknown slope. |
| Live window | 200 messages. Older source context is stored in SQLite. | Low. |
| Polling | The archive refresh ticks every 3 s. The browser gets SSE. | Low at one user. Wasted wakeups when idle. |
| Media | 2 workers, 1 s budget, 10 MiB and 16 MP caps. Tests prove the caps. No test that chat stays responsive during a slow render, which P5 requires. | Low to medium. |
| Race and restart | `go test -race` passes. | Low. |

## 4. Ease of use

Evidence I have: 80x24 and 120x36 PTY captures, `NO_COLOR` text markers, first-use guide, retained drafts, one pane on narrow screens, 44 px targets, axe audits.

What I could not confirm without a person:

- Time from `git clone` to a first saved decision on a clean machine.
- Whether a new user finds `/` search, source selection and handoff without the README.
- Whether the error text for a missing capability, bad TLS or bad credentials tells the user what to fix.

These need an observer. They are the same sessions as the developer study (G4), so one protocol can serve both.

## 5. Proposed spec enhancements

Text below is a proposal for `docs/history/specs/resurrection/requirements.md`. Numbering continues after R9. Each line is testable.

| ID | Proposed requirement | Proof |
|---|---|---|
| R10 | When credentials or TLS fail, Spindle shall name the failing transport and the fix. It shall never log a credential. | Test the error text. Scan logs in the interop run. |
| R11 | When a hosted device session ends or a handoff is revoked, Spindle shall deny that device on its next request. | Existing hosted session tests. Trace them to R11. |
| R12 | When the archive holds more than N articles, start time and memory shall stay within stated limits. | New benchmark. N and limits are set from a first measurement, not guessed. |
| R13 | When an attachment is added, the article shall carry its hash and alt text. Bytes shall stay outside NNTP. | Existing media tests. Trace them. |
| R14 | When a render is slow or fails, chat input shall stay responsive and the text decision shall stay readable. | New test with a stalled fetch. |
| R15 | When a Telegram update repeats, comes from an unpaired chat or names a wrong thread, Spindle shall produce no article. | Existing Telegram tests. Trace them. |
| R16 | A first-time user shall save one decision from a clean install within a stated time. | The observed sessions in section 7. The target is set after the first run. |

`design.md` should list each correctness property with the test that proves it. Today it only names them.

Also: tick `tasks.md` only where the exit is met. By section 1, that is P0, P1, P2 and P3 for code. The Kiro-evidence lines stay open and the file should say so.

## 6. Implementation plan

Approval is needed before any step marked **Code**. Doc steps change only Markdown.

| Step | Work | Type | Size | Closes |
|---|---|---|---|---|
| 1 | Merge PR 19 (PR 18 is already merged). | You | minutes | G2 |
| 2 | Mark the old P1 to P7 sections in `implementation-status.md` as "historical, superseded" and put a current summary table at the top. | Doc | small | G7 |
| 3 | Rewrite `tasks.md` header and tick phases by the table in section 1. Keep Kiro and human lines open. | Doc | small | G8 |
| 4 | Add R10 to R16 and the property-to-test table to the spec. | Doc | small | G9 |
| 5 | Add a memory and archive-scale benchmark to `internal/measure`. Record numbers with machine, dataset and Go version. Claim no target before the first run. | Code | medium | G9, R12 |
| 6 | Add the stalled-render test for R14. Fix only if it fails. | Code | small | P5 exit |
| 7 | Run one real Kiro task that can produce a change. Best candidate: R10, since error text is easy to check. Kiro writes the failing test first, then the fix. Accept or reject each change in the record. I need write tools enabled for Kiro in that run. | Kiro | medium | G1, P2 evidence |
| 8 | Write the first-person Kiro record in `docs/evidence/kiro-run.md` from steps 7 and the earlier runs. State the surface as Kiro CLI 3.5.0 and Kiro Crew 0.12.2. | Doc | small | G1 |
| 9 | Run the observed sessions: 3 to 5 developers, counterbalanced, timing the clean install and the decision task. Include a physical phone and, if you can, a screen-reader pass. | You | 1 to 2 days | G4, G5, G6, R16 |
| 10 | Make the repo public, upload the video, add the judge route, then re-check every link. | You | small | G3 |
| 11 | Optional: retention controls for the journal, images and cache. Skip unless step 5 shows a real problem. | Code | medium | G10 |

Suggested order: 1, 2, 3, 4 first, since they cost little and remove contradictions. Then 5, 6, 7, 8. Steps 9 and 10 run in parallel with those. The brief's buffer is 3 to 4 December, so step 9 should start by 25 November.

## 7. Risks

- Step 7 can produce no defect. Then the P2 Kiro line stays unmet, and the record must say so. Do not invent a finding.
- A developer study with 3 to 5 people proves little. Report it as small, as the brief says.
- A speed number from one machine and loopback says nothing about a real network. Label it that way.
- Telegram Desktop is not a phone. Keep the label until step 9 runs.

## 8. Decisions needed from you

1. Approve doc steps 2 to 4.
2. Approve code steps 5 and 6.
3. Approve step 7, with Kiro allowed to edit files in a branch.
4. Say whether step 11 is in scope.
