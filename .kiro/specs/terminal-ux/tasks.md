# Terminal UX tasks

Read requirements.md and design.md first. Each task is one session on its own branch from `ux-review` once P1 is committed.

**In each session:**
1. Write the failing test named in the task and show it failing.
2. Make the smallest change that passes it.
3. Run `go test -race` and `go vet` on the packages you touched, then stop.

Don't commit or push; a person reviews and commits. Record each session in `docs/evidence/kiro-run.md`: the date, the Kiro version, the task, the failing test, the accepted change, the validation and the lesson. After review, tick the matching box in `works.ux-review.md` and add a row to its log.

**Who owns which files:** Claude Code owns `internal/tui` and `cmd/spindle` until the P1 tasks (K0) are committed. Don't start K1 or later before that. After that, run the K tasks one at a time. They all touch `internal/tui/view.go`, so parallel branches would conflict.

Command to run each task: `kiro-cli chat --v3 --no-interactive --trust-tools=fs_read,fs_write,execute_bash,grep,glob "<task text>"`

## P1 (Claude Code, not for Kiro)

- [x] K0 U01, U02, U03, U06. Done by Claude Code on `ux-review`. See the results in works.ux-review.md. Kiro starts with K1 on a branch from `ux-review`.

## P2

- [x] K1 U05 editing keys. Done in session 27; Alt+B/F added in review. Failing tests:
  - Ctrl+W on `"ship the canary"` with the cursor at the end leaves `"ship the "`.
  - Ctrl+U at the end of the second line of `"a\nbc"` leaves `"a\n"`.
  - Ctrl+A and Ctrl+E move the cursor within the current line.
  - Each of these keys on `"café 👍🏽"` never splits a grapheme cluster.
  - None of them change a frozen draft.

  Update the help screen and the README.
- [x] K2 U04 live search. Done in session 28; colour-mode escape residue fixed in review. Failing tests:
  - Typing `can` after `/` filters before Enter is pressed.
  - Esc restores the filter that was active before `/`.
  - Reopening `/`, typing one letter, then Ctrl+U clears the old query (uses K1).
  - The pane header reads `Search: canary · 1 of N`.
  - The editor label doesn't contain `DRAFT`.
  - With `NO_COLOR=1`, a match is marked `[canary]`.
- [x] K3 U07 draft marker. Done in session 29; no defects found in review. Failing tests:
  - After Esc from the chat box, `View()` contains the chat draft marker and the notice names `c`.
  - After Ctrl+X, the marker is gone.
  - A kept reply draft shows the decision's title.
- [x] K4 U08 compose jump. Done in session 30; colour-test assertion added in review. Failing test: at 80×24, scroll up with PgUp, select a message, press `c`. The last message's text is in `View()`, and the selection is still there.

## P3

- [x] K5 U09 key names and help. Done in session 32. Owner decisions: r is "resurrect" ("Enter saves the decision" names the last step); q stays as quit and is documented.
  - Choose "save decision" or "resurrect" and apply it everywhere. Record the choice in works.ux-review.md.
  - Decide what to do about `q` and record it.
  - Failing tests:
    - Every key in `navigationKey`, `overlayKey` and `editKey` appears in the help text (the test reads the switch cases).
    - `?` closes the help screen.
    - All help rows have their description in the same column.
- [x] K6 U10 sources view. Done in session 35; no defects found in review. Failing tests:
  - Rendering `s` on a saved decision gives no line containing `---`.
  - The source time equals the live room's `15:04` time for the same message.
- [x] K7 U11 visual fixes. Done in session 36 (source written before tests; failing run shown afterwards); doubled overlay footer fixed in review. Screenshots replaced at the owner's request (captures from `9c88968`). Failing tests, one per check in works.ux-review.md UX11. Update `design_test.go`, and re-capture the screenshots with `scripts/test-terminal.py`.
- [x] K8 U12 CLI help and errors. Done in session 34; no defects found in review. Failing tests in `cmd/spindle/main_test.go`:
  - `demo --help` exits 0, and its output has no `flag: help requested`.
  - `spindle nope` prints the error first and exits 2.
  - The usage descriptions start in the same column.

## Found during review

- [x] K9 U13 live pane row budget. Done in session 31; no defects found in review. Failing test: at 80×24 and 120×36 (editor closed and open), with a conversation longer than the pane and scrolled to the top, the rendered live pane has no blank content row while the last visible message is cut. Derive the capacity from `frame` (border and padding) and the two heading rows, and use it in `liveViewport`, `scrollLive`, `positionLive` and PgUp/PgDn. Check the decisions pane (`height-8`) and overlays (`height-6`) for the same mismatch. Test in colour mode as well as with `NO_COLOR`.
