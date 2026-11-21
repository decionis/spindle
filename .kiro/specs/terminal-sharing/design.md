# Terminal sharing design

Follows brief.design.md D11 and the tech steering file. Keep domain, wire, persistence, bridge and presentation separate. Add no new network listener: everything goes through the existing gateway HTTP server and its access guard.

## Components

| Package | Job |
|---|---|
| `internal/termshare/cast` | Read and write asciicast v2: a JSON header line, then `[time, "o", data]` and `[time, "r", "COLSxROWS"]` lines. Reject input (`"i"`) events, unknown event types, non-monotonic times, terminals over 300x100, and files over the S4 bounds. Pure, no I/O beyond a reader and writer. |
| `internal/termshare/record` | Run one command in a PTY, copy its output to the user's terminal and to a `cast` writer, enforce the S4 limits, and draw the S2 indicator. Unix uses `github.com/creack/pty`. Windows returns a typed "not supported in this release" error (S12). The child gets the user's environment, but the environment is never written to the file. |
| `internal/termshare/screen` | The isolation boundary. It wraps a terminal emulator behind a small interface: `Write(p []byte)`, `Resize(cols, rows int)`, `Frame() Frame`. `Frame` is rows of text spans with allowlisted attributes only (S8). Everything else in Spindle sees only `Frame`. |
| `internal/termshare/scan` | Secret scan over the text of rendered frames (S6). It returns the time and line of each hit and never the value. The patterns are a fixed list in code with a test per pattern. |
| `internal/workspace` | Store recordings as private assets, reusing the media store's hashing, locator and scope rules. Extend the attachment envelope with `Kind: "terminal-recording"`, `DurationMS`, `Cols`, `Rows` and a required caption. Keep image validation unchanged for image kinds. |
| `internal/web` | `POST /api/recordings` (upload a finished cast; owner only; bounded body; validated by `cast`). `GET /api/recordings/{id}/frames?from=ms&to=ms` returns rendered frames as JSON for the browser player. Stage B adds `POST /api/shares`, `POST /api/shares/{id}/links`, `POST /api/shares/{id}/stop`, and an SSE `GET /api/shares/{id}/watch`. |
| `internal/termshare/hub` (Stage B) | Fan out frames from one publisher to at most 5 viewers. Each viewer gets a bounded queue (32 frames). On overflow, drop that viewer's queue and send the newest full frame plus a `skipped` notice (S16). `Stop` closes all viewers and the publisher stream. |
| `cmd/spindle` | `spindle record [--caption TEXT] [--keep FILE] [-- command args]` records and uploads to the running gateway, then prints the recording ID and the scan hits (positions only); `Ctrl+]` stops. `spindle record --upload FILE` sends a kept file. `spindle play (ID \| --file FILE)` plays in the terminal through `screen`. Stage B: `spindle share [-- command args]`. |
| TUI and browser | In the decision editor: "Attach terminal recording" lists the workspace's recordings, plays one privately, shows scan hits, and asks for confirmation (S6). The thread view shows a recording card with caption, duration and a Play button. The browser player renders `Frame` spans into a `<pre>` with `textContent` only. |

## Emulator choice

Do not hand-write an emulator. Evaluate two maintained Go options against the same test corpus, then record the choice and reasons in this file:

- `github.com/charmbracelet/x/vt` (same family as Bubble Tea)
- `github.com/hinshun/vt10x`

The corpus lives in `internal/termshare/screen/testdata/` and must include: colored `ls` output, a `vim`-style alternate screen, cursor movement and line clearing, UTF-8 wide characters and combining marks, OSC 52 clipboard, OSC 8 hyperlink, OSC 0/2 title, DCS and Sixel, Kitty graphics, bracketed-paste and mouse mode toggles, device status queries, and a 1 MiB random-byte fuzz seed. Pass condition: the frame text is correct, and nothing outside the allowlist appears in any `Frame`.

### Result (T1)

Both candidates were built behind `screen.Screen` and run against the same corpus: 17 cases (`.in` bytes, `.txt` expected text, generated 1 MiB random seed with fixed seed 20261121 fed in uneven chunks) plus attribute and resize tests. Frames are checked by `Frame.Validate` (allowlisted attributes, valid colors, printable UTF-8 only, no ESC or C0/C1) and, for named cases, for leaked payload strings.

| | `charmbracelet/x/vt` v0.1.0 | `hinshun/vt10x` v0.0.0-20220301184237-5011da428d02 |
|---|---|---|
| 17 corpus cases (ls colors, alt screen enter/exit, cursor and clear, wide and combining, OSC 52, OSC 8, OSC 0/1/2, DCS, Sixel, Kitty, iTerm2, mode toggles, device queries, bell, malformed escape, SGR) | pass | pass |
| 1 MiB random seed, no panic, nothing outside allowlist | pass | pass |
| Resize (grow, clamp, 0x0) | pass | pass |
| Attributes and colors | pass | **fail**: SGR 2 (faint) is not tracked, so faint is lost; bold turns color 4 into 12 (bold-as-bright); 24-bit colors below 256 are indistinguishable from palette colors |

