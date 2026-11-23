---
inclusion: always
---

# How Kiro works in this repository

## Every task

1. Read the task file, then `.kiro/specs/spindle/tasks.md` for the task ID, its requirement IDs and its proof.
2. Read the files the task names before you edit them.
3. **Test first.** Write the test, run it, and show the failing run. A build failure ("undefined") counts only when no behaviour test is possible yet; say so.
4. Write the smallest change that makes the test pass. No unrequested features or refactors.
5. Run the checks for the boundary you changed (see `testing.md`), then report.
6. Do not commit or push unless the task says so. The reviewer commits.

## Report

End with a short report:

- what changed, per part;
- the failing run before each part, quoted;
- each check and its result;
- anything not done, not run or only checked offline.

## Hard limits

- Never push to `master`. Branches are named `kiro/<task>`.
- Never run commands that create, change or delete cloud resources, packages, releases or repository settings unless the task says so.
- Never print or store a secret. Never read credential files.
- Never edit `docs/evidence/kiro-run.md`; the reviewer records each session there.
- Never mark a task `[x]` without the proof named in `tasks.md`.
- Never claim a result you did not observe in this session.

## Commit and record (for the reviewer)

- Commit message starts with `Kiro:` and names the task ID.
- Add one row per session to `docs/evidence/kiro-run.md`: session number, task, what Kiro found or did, the independent check, the commit.
- Tick the task in `tasks.md` and update `docs/implementation-status.md` when a phase exit changes.
