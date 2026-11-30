---
inclusion: always
---

# Testing and validation

Test the properties in `docs/briefs/brief.implement.md`: identity, retry and replay, MIME, restart, lost acknowledgement, independent-server interoperability, bounded input. Do not substitute markup snapshots for them.

## Test layers

| Layer | Where | Command |
| --- | --- | --- |
| Unit | `internal/**/_test.go` | `go test -race ./internal/<pkg>/...` |
| CLI | `cmd/spindle/*_test.go` (PTY tests on Unix) | `go test -race ./cmd/...` |
| Journeys | `integration_tests/*.go` with `internal/lab` fixtures | `go test -race ./integration_tests/...` |
| Interop | Ergo and INN2 in containers | `bash scripts/test-interop.sh` |
| Terminal | Real PTY at 80×24 and 120×36, ASCII and colour | `python scripts/test-terminal.py` (needs `scripts/terminal-requirements.txt`) |
| Browser | Playwright + axe in `integration_tests/browser/*.spec.mjs` | `npm run test:browser` |
| Scale | `internal/measure` | `go test -v -run TestMeasure_ArchiveScale ./internal/measure` |
| Hosted | `deploy/judge/smoke.sh`, `smoke-share.sh` | `judge-stack` job in CI; `deploy-cloud` on the VM |
| Fuzz | `internal/termshare/screen` | `go test -fuzz=FuzzScreenWrite -fuzztime=60s ./internal/termshare/screen` |

## Checks by changed boundary

| You changed | Run at least |
| --- | --- |
| Any Go file | `gofmt -l cmd internal integration_tests` (prints nothing), `go vet ./...` |
| `go.mod` | `go mod tidy -diff` (prints nothing) |
| `wire`, `store`, `workspace` | `-race` on that package and `./integration_tests/...` |
| `tui` | `-race ./internal/tui/...` and the PTY journey |
| `web` or `static/*.js` | `-race ./internal/web/...`, `node --check` on changed files, the browser suite |
| `termshare` | `-race ./internal/termshare/...`, `./cmd/...`, the fuzz target for 60 s if `screen` changed |
| Workflows | `actionlint` |
| Shell scripts | `shellcheck`, or `sh -n` if it is missing |
| `deploy/azure/*.bicep` | `bicep lint` and `bicep build` |

Before a handoff, `go test ./...` must pass.

## Writing tests

- Name the behaviour: `TestLostACKIsVerifiedAfterRestartWithoutReposting`, not `TestPost2`.
- Use a fake clock for time limits. Never sleep for a limit's full length.
- Wait for a condition with a deadline; never assume ordering between goroutines (one flaky test waited for only the first of two lines).
- Browser tests use roles and visible text, check focus after each dialog, and run axe on each new view.
- Keep fixtures fictional and labelled. Never put a real token, person or private chat in a test.

## Validation (people and real devices)

These need a person and cannot be replaced by an automated test. Record them in `docs/evidence/` with date, revision, device and limits.

- A walkthrough by someone who did not build Spindle.
- A manual screen-reader pass of the browser workspace.
- A physical-phone round trip with sanitized provider receipts.
- The 3 to 5 person developer study in `docs/developer-study-plan.md`.

Report small samples as small. Do not generalize a speedup from a handful of people.
