---
inclusion: always
---

# Pull request monitoring

Every Kiro task ends in its own pull request from a `kiro/<task>` branch to `master`. Several can be open at once; the next task does not wait for the last merge. Each open Kiro pull request is checked until it is merged or closed.

## Who does what

| Role | Job |
| --- | --- |
| Opener | The agent that pushed the branch and opened the PR. It checks the PR, applies fixes, and records sessions |
| Kiro | Writes the fix when the opener sends a repair task. Never pushes, merges or closes |
| Owner | Merges. Decides anything listed under "Escalate" |

## Keep PRs apart

- Before starting any new task, sync `master` first: `git fetch origin` and `git -C <main checkout> pull --ff-only origin master`. Then branch the task from that fresh `origin/master`, never from another open task branch or a stale fetch.
- A task PR changes only the files its task names. It does **not** edit `.kiro/specs/spindle/tasks.md`, `docs/evidence/kiro-run.md` or `docs/implementation-status.md`.
- Ticks, session records and status entries go into one bookkeeping PR, `kiro/bookkeeping`, which the opener keeps up to date. This keeps task PRs from conflicting with each other.

## Check each open PR

Read live state; never report from memory:

```sh
gh pr list --state open --search "head:kiro/" --json number,headRefName
gh pr view N --json state,mergeable,mergeStateStatus,statusCheckRollup,headRefOid
gh pr checks N
```

| State | Meaning | Action |
| --- | --- | --- |
| `MERGED` or `CLOSED` | Done | Stop checking it. Remove its worktree. Rebase `kiro/bookkeeping` if needed |
| `mergeable: UNKNOWN` | GitHub is still computing | Check again later. Never treat as clean |
| `mergeable: CONFLICTING` | Merge failure | See "Merge conflict" |
| Any check `FAILURE`, `CANCELLED` (newest run) or `TIMED_OUT` | CI failure | See "CI failure" |
| Checks `PENDING` or `IN_PROGRESS` | Running | Check again later |
| `CLEAN`, all checks pass or skip | Ready | Tell the owner it is ready. Do not merge |

The three deploy jobs (`build-image`, `run-migrations`, `deploy-cloud`) skip on every pull request. Skipped is not a failure.

## Merge conflict

1. In the task's worktree: `git fetch origin && git rebase origin/master`.
2. If every conflict is in a file the task owns and the right result is clear, resolve it, run the task's boundary checks (`testing.md`), and push the branch with `git push --force-with-lease origin kiro/<task>`. This is the only force push allowed, and only to that `kiro/` branch.
3. If a conflict is in a file another open PR owns, or the right result is not clear, do not guess. Escalate.

## CI failure

1. Read the failing job's log: `gh run view RUN --log-failed`. Find the first real error.
2. Reproduce it locally with the same command.
3. Decide:

| Cause | Action |
| --- | --- |
| The task's own change, and the fix stays inside the task's files | Auto-fix: send Kiro a repair task (the failing log, the command, the files), review its diff, re-run the check, commit `Kiro: <task> fix CI (<job>)`, push |
| A flaky test (passes on re-run, fails by timing) | Fix the test's wait (deadline, not sleep) as above. Re-running CI alone is not a fix |
| `master` is already red on the same job | Do not patch the task PR. Escalate: master needs its own fix |
| Infrastructure (runner, network, registry, Azure) | Re-run once with `gh run rerun RUN --failed`. If it fails again, escalate |
| A security or secret-scan finding | Never auto-fix by silencing. Escalate |

Stop auto-fixing after two repair attempts on the same failure. Escalate instead.

## Escalate (notify the opener)

When a PR cannot be fixed inside the rules above, post one comment on the PR and stop changing it:

```sh
gh pr comment N --body "Kiro monitor: <merge conflict | CI failure> on <job or file>.
Cause: <one line>.
Tried: <what was attempted, or nothing>.
Needs: <the decision or fix needed, and who>.
Log: <run URL>"
```

The opener reads every comment that starts with `Kiro monitor:` and either fixes the PR or asks the owner. Never post the same escalation twice for the same head commit.

## Never

- Merge, close, or approve a PR.
- Push to `master`, or force-push any branch other than the task's own `kiro/` branch.
- Disable, skip or delete a test or check to make CI green.
- Raise a performance limit to make a test pass.
- Print a secret from a log into a comment.
