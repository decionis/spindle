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
| `cmd/spindle` | `spindle record [--caption TEXT] [-- command args]` records and uploads to the running gateway, then prints the recording ID. `spindle play ID` plays in the terminal through `screen`. Stage B: `spindle share [-- command args]`. |
| TUI and browser | In the decision editor: "Attach terminal recording" lists the workspace's recordings, plays one privately, shows scan hits, and asks for confirmation (S6). The thread view shows a recording card with caption, duration and a Play button. The browser player renders `Frame` spans into a `<pre>` with `textContent` only. |

## Emulator choice

Do not hand-write an emulator. Evaluate two maintained Go options against the same test corpus, then record the choice and reasons in this file:

- `github.com/charmbracelet/x/vt` (same family as Bubble Tea)
- `github.com/hinshun/vt10x`

The corpus lives in `internal/termshare/screen/testdata/` and must include: colored `ls` output, a `vim`-style alternate screen, cursor movement and line clearing, UTF-8 wide characters and combining marks, OSC 52 clipboard, OSC 8 hyperlink, OSC 0/2 title, DCS and Sixel, Kitty graphics, bracketed-paste and mouse mode toggles, device status queries, and a 1 MiB random-byte fuzz seed. Pass condition: the frame text is correct, and nothing outside the allowlist appears in any `Frame`.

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
