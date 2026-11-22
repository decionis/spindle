# Developer study plan

Status on 22 November 2026: **planned, not run.** No participant has taken part yet. This plan builds on the template in [Evidence still to collect](evidence/README.md#developer-study), which stays the record format.

## What the study must answer

| Question | Requirement | Measure |
|---|---|---|
| Can a new person install Spindle and save a first decision? | R16, P6 | Minutes from the README to the first saved decision |
| Is the rationale for a decision easier to find in Spindle than in a plain transcript? | D01, D02 | Task completed, seconds, correct sources cited |
| Can the core flow be done with the keyboard only? | P3, P6 | Completed without the mouse: yes or no, and where it broke |
| Does a phone handoff work for a real person? | P4 | Optional task, which also counts as the physical-phone test |

The study does not show that Spindle is faster in general. With 3 to 5 people it can only show where people get stuck. Report each person on their own.

## People

- 3 to 5 developers who have used IRC, Slack or a similar chat. They have not seen Spindle before.
- Not the owner, and not someone who helped build it.
- Each person gives written consent before the session (form below). They can stop at any time.
- Each person gets an alias (P1 to P5). Names, emails and recordings stay in private storage, never in the repo.

## Setup

| Item | Who | State |
|---|---|---|
| Release under test: v0.10.1, or the latest release on the day | Owner | Ready |
| A clean machine or a new user account, with no Spindle data folder | Owner | Per session |
| **Two comparable discussions** of about 40 messages each, with a decision and its reasons buried among other talk. One reuses the deploy-retry topic; the other uses a new topic, for example cache expiry. Both must be fictional. | Agent or Kiro (code) | **Built.** Discussion A (`retry`) and B (`cache`), 66 messages each: 26 of history with 4 saved decisions, 40 of live chat. The plain demo still seeds only 5 messages. |
| A way to load each discussion into the demo, for example `spindle demo --sample retry` and `--sample cache` | Agent or Kiro (code) | **Built.** `spindle demo --sample retry\|cache`; see the commands below. |
| Each discussion as a plain transcript (`.txt`) for the transcript condition | Agent or Kiro | **To build** |
| A Telegram test account and a phone, for the optional task | Owner | Owner has Telegram Desktop; phone not yet used |
| A timer and this sheet, for the observer | Owner | Ready |
| Screen recording, only if the person agrees | Owner | Optional |

Do a dry run with one person who is not counted before the first real session.

### Study materials and commands

Both discussions are fictional and labeled as sample data in the product. Each has 5 speakers, 4 history decisions saved on earlier days (3 to 8 source messages each) and a live chat of 40 messages in which a new decision forms. The task 1 target is the third history decision in both. Decisions are saved at least one second apart so they list newest first in reverse saving order, which puts the target second in the list in both the TUI and the browser. The live decision is for tasks 2 and 3. It is not saved in advance.

| Discussion | Topic wording for task 1 | Task 1 target | Task 2 and 3 decision |
|---|---|---|---|
| A, `retry` | "retrying failed deploy jobs" | Why retries keep the original idempotency key and stop at three attempts | What to do when a retried job finds the deploy already done |
| B, `cache` | "how long prices stay in the cache" | Why the price cache expires after 5 minutes and is not invalidated on write | How to warm the cache after a deploy |

Commands for each condition. Use a clean data folder per person. Each sample has its own default folder (`demo-sample-retry`, `demo-sample-cache`), so it never touches a normal `spindle demo` folder.

| Condition | Command or file |
|---|---|
| Spindle with discussion A | `spindle demo --tui --sample retry` (browser: `spindle demo --open --sample retry`) |
| Spindle with discussion B | `spindle demo --tui --sample cache` |
| Transcript of A | Open `docs/study/retry.txt` in any text editor or pager (`less docs/study/retry.txt`) |
| Transcript of B | Open `docs/study/cache.txt` |
| Fresh folder for the next person | Add `--data <new empty folder>`, for example `spindle demo --tui --sample retry --data /tmp/p3-retry`. There is no reset option; starting again with the same folder reuses the saved sample and does not seed twice. |

Transcripts hold every message of the discussion, history and live chat, one line each as `[YYYY-MM-DD HH:MM] nick: text` (UTC), with no marking of decisions. They are generated from the same table as the seed (`internal/lab/sample_retry.go`, `sample_cache.go`), and a test fails if they differ. The observer key is `docs/study/answer-key.md`: the task 1 wording, the correct decision and reasons, and the live decision with its source messages. **Do not show the key to participants.** In Spindle the chat also shows a "you: Saved decision: ..." line after each history day, which the transcript does not have.

## Session (about 45 minutes)

The observer reads each task aloud in the same words, starts the timer when the person starts, and does not help unless asked. Any help counts as "assisted". A task stops at its time limit and is recorded as not completed.

| # | Task (read aloud) | Limit | Record |
|---|---|---|---|
| 0 | "Here is the Spindle README. Install it and start the demo in the terminal." | 10 min | Minutes, install method, every stop, the first command that failed |
| 1 | "Find what the team decided about [topic], and show me the messages that say why." Half the people do this in a plain transcript first and then in Spindle with the other discussion; the other half go in the reverse order. | 5 min each | Seconds, correct decision (yes/no), sources cited (correct out of total), confidence 1-5 |
| 2 | "In Spindle, turn the messages that explain the decision into a saved decision. Please use only the keyboard." | 8 min | Seconds, keyboard only (yes/no), where the person hesitated |
| 3 | "Add a reply to that decision about one edge case you can think of." | 4 min | Seconds, reply in the correct thread (yes/no) |
| 4 | Optional: "Hand this decision off to your phone and reply from there." | 8 min | Completed, the phone and app, reply seen back in Spindle (yes/no) |
| 5 | Short interview: "What was confusing? Would you use this again, and for what?" | 5 min | Notes in the person's own words |

Order for task 1:

| Alias | First | Second |
|---|---|---|
| P1, P3, P5 | Transcript, discussion A | Spindle, discussion B |
| P2, P4 | Spindle, discussion A | Transcript, discussion B |

R16's time to a first saved decision is task 0 plus task 2.

## Results

Copy the table from [Evidence still to collect](evidence/README.md#developer-study) into a private file, and add the columns `install minutes`, `keyboard only` and `phone`. The public report in `docs/evidence/` holds only aliases and observations the person agreed to share. It must state:

- the revision tested, the machine type, and the install method;
- the task wording above, and any change to it;
- every incomplete or assisted task;
- the sample size, and that no general speedup is claimed.

Then update `docs/implementation-status.md` (P6) and `.kiro/specs/resurrection/tasks.md` (the R16 evidence line). File each problem found as an issue, with the alias and task number.

## Consent text

> I agree to try Spindle for about 45 minutes while an observer takes notes. I can skip any task or stop at any time. My name will not be published; I will be called by an alias. Notes may be published only as short, anonymous observations. Screen recording happens only if I tick here: [ ]. Signed, date.

## Order of work

1. Build the two discussions, the transcripts and the sample flag. This is code, and it can go to Kiro.
2. Do a dry run with one person who is not counted, and fix the wording.
3. Run 3 to 5 sessions. This needs a person in the room and is an owner step.
4. Write the report and update the status docs.
