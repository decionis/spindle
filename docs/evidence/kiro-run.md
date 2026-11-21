# Kiro evidence: steps to run and record

Status: **not yet run**. No Kiro session, version or hook execution is recorded for this project. These steps are for the entrant to carry out. Fill in only what you observe. The [report template](README.md#kiro-capability-report) says how to write it up.

Scope rule: only Kiro work counts. Changes made with Codex, KiroCrew sub-agents or any other tool must be credited to that tool.

## 1. Confirm Kiro is installed

1. Open the Kiro app, or run `kiro --version` or `kiro-cli --version` in a terminal. At the last check on 12 November neither command was on the PATH.
2. Record the surface (IDE or CLI) and the exact version string.
3. Sign in. Note the account type, but do not record tokens.

### Observed on 21 November 2026

- `kirocrew --version` reports **kirocrew 0.12.2**. The app is `/Applications/KiroCrew.app`.
- `kiro` and `kiro-cli` are **not on the PATH**. No separate Kiro IDE app was found in `/Applications`.
- `~/.kiro/` holds Kiro Crew agent definitions and four session folders. Their contents were not inspected.

- Later on 21 November the Kiro CLI was installed with the vendor script from `https://cli.kiro.dev/install`, run with `--no-modify-path`. `~/.local/bin/kiro-cli --version` reports **kiro-cli 3.5.0**. The directory `~/.local/bin` is not on the PATH, so call it by full path or add it yourself. `kiro-cli whoami` now reports a signed-in GitHub account.
- **Hook run, 21 November 2026 (Kiro CLI 3.5.0, `--v3 --no-interactive`):** `Stop` is a valid trigger name. A temporary probe file with hooks on `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse` and `Stop` logged all five. `Stop` fired once, after the last answer. The default no-interactive engine did not fire hooks. Use `--v3`.
- The Go checks then ran from a hook fired by Kiro. The command in `verify-go.json`, wrapped to write its output to a file, exited with `EXIT=0` and `ok` for all 14 test packages. All results were cached, so the checks passed but did not rerun the tests. The wrapper was a temporary second hook file, since removed. `verify-go.json` was disabled during that run to avoid a double run. It is now `enabled: true`.
- **Task run, 21 November 2026 (Kiro CLI 3.5.0, `--v3 --no-interactive`, read-only tools):** Kiro reviewed the uncertain NNTP acknowledgement path in `internal/workspace/outbox.go` and `internal/wire/nntp.go`. It found **no defect**: every attempt looks up the Message-ID before `Post`, a failed lookup queues instead of posting, and only a 430 reply counts as "not found". It named two minor risks, a 441 rejection with a 430 lookup marked failed, and an exact-match false conflict if a server rewrites MIME. Neither posts twice. It also found that `requirements.md` has no explicit lost-acknowledgement requirement. Kiro's shell tool was denied in non-interactive mode, so it only read files and ran no tests. No code was changed, and no change was accepted or rejected.
- **My check, separate from Kiro:** I read the `outbox.go` code and it matches Kiro's account. `go test -race` passed for `TestLostACKIsVerifiedAfterRestartWithoutReposting` and `TestConflictingArchiveContentIsNotAcknowledged`. Those tests existed before this review.
- I did not capture hook output in this session, so the `Stop` hook is evidenced only by the earlier run.
- Follow-up: R9 now states the lost-acknowledgement requirement in `.kiro/specs/resurrection/requirements.md`. Still open: the first-person record (step 6) and the public-docs update (step 7).

The Kiro Crew line above records an installed Kiro Crew version only. It is not a Kiro IDE or CLI version, and it is not evidence that a Kiro spec, steering file or hook ran. Report the surface exactly as observed, for example "Kiro Crew 0.12.2", and do not relabel it as Kiro IDE.

## 2. Open the project

1. Open `/Users/bonus/develop/products/spindle` in Kiro.
2. Check that Kiro lists the spec `resurrection` and the three steering files `product`, `tech` and `structure` from `.kiro/`.
3. Take a screenshot showing them loaded. Note any file Kiro does not pick up.

## 3. Pick one small, checkable task

Use the task the submission draft already suggests: an **uncertain NNTP acknowledgement**. Spindle must look up the intended Message-ID before it reposts.

1. In the spec, find or add one requirement for it in `.kiro/specs/resurrection/requirements.md`.
2. Ask Kiro to check the current code against that requirement. The code is in `internal/workspace/outbox.go` and `internal/wire/nntp.go`.
3. If Kiro finds a real defect, keep the failing test first. If it finds none, record that result honestly. A review with no change is still valid evidence.
4. Accept or reject each change yourself. Record which you accepted.

## 4. Run the hook for real

The tracked hook `.kiro/hooks/verify-go.json` is now `enabled: true` (first fired 21 November 2026, see step 1). It only fires on the v3 engine.

1. Check the hook schema and trigger names for your installed version: [Kiro hooks](https://kiro.dev/docs/hooks/), or run `kiro-cli` in the project and type `/guide`, then ask which trigger names hooks accept. The file uses trigger `Stop`. I could not confirm that name from the docs, so verify it. CLI 3.x loads standalone files from `.kiro/hooks/` when a session starts.
2. Enable the hook in Kiro. Do this in a branch, not on `master`.
3. Let Kiro finish a turn so the hook fires. Copy the hook output and exit status.
4. If the hook does not fire, record that as a failure. Do not run the same Go commands by hand and call it a hook.

## 5. Check the result yourself

Run the checks from a terminal and keep the output:

```sh
go test -race ./... -count=1
go vet ./...
```

## 6. Write the record

Fill the first-person template in [README.md](README.md#kiro-capability-report). Use this checklist.

| Field | What to capture |
|---|---|
| Date and surface | From step 1 |
| Version | Exact string |
| Task | The requirement from step 3 |
| Spec or steering used | File names loaded in step 2 |
| Hook | Trigger, output, exit status, or "did not fire" |
| Accepted change | Commit hash, or "none" |
| Validation | Output from step 5 |
| Lesson or limit | One specific sentence |
| Artifact | Screenshot or redacted transcript path under private storage |

## 7. Then update the public record

Do these only after steps 1 to 6 produced real results.

1. Add the record to `docs/kiro-development.md` as a dated, separate section. Leave the existing first-person report as it is.
2. Change `enabled` in `.kiro/hooks/verify-go.json` only if the hook fired and you want it on.
3. Update the Kiro rows in `docs/submission-readiness.md` and the Kiro part of the Devpost write-up.
4. Cut or reword any Kiro claim you could not back up.