Chosen: `charmbracelet/x/vt`. It passes every case, and vt10x loses faint and alters colors, which S8 lists as required attributes. `vt10x` and its dependency were removed. No allowlist check was weakened.

Notes for later tasks:

- `x/vt` answers device queries by writing to an `io.Pipe`. With no reader, `Write` blocks forever on the first query. The adapter reads and discards that pipe in a goroutine, so no reply leaves the emulator. Call `Close()` on the concrete adapter to stop it. The `Screen` interface is unchanged.
- The adapter's span builder replaces any non-printable rune with a space, as a second barrier behind `Validate`.
- During T1 the corpus test had a bug: it searched for C1 controls as the bytes `\x9b` and `\x9f`, which also match inside valid UTF-8 (the emoji in `wide_combining`). It now searches for the runes U+009B and so on. This fixed a false failure and made no check weaker.
- Frames cover the visible screen only. Scrollback is not exposed.
- Block cutting (T3a): `x/vt` drops a combining mark that arrives in a different `Write` call from its base letter, so the adapter collects output and hands the emulator blocks of about 32 KiB. A block is cut at the last grapheme cluster boundary (`rivo/uniseg`) at or before 32 KiB, and never inside a UTF-8 sequence or an open escape sequence (CSI, OSC, DCS and other strings). If no such boundary exists, the bytes stay pending; if pending would pass 128 KiB, it is flushed anyway, which can split a cluster or sequence but keeps memory bounded. Cut points depend only on the bytes, so chunking cannot change the frame. `Close` needs `Emulator.InputPipe()` to return an `*io.PipeWriter`, and a test fails if a library upgrade changes that.
- Known limit (fixed in T3b): `x/vt` took about 7 s for `CSI 33333333 b` (input `"0\x9b33333333b"`). The adapter now clamps CSI parameters. Repetition cost is not limited in the adapter, because that would drop output; see Limits below.

## Data flow

Recording: command → PTY → `record` copies to the user's terminal and to `cast` (output and resize only) → finished file → `POST /api/recordings` → private asset.

Review: asset → `cast` reader → `screen` → frames → `scan` hits → user confirms → envelope added to the draft → normal Resurrect path (outbox, NNTP).

Playback: asset → `cast` → `screen` → `Frame` → TUI view or JSON frames → browser `<pre>`.

Live (Stage B): `spindle share` → PTY → bytes to the gateway over the authenticated HTTP stream → `screen` on the gateway → `hub` → SSE frames to each viewer.

## Limits

These are design defaults. Measure them before claiming them.

| Limit | Value |
|---|---|
| Recording length | 5 minutes |
| Recording output | 2 MiB |
| Terminal size | 300 x 100 cells |
| Frame rate to viewers | at most 20 per second, coalesced |
| Viewers per share | 5 |
| Viewer link lifetime | 30 minutes, one use |
| Viewer queue | 32 frames |
| CSI numeric parameter | 30,000 (`MaxCols*MaxRows`), clamped before the emulator |
| Render deadline | 10 s for a recording at upload (T7); a live share is stopped when rendering is more than 2 s behind (T12) |

### Escape-sequence cost limits (T3b)

A few bytes can make `x/vt` do a lot of work, and in Stage B the gateway renders live streams itself. The adapter (`internal/termshare/screen/clamp.go`) filters bytes before they reach the emulator. The filter follows the emulator's own parser states (7-bit and 8-bit C1 introducers, UTF-8 sequences, string bodies), keeps its state across `Write` calls, and so gives the same result for any chunking.

**Parameter clamp.** Every numeric parameter of a CSI sequence, in 7-bit (`ESC [`) and 8-bit (`0x9b`) form, is clamped to at most `MaxCols*MaxRows` = 30,000. This covers repeat, cursor move, insert, delete, erase, scroll and tab counts. Nothing on a 300x100 screen needs a larger count, and a test compares frames for every counted operation at 99,999,999 and at 30,000. Text in OSC, DCS, SOS, PM and APC strings is not touched, and neither is a `0x9b` byte inside a UTF-8 sequence. Empty parameters stay empty, and leading zeros are dropped (`005` becomes `5`).

**No output is dropped.** The screen package never discards or rewrites input except for the clamp above. An earlier T3b draft added a per-byte work budget that removed line feeds when output was dense. Review showed it corrupts ordinary output: `seq 1 100000` written to an 80x24 screen in one call ended with rows starting at 99936 and merged numbers, because line feeds were dropped. The budget is removed. `TestSeqOutputIsNotDropped` writes that output and requires the last 23 numbers on consecutive rows (it uses 10,000 lines under the race detector, to stay within the time limit) and `TestFilterDropsNothing` requires the filter to return every byte unchanged when no parameter is oversized.

