# Observer answer key (study sample data)

**Observer only. Do not show this file to participants, and do not leave it open on a shared screen.** It names the decisions and the messages that explain them.

All names, teams and events in both discussions are invented. Times in the transcripts are UTC. The browser and the terminal UI may show them in local time, and the day boundaries can shift by the offset.

Both samples have the same shape: 4 saved history decisions, 66 messages in total (26 history and 40 live), 5 speakers. The target decision is the third history decision in both. Decisions are listed newest first, in reverse table order, so it is the second decision shown in the TUI and in the browser (never first or last), and its reasons sit in lines 13 to 19 of 66. The transcript files are `docs/study/retry.txt` and `docs/study/cache.txt`. This key quotes lines from them, and a test checks that every quoted line exists.

How to read the key:

- **Task 1** asks the question below, word for word, after the topic is filled in. The correct decision is in the second bullet. A cited message counts as a correct source if it is one of the listed lines. Score "correct sources out of cited", and note which listed lines were missed. There are no other correct lines. A person who cites the decision title or summary instead of messages has not cited sources.
- **Task 2** is saved in the Spindle condition only. The listed live lines are the messages that carry the decision and its reasons. Accept a saved decision as correct when it includes the line that states the decision (the "So:" line) and at least two of the other listed lines. Extra chat lines are a precision note, not a failure. Up to 12 messages can be selected.
- **Task 3** is an edge case on the saved live decision. Any reply counts if it is in the thread of the decision the person saved. Examples are listed per sample to help with judging, not as required answers.
- In Spindle the chat also shows one "you: Saved decision: ..." line after each history day. These are the real room announcements of the seeded saves, and the plain transcript does not contain them.
- The archive articles of the history decisions are dated on the day the sample was first started. Their source messages carry the dates in the transcript.

## Sample A: `retry`

**Start:** `spindle demo --tui --sample retry` (Spindle condition) or open `docs/study/retry.txt` (transcript condition). Each sample uses its own data folder, `demo-sample-retry`.

### Task 1

Question, read aloud:

> "Find what the team decided about retrying failed deploy jobs, and show me the messages that say why."

Correct decision: **Retries keep the original idempotency key and stop at three attempts.** The key stays the same so the runner can see that the first deploy already went out. Attempts stop at three, with exponential backoff, because more attempts only hide a real outage behind quiet re-deploys.

Messages that count as the reasons (6):

- `[2026-11-18 10:20] orrin: Last night's deploy to the billing worker went out twice. The ack timed out and the job retried.`
- `[2026-11-18 10:22] brindle: That was my retry. It minted a new job key, so the runner treated the second run as a new deploy.`
- `[2026-11-18 10:24] quill: Then the key is the problem. If every retry reuses the original idempotency key, the runner can see the first deploy went out and skip it.`
- `[2026-11-18 10:27] tamsin: Yes to the same key. And how many retries? Unlimited retries would hide a real outage behind quiet re-deploys.`
- `[2026-11-18 10:29] quill: Three attempts in total, with exponential backoff, then fail and page. After three, a person should look, not another loop.`
- `[2026-11-18 10:30] orrin: Agreed: original key on every retry, stop at three attempts. A fourth try has never fixed anything we have seen.`

The other three history decisions are distractors on nearby topics. A person who names one of them has the wrong decision.

### Task 2

Decision to save: **A retry that finds the deploy already done reports success.** When a retried job finds its key already completed, it does not deploy again. It reports success marked "already applied" and logs the original key and the time of the first deploy.

Source messages (8):

