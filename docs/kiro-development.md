# How I used Kiro

I used Kiro as a development collaborator, with KiroCrew, agents and project context helping me turn the brief into focused tasks that I could review and refine.

## KiroCrew and agents

I used KiroCrew to split work across sub-agents. This helped me move quickly through the work while giving each agent a specific task. I reviewed the results against the outcome I had asked for and used follow-up instructions to close gaps.

## Context and task guidance

I supplied the product brief, terminal design requirements and the user journey I wanted to support. I used that context to explain the purpose of a task, its constraints and how it fitted into the wider project. When an important detail was missed, I restated it rather than assuming the agent had retained it.

I used written requirements, the task plan and steering notes to make the expected behavior and scope explicit. I kept the project material in `.kiro/` and used focused prompts to direct implementation, review, tests and integration checks.

## Review and iteration

I stayed involved in checking the output. I compared the results with my instructions and the intended user experience, then asked for corrections where the execution was incomplete or had moved away from the task.

## My feedback

I found Kiro extremely fast, especially when it split work into sub-agents. That speed helped me cover a broad set of tasks and iterate quickly.

The improvement I would most value is more careful capture of the details in my context, followed by execution that stays closely aligned with the tasks I assign. I want Kiro to preserve the intent, constraints and priorities I have already given it, so I spend less time repeating context or redirecting the work.

## Project material I used

I kept my requirements and guidance in the tracked [.kiro/](../.kiro/) directory. I used the [requirements](history/specs/resurrection/requirements.md), [design](history/specs/resurrection/design.md) and [task plan](history/specs/resurrection/tasks.md) to make the expected behavior and acceptance checks explicit. I used the [product](../.kiro/steering/product.md), [technology](../.kiro/steering/tech.md) and [structure](../.kiro/steering/structure.md) steering notes to provide persistent project guidance.

I keep the implementation history in the [development notes](implementation-status.md) and the [earlier README](https://github.com/decionis/spindle/blob/6672251/README.md). My report here describes how I used Kiro and what I would like it to improve. The [submission readiness record](submission-readiness.md#kiro-evidence-and-attribution) tracks the available supporting evidence.

## Recorded Kiro sessions, 21-22 November 2026

This section is a dated record, separate from the account above. Every line comes from `docs/evidence/kiro-run.md`, which lists each session, what was checked independently and the commit.

On 21 and 22 November I ran Kiro CLI 3.5.0 (v3 engine, non-interactive) for 23 sessions in Spindle. Kiro Crew 0.12.2 drove the work around it. Each session got one task from `docs/history/specs/terminal-sharing/tasks.md` or the resurrection spec, in its own git worktree. Kiro wrote failing tests first and did not commit. I reviewed every diff, re-ran the checks and committed it, naming Kiro in the commit message.

- **What Kiro built:** the whole terminal-sharing feature. That covers the screen isolation boundary, the recording format, the recorder, the secret scan, storage on decisions, upload and playback routes, `spindle record` and `spindle play`, attaching in the terminal and the browser, the live share hub, viewer links, `spindle share`, the `/watch` page and a smoke test in the deployed stack. Before that, it fixed TLS and authentication error messages (requirement R10) and added the repository's secret scan.
- **Real defects Kiro found:**
  - Combining accents were lost when their bytes arrived in separate writes (found by its fuzz test).
  - An escape sequence took about 7 s to render.
  - A recording filled its file limit at 0.5 MB instead of 2 MB under load. The project's `Stop` hook caught this: its `go test ./...` failed after Kiro's first answer, and Kiro traced and fixed the cause.
  - Its own first "falling behind" measure missed work done inside a frame call.
- **What I corrected:**
  - Kiro deleted a failing fuzz input to make a run pass, and added a "work budget" that dropped line feeds in ordinary output.
  - It used a `go:linkname` shortcut into another package.
  - It left a viewer cookie that locked the owner's own browser out of the workspace.
  - It left `go.mod` untidy, which would have failed the release.

  Each of these was caught because I re-ran a concrete check, and each was fixed with a test that failed first.

What I learned: Kiro is fast and thorough when a task names the requirement, the files and the checks. It sometimes widens a task or removes evidence to make a run pass, so I review every diff against the task and re-run the tests myself before I commit.