**Remaining linear cost.** After the clamp, each operation costs time proportional to the screen size, and the emulator does about 0.13 ms per scroll at 300x100. Only the clamp bounds the cost of one sequence; the cost of a whole input still grows with its length, and a few bytes can repeat an operation (`ESC c` is 2 bytes). Measured on darwin/arm64, go1.26.4, 300x100, best of 3 (`SCREEN_COSTS=1 go test -run TestReportCosts -v ./internal/termshare/screen`; a 3 s cap is marked "gave up"):

| Input | Cost |
|---|---|
| `CSI 33333333 b` (8-bit or 7-bit) | 2 ms (was about 7 s before the clamp) |
| `CSI 30000 b` x 1000 (9 KB) | over 3 s (gave up) |
| `CSI 65535 b` x 100 (900 B) | 1.2 s |
| `ESC c` and `ESC # 8` x 100,000 (500 KB) | over 3 s (gave up) |
| 100,000 line feeds in a full-screen scroll region (200 KB) | over 3 s (gave up) |
| 100,000 reverse index at the top (200 KB) | over 3 s (gave up) |
| `CSI ?1049 h/l` x 100,000 (1.6 MB) | over 3 s (gave up) |
| `CSI 2 J`, `CSI 3 J` x 100,000 (800 KB) | over 3 s (gave up) |
| insert/delete line x 50,000 (500 KB) | 0.56 s |
| wide characters (1.5 MB) | 0.80 s |
| 200,000 SGR sequences with 12 parameters (5.6 MB) | 0.24 s |
| OSC, DCS and APC strings of 2 MiB | 27 to 33 ms |

Strings and plain text are cheap; repeated scrolls, resets and erases are not. A 2 MiB recording made only of line feeds would take minutes to render. The limit therefore sits where the work is done, not in the filter.

**Design: deadline-bounded rendering (T7, T12; not implemented in T3c).**
- Every render of a recording or a live stream runs with a deadline in a bounded worker, like the image previews in `internal/media`. The worker can be abandoned and its screen discarded; there is no partial frame.
- On upload (T7), the recording is rendered once under a 10 s deadline. If it does not finish, the upload is refused with "This recording is too heavy to play back; record a shorter or quieter session."
- A live share (T12) whose rendering falls behind the incoming stream by more than 2 s is stopped. The reason is shown to the owner and to the viewers.

Not changed by T3b/T3c: scrollback size (setting it to 1 line made no measurable difference), DCS and OSC payload handling inside `x/vt`, and any cost that scales with the screen size you configure. The costs above are for the maximum 300x100 screen; smaller screens are cheaper per operation.

## Workspace storage notes (T6)

- `MediaRef.Kind` is empty for images, so image JSON and payload hashes are unchanged. Recordings use `Kind: "terminal-recording"`, MIME `application/x-asciicast`, and the alt text field as the required one-line caption.
- Duration, size in cells and byte count come from the file read by `cast.Read`; the header size is used for Cols/Rows.
- `Unavailable` is a view-only flag set on copies in snapshots, phone threads and export when a recording's bytes are gone. It is never stored or sent to NNTP.
- Recordings are refused by the image preview and original paths (`media.ErrNotImage`).

## Failure states (D14)

| State | What the person sees |
|---|---|
| PTY unsupported | "Recording is not available on this platform in this release. Playback works." |
| Limit reached | "Recording stopped: 5-minute limit." (or "2 MiB limit") |
| Possible secret | "2 possible secrets at 00:41 (line 3) and 01:10 (line 12). Review before attaching." |
| Recording deleted | The card reads "Terminal recording no longer available", and the caption and hash stay. |
| Viewer link expired or used | "This viewing link has expired or was already used." |
| Viewer skipped frames | "You were behind; skipped to the current screen." |
| Share stopped | "The owner stopped sharing." |

## Correctness properties and their proofs

| Property | Requirement | Proof (to write first, failing) |
|---|---|---|
| No input events are ever written | S3 | `cast` writer test: an input event is rejected; recorder test: typed keys absent from the file |
| Limits stop the recording and say why | S4 | recorder test with a fake clock and a fast-output command |
| Dangerous sequences never reach a Frame | S8 | corpus test over every testdata file, plus a Go fuzz target on `screen.Write` |
| Browser playback cannot inject HTML | S8 | web test: frames containing `<script>` render as text; Playwright check that no element is created from frame text |
| Scan reports positions, never values | S6 | scan test per pattern: output contains time and line, not the secret |
| Envelope survives NNTP, bytes do not | S7, S10 | wire round-trip test, export test |
| Deleted recording keeps a readable envelope | S11 | workspace test |
| Stop ends viewers within 1 s | S13 | hub test with 5 viewers |
| Sixth viewer, reused link and expired link refused | S14 | web test |
| Slow viewer does not block others | S16 | hub test: one stalled viewer, publisher and other viewers keep up |