- `[2026-11-20 10:10] orrin: Except one case. The first attempt did finish, the ack got lost, and the retry found the release already in place.`
- `[2026-11-20 10:12] orrin: It said conflict and failed. So the job showed red even though the deploy was fine.`
- `[2026-11-20 10:15] brindle: Agree. When the key matches a completed release, the retry should report success and not run again.`
- `[2026-11-20 10:16] haze: Success with a label though. Something like already applied, so nobody thinks the retry did the work.`
- `[2026-11-20 10:18] quill: Because skipping steps is still touching production. A second run can restart a service for no reason, and we have seen it do that.`
- `[2026-11-20 10:20] orrin: And a red job pages someone for a deploy that is healthy. That is the bigger cost.`
- `[2026-11-20 10:23] brindle: Yes, a line in the job log with the original key and the time of the first deploy.`
- `[2026-11-20 10:24] orrin: So: the retry finds its key already done, does not deploy, reports success marked already applied, and logs the original key and time. Anyone object?`

### Task 3

Edge cases a person may raise: the first deploy was only half done when its acknowledgement was lost; another deploy changed the release between the attempts; the log line is missing or the original key was not kept. Judge only that the reply is in the thread of the saved decision.

## Sample B: `cache`

**Start:** `spindle demo --tui --sample cache` (Spindle condition) or open `docs/study/cache.txt` (transcript condition). Each sample uses its own data folder, `demo-sample-cache`.

### Task 1

Question, read aloud:

> "Find what the team decided about how long prices stay in the cache, and show me the messages that say why."

Correct decision: **Price cache entries expire after 5 minutes and are not invalidated on write.** Cached prices expire after 5 minutes and a price write does not invalidate the cached entry. Five minutes lets a change show up before support hears about it while still sparing the database. Invalidating on write would flush the cache during the nightly bulk import and needs every writer to know about the cache.

Messages that count as the reasons (6):

- `[2026-11-18 10:20] rook: Support got a ticket: after a price change the storefront still showed the old price for a few minutes. Is the cache broken?`
- `[2026-11-18 10:22] topaz: It works as designed, but nobody wrote the design down. Entries expire after one hour, which is why the old price lingered.`
- `[2026-11-18 10:24] sable: One hour is too long. Five minutes is short enough that a change shows up before support hears about it, and long enough to spare the database.`
- `[2026-11-18 10:27] fennel: Should a price write also delete the cached entry? Then we would not need to wait at all.`
- `[2026-11-18 10:29] sable: I would not. Writes arrive in bulk during the nightly import, and invalidating each one flushes the cache just as morning traffic starts.`
- `[2026-11-18 10:30] rook: And invalidation needs every writer to know about the cache. Someone will forget. Agreed: five minutes, no invalidation on write.`

The other three history decisions are distractors on nearby topics. A person who names one of them has the wrong decision.

### Task 2

Decision to save: **Warm the price cache before an instance takes traffic.** Before taking traffic, each instance loads the 500 most requested SKUs and waits at most 60 seconds, then reports ready, logging a cold start if it timed out.

Source messages (8):

- `[2026-11-20 10:10] rook: Every instance starts with an empty cache, so each request went to the price database until the entries filled up.`
- `[2026-11-20 10:12] rook: The database ran at four times its normal load for about six minutes. Nothing failed, but it came close to the limit.`
- `[2026-11-20 10:13] sable: Then we should warm the cache before an instance takes traffic. The hot products are known from the request logs.`
- `[2026-11-20 10:15] topaz: Agree. Load the 500 most requested SKUs from the last hour, then let the instance report ready.`
- `[2026-11-20 10:18] sable: Because that is 60k lookups against the database at once, the very spike we want to avoid. The top 500 cover most requests.`
- `[2026-11-20 10:20] rook: And the five-minute expiry means the rest refills gradually anyway.`
- `[2026-11-20 10:23] topaz: Sixty seconds. If warm-up is not done by then, the instance goes ready anyway and logs that it started cold.`
- `[2026-11-20 10:24] rook: So: before taking traffic each instance loads the 500 most requested SKUs, waits at most 60 seconds, then reports ready. Anyone object?`

### Task 3

Edge cases a person may raise: warm-up data is itself stale; the request logs are empty on a new service; all instances warm at once and hit the database together; the 60 second limit is too short or too long. Judge only that the reply is in the thread of the saved decision.
