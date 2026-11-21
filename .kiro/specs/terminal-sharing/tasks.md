# Terminal sharing tasks

Run each task as its own Kiro session on its own branch. In each session: read requirements.md and design.md, write the failing test named in the task, show it failing, make the smallest change, run `go test -race` and `go vet` on the touched packages, and stop. Do not commit or push. A person reviews and commits. Record each session in `docs/evidence/kiro-run.md`: date, Kiro version, task, failing test, accepted change, validation and lesson.

Kiro CLI command used so far: `kiro-cli chat --v3 --no-interactive --trust-tools=fs_read,fs_write,execute_bash,grep,glob "<task text>"`. Hooks fire only with `--v3`.

## Stage A

- [x] T1 Emulator decision. Build the testdata corpus. Write `screen` with both candidate emulators behind the interface, and run the corpus test on both. Keep the one that passes with fewer exceptions, and record the result in design.md. Proof: corpus test (S8).
- [x] T2 `cast` reader and writer with bounds. Proof: input events rejected, oversize and non-monotonic files rejected, round trip of a valid file (S3, S4).
- [x] T3 Fuzz target for `screen.Write`, run for 60 s in the session. No panic, and nothing outside the allowlist in any frame (S8).
- [x] T3a Follow-up from the T3 review. (1) The 32 KiB flush blocks are cut at fixed byte offsets, so a combining mark that lands exactly on a block edge is still dropped, now deterministically. Cut blocks at a grapheme boundary instead (`github.com/rivo/uniseg` is already a dependency), with a test that puts an accent at byte 32767. (2) `charmScreen.Close` relies on `Emulator.InputPipe()` being an `*io.PipeWriter`. Add a test that fails if that ever stops being true, so a library upgrade cannot silently bring the race back.
- [x] T3b Bound costly escape sequences found by the T3a fuzz run: clamp CSI parameters to 30,000 (7-bit and 8-bit), restore the regression input, track 8-bit C1 introducers at block edges.
- [x] T3c Review fix for T3b: remove the work budget that dropped line feeds (`TestSeqOutputIsNotDropped`), keep the cost sweep out of the normal and race runs, and record how linear cost is bounded (deadlines in T7 and T12).
- [x] T4 `record` on Unix with a fake clock: indicator text, 5-minute and 2 MiB stops with the reason, no environment in the file, typed input absent (S1-S4). Windows returns the S12 error.
- [x] T5 `scan` with one test per pattern. Reports time and line only (S6).
- [x] T6 Workspace storage and envelope: private asset, envelope fields, required caption, NNTP round trip, export text, delete keeps the envelope (S5, S7, S10, S11). Image validation unchanged.
- [x] T7 HTTP routes: upload (owner only, bounded) and frames (S5, S8). Tests include the HTML-injection case and the hosted-mode auth case.
  - Acceptance: on upload the recording is rendered once, in a bounded worker, under a 10 s deadline. A recording that does not finish is refused with "This recording is too heavy to play back; record a shorter or quieter session." Test: a 2 MiB recording of only line feeds is refused within about 10 s and nothing is stored; a normal recording is accepted.
- [x] T8 CLI `spindle record` and `spindle play` (S1, S2, S9, S12).
  - Result: `record [--url] [--caption] [--keep FILE] [-- command args]` and `record --upload FILE`; `play [--url] [--text] [--speed 1|2] (ID | --file FILE)`. Player logic is in `internal/termshare/play`; `record.Config` gained `Resize <-chan record.Size`. The caption prompt happens before recording starts, because the record package's input goroutine can still hold a blocked stdin read afterwards and would take the first typed bytes. `--upload` works on every platform; only recording is refused on Windows.
  - Known limits: playback draws frames at their full width and clips only the number of rows, so a recording wider than the terminal wraps. `golang.org/x/term` is not in go.mod, so raw mode uses `charmbracelet/x/term`, which go.mod lists as indirect. `go mod tidy` would only move that line to the direct block.
- [x] T9 TUI attach flow: list, private play, scan hits, explicit confirm, recording card in the thread. Add PTY journey steps to `scripts/test-terminal.py` (S6, S9).
  - Result: `GET /api/recordings` (owner only; device sessions get 403) lists recordings that no article or queued draft carries, newest first, at most 50, with id, caption, `duration_ms`, cols, rows, created, hits and the full `ref`. The scan is stored at upload in `<asset>.scan.json` next to the recording (memory map for an ephemeral workspace) and removed with it; a recording without a scan record is not listed, and an upload whose scan cannot be stored is removed again. In the TUI, Ctrl+R (decision and reply editors only) opens "Attach terminal recording": list, then the player (frames fetched in 60 s windows by a `tea.Cmd`, cancelled on Esc, drawn with `play.Render`), then the confirmation (hits: type `a` and Enter; no hits: Enter; Esc steps back). Attaching happens only from the confirmation. Saved recordings show a card in the thread; `m` plays them (directly when the thread has only recordings, otherwise from the attachments list with Enter).
  - Known limits: seeking past the frames loaded so far stops at the loaded edge until the next window arrives. A frame wider or taller than the overlay is clipped (rows from the bottom, columns from the left) and the status line says so. Recordings uploaded before this change have no scan record and are not offered; upload them again.
- [ ] T10 Browser player and attach flow, plus a Playwright journey: play, pause, seek, text-only view, no injected elements, keyboard reachable, 44 px targets (S6, S8, S9).
- [ ] T11 Stage A review gate. A person records a synthetic, sanitized demo shell, inspects the file, replays it privately and attaches it. Only then continue to Stage B. If this is not done by 28 November, cut Stage B.

## Stage B (only after T11)

- [ ] T12 `hub` with a bounded queue per viewer, skip-to-latest, and Stop within 1 s (S13, S16).
  - Acceptance: a live share whose rendering falls behind the incoming stream by more than 2 s is stopped, in a bounded worker with a deadline. The reason is shown to the owner and to the viewers. Test: a fast stream of line feeds stops the share with that reason, and a normal stream does not.
- [ ] T13 Share routes and one-use viewer links, reusing the device-link code in `internal/access`: 5 viewers, 30-minute expiry, refusal reasons (S14, S18).
- [ ] T14 Publisher CLI `spindle share` with audience count, elapsed time and Stop (S13).
- [ ] T15 Viewer page and reconnect labelled "joined at mm:ss" (S15, S17).
- [ ] T16 Judge-stack smoke step for one share with two viewers in CI (S13-S18).
