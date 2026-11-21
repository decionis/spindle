# Terminal sharing tasks

Run each task as its own Kiro session on its own branch. In each session: read requirements.md and design.md, write the failing test named in the task, show it failing, make the smallest change, run `go test -race` and `go vet` on the touched packages, and stop. Do not commit or push. A person reviews and commits. Record each session in `docs/evidence/kiro-run.md`: date, Kiro version, task, failing test, accepted change, validation and lesson.

Kiro CLI command used so far: `kiro-cli chat --v3 --no-interactive --trust-tools=fs_read,fs_write,execute_bash,grep,glob "<task text>"`. Hooks fire only with `--v3`.

## Stage A

- [x] T1 Emulator decision. Build the testdata corpus. Write `screen` with both candidate emulators behind the interface, and run the corpus test on both. Keep the one that passes with fewer exceptions, and record the result in design.md. Proof: corpus test (S8).
- [x] T2 `cast` reader and writer with bounds. Proof: input events rejected, oversize and non-monotonic files rejected, round trip of a valid file (S3, S4).
- [x] T3 Fuzz target for `screen.Write`, run for 60 s in the session. No panic, and nothing outside the allowlist in any frame (S8).
- [ ] T3a Follow-up from the T3 review. (1) The 32 KiB flush blocks are cut at fixed byte offsets, so a combining mark that lands exactly on a block edge is still dropped, now deterministically. Cut blocks at a grapheme boundary instead (`github.com/rivo/uniseg` is already a dependency), with a test that puts an accent at byte 32767. (2) `charmScreen.Close` relies on `Emulator.InputPipe()` being an `*io.PipeWriter`. Add a test that fails if that ever stops being true, so a library upgrade cannot silently bring the race back.
- [ ] T4 `record` on Unix with a fake clock: indicator text, 5-minute and 2 MiB stops with the reason, no environment in the file, typed input absent (S1-S4). Windows returns the S12 error.
- [ ] T5 `scan` with one test per pattern. Reports time and line only (S6).
- [ ] T6 Workspace storage and envelope: private asset, envelope fields, required caption, NNTP round trip, export text, delete keeps the envelope (S5, S7, S10, S11). Image validation unchanged.
- [ ] T7 HTTP routes: upload (owner only, bounded) and frames (S5, S8). Tests include the HTML-injection case and the hosted-mode auth case.
- [ ] T8 CLI `spindle record` and `spindle play` (S1, S2, S9, S12).
- [ ] T9 TUI attach flow: list, private play, scan hits, explicit confirm, recording card in the thread. Add PTY journey steps to `scripts/test-terminal.py` (S6, S9).
- [ ] T10 Browser player and attach flow, plus a Playwright journey: play, pause, seek, text-only view, no injected elements, keyboard reachable, 44 px targets (S6, S8, S9).
- [ ] T11 Stage A review gate. A person records a synthetic, sanitized demo shell, inspects the file, replays it privately and attaches it. Only then continue to Stage B. If this is not done by 28 November, cut Stage B.

## Stage B (only after T11)

- [ ] T12 `hub` with a bounded queue per viewer, skip-to-latest, and Stop within 1 s (S13, S16).
- [ ] T13 Share routes and one-use viewer links, reusing the device-link code in `internal/access`: 5 viewers, 30-minute expiry, refusal reasons (S14, S18).
- [ ] T14 Publisher CLI `spindle share` with audience count, elapsed time and Stop (S13).
- [ ] T15 Viewer page and reconnect labelled "joined at mm:ss" (S15, S17).
- [ ] T16 Judge-stack smoke step for one share with two viewers in CI (S13-S18).
