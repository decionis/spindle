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
| `internal/web` | `POST /api/recordings` (upload a finished cast; owner only; bounded body; validated by `cast`). `GET /api/recordings/{id}/frames?from=ms&to=ms` returns rendered frames as JSON for the browser player. Stage B adds the share routes listed under Live share routes (T13) below. |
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
| Viewer queue | 32 messages |
| Publisher input queue | 1 MiB of accepted but unrendered bytes (`hub.MaxInputBytes`); a write that would pass it stops the share |
| CSI numeric parameter | 30,000 (`MaxCols*MaxRows`), clamped before the emulator |
| Render deadline | 10 s for a recording at upload (T7); a live share is stopped when the oldest input that no published frame shows yet is more than 2 s old (T12) |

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

### Live share routes (T13)

Code: `internal/web/share.go` (manager and routes), `internal/access/links.go` (one-use links and viewer sessions), guard changes in `internal/web/access.go`.

- **Share state is in the gateway process only.** The manager, the links and the viewer sessions are in memory and do not survive a restart. A restart ends the share (the publisher's next request gets 404) and invalidates every link. Nothing about a share is written to the workspace, the recordings or the media store (S18). The one exception is the restart record described under "Restart record (N2)".
- **One share at a time.** `POST /api/shares` fails with 409 while the current share exists. The share stays "current" until its hub's `Wait()` returns, not only until `Stop`, so a share stopped for falling behind cannot overlap a new render (T12 review). The reason is `stopping` in that window and `running` otherwise. The last finished share is kept (one record) so the owner's status line and late viewers can read "ended" and its reason; starting another share replaces it.
- **Publisher routes (owner only).** `POST /api/shares {cols, rows}` returns 201 `{id, started}`. `POST /api/shares/{id}/output` takes raw bytes, at most 64 KiB (413 above), and returns 204; after the share ended it returns 410 with `reason`. `POST /api/shares/{id}/resize {cols, rows}` returns 204. `GET /api/shares/{id}` returns `{id, audience, elapsed_ms, remaining_ms, ended, reason, viewers}` (see "Owner view of the audience (N3, N4)"). `POST /api/shares/{id}/stop` returns `{id, ended, reason}` and can be repeated. Sizes are 1..300 by 1..100. The guard needs the same-origin client header on every unsafe request; hosted mode also needs the owner session with CSRF, or the owner bearer token (no CSRF, as for other routes). Device and viewer sessions get 403 and anonymous callers 401. On loopback demo there is no sign-in, so the owner is any request without a viewer cookie and a loopback `Host`.
- **Links.** `POST /api/shares/{id}/links` returns `{url, expires}`. The URL is `<public origin>/watch#code=<code>` (hosted) or `http://<host>/watch#code=<code>` (demo); the page at `/watch` is T15. The code is 256 random bits in the fragment, never in a query. Only its SHA-256 is kept, with its share, expiry (30 minutes after creation) and a used flag. Used and expired records stay for 24 hours (hash only) so a late visitor is told "expired" or "used" and not "unknown". At most 32 unused links per share (429 above).
- **Redeem.** `POST /api/share-session {code}` (no sign-in) checks the code, then the share, then a seat, and only then consumes the code, so a refused "full" link still works when a seat opens. Seats are the hub's audience plus sessions that were redeemed in the last 2 minutes and have not connected yet, so five redemptions cannot all connect and a sixth redeem still gets "full". It returns `{share_id, elapsed_ms, expires}` and sets the session cookie. Statuses: unknown 404, used 410, expired 410, ended 410, full 409; the body has `error` (plain text) and `reason` (`unknown`, `used`, `expired`, `ended`, `full`).
- **Viewer session.** An in-memory token scoped to one share, valid for 10 minutes (longer than the 5-minute share limit), hash only. Cookie `__Secure-spindle-viewer` in hosted mode (Secure, HttpOnly, SameSite=Strict; `__Host-` is not used because it requires Path=/) and `spindle-viewer` (HttpOnly, SameSite=Strict, not Secure, because demo runs over http) on loopback. The cookie's Path is `/api/shares/{id}/watch`, the share's watch stream only, so a browser never sends it to `/api/state`, to the owner's share routes (`/api/shares/{id}`, `/links`, `/stop`) or to any other route. The redeem route needs no viewer cookie. The session stays valid after the share ends so a reconnecting viewer reads the `ended` event instead of a 403.
- **Guard.** A request with a valid viewer session and no owner or device sign-in can use only `GET /api/shares/{its id}/watch` and `POST /api/share-session`, plus the pages anonymous visitors already see (`/`, `/login`, `/phone`, `/static/`, `/api/health`, `/api/login`, `POST /api/device-session`). Everything else is 403, including HEAD on the watch path. In hosted mode a browser that also holds an owner cookie is the owner. On loopback demo a request without a viewer cookie is the owner's, as before. Because the cookie is only sent to the watch path, an owner who opens a viewer link in the same browser keeps the workspace (`TestViewerCookieNeverReachesOwnerRoutesInTheSameBrowser`). The route-walk test still sends the cookie to every route and requires the guard to refuse all but the two viewer routes.
- **Watch stream.** SSE, one `data:` JSON object per event: `elapsed_ms` plus exactly one of `frame` (the `GET /api/recordings/frames` shape, with `ms` equal to `elapsed_ms`), `skipped: true`, or `ended: {reason}`. The first event is the current full frame. A comment `: keepalive` goes out every 15 s. The session is checked against its token at every event and heartbeat; when it has expired, `ended` with "Your viewing session expired." is sent and the stream closes. `ended` may carry `viewer_only: true` (removed or expired viewer): the share goes on and the page must not say it ended. A stream ends with `ended` when the share ends (within 1 s of Stop) and closes. Each write has a 10 s deadline so a client that stops reading cannot hold a seat; the hub queue (32) means a slow reader costs only its own `skipped` notice. Opening a second stream with the same session closes the first, so a reconnect does not need a second seat; it gets the current frame and a new `elapsed_ms` for "joined at mm:ss" (S17).
- **No viewer to publisher path (S15).** The watch handler holds a `hub.Viewer`, which has `Messages` and `Leave` only. The route walk test sends a viewer session to every registered route and requires success from the two allowed ones only; it also checks that nothing reached the screen.
- **Rate limit.** `POST /api/share-session` uses the same per-client limiter as sign-in (10 requests a minute per remote IP, at most 256 tracked clients), with its own counter so redeeming does not use up sign-in attempts. Over the limit it returns 429 with `Retry-After: 60` and `reason` `rate_limited`, before the code is looked at.
- **Not done here.** The CLI is T14 and the viewer page T15. Removing one viewer and the workspace panel came later (N3, N4 below).

### One wording per stop reason (N7)

Package `internal/termshare/reason` is the only place that holds the texts viewers read: "The owner stopped sharing.", "The command exited.", "The 5-minute limit was reached.", "The connection to the gateway was lost.", "Sharing could not keep up.", and for one viewer "The owner removed you from this share.", "The gateway restarted; this share has ended." and "Your viewing session expired." and "The screen could not be shown safely.". The hub's own stops use `TextTimeLimit` (the 5-minute limit) and `TextBehind` (render too slow, and input queue over 1 MiB). The web routes map the wire key of `POST .../stop` through `reason.Text`. The CLI names a reason only with the `reason.Key*` constants (a test scans `share.go` for string literals). Tests: every gateway-side stop (hub limit, render behind, input bound, session expiry) ends with a fixed text in the viewer stream and in the owner's status; every key the CLI sends has a fixed text. The CLI's own last line ("Sharing stopped: you stopped it.") is the owner's message and is not viewer text.

### Restart record (N2)

Shares, links and sessions stay in memory. After a restart a viewer's browser still holds its cookie and reconnects, which was a 403 ("open the viewing link again"). To tell it why, the gateway keeps a small file (`shares.json` in the data folder, mode 0600, `Config.SharesPath`; empty means memory only). For each viewer session it holds the SHA-256 of the session token, the share id and the session's own expiry (10 minutes), at most 256 entries, written atomically at redeem and when the owner removes the viewer. It holds no token, link code, output or address.

A watch request that has no valid in-memory session is answered with one `ended` event, "The gateway restarted; this share has ended." (`viewer_only` not set), only when the cookie's hash is in the record for exactly the requested share id and that share is not in this process. Every other case keeps the same 403 with the same body, whether or not the share id exists, so the answer cannot be used to find out which ids exist; guessing needs a token the gateway issued for that id. Options not taken: answering "ended" for any unknown id with a cookie (cannot tell a former viewer from a forged cookie, and differs from the 403 of a current share), and persisting whole shares (more state, more to leak). A missing or damaged file starts an empty record, so a bad file never stops the gateway. The `spindle` commands `demo` and `serve` pass `<data>/shares.json`. The page shows the text once, does not retry, and does not add "This share has ended." a second time. Limit: a gateway started without `SharesPath` (the judge fixture) still gives a 403 after a restart. Tests: `share_restart_test.go` (restart in Go, no secrets in the file, no leak of which ids exist, expiry) and the "gateway restart" case in `watch.spec.mjs`, which restarts a real gateway on the same address and data folder and reads the page text.

### Owner view of the audience (N3, N4)

- **Viewers.** Each redeemed session gets an opaque id (128 random bits, unrelated to the token). `GET /api/shares/{id}` and `GET /api/shares` list `viewers: [{id, joined, joined_ms, watching}]` in joining order: `joined` is RFC 3339 wall time, `joined_ms` is the share clock as in "joined at mm:ss", `watching` says a stream is open. No address and no user agent is kept or sent. A viewer whose session expired is not listed.
- **Remove.** `POST /api/shares/{id}/viewers/{vid}/remove` (owner only) closes that viewer's `removed` channel. The stream sends `ended` "The owner removed you from this share." with `viewer_only: true` and closes (well under 1 s), and the session is revoked in `access.Links` (`Revoke`) and dropped from the restart record, so its cookie gets 403 and its used link cannot rejoin. Its seat is free at once. Other viewers are untouched. An unknown or already removed id, or an ended share, answers 404. The CLI has no removal UI.
- **Current share.** `GET /api/shares` (owner only) returns `{active: false}` or `{active: true, id, audience, elapsed_ms, remaining_ms, ended, reason, viewers}`. A share that is stopped but still rendering is not active. `remaining_ms` is 5 minutes minus elapsed, 0 once ended.
- **Panel.** `internal/web/static/share-panel.js` (loaded by `app.html` after `app.js`) polls `GET /api/shares` every 2 s while the page is visible. While a share is active it shows the section "Live share": "N watching · elapsed mm:ss · mm:ss left", the viewers with a Remove button each, "Create viewer link" and "Stop sharing". With no share it shows only the line "Start a live share from a terminal: spindle share -- your-command". The browser cannot run a command, so it cannot start a share. Remove and Stop ask first in a modal dialog; the link dialog shows the link with a Copy button. Everything is built with `createElement` and `textContent`; buttons are 44 by 44 px or more; one polite status region says what happened ("Viewer link created", "Viewer a1b2c3 removed.", "The live share ended."), and what the owner just did is not talked over by the next audience count. Focus returns to the control that opened a dialog; when that control is gone (a removed viewer's button) it goes to the next control in the panel, and to the idle line when the share has ended. Tests: `share-panel.spec.mjs` (idle line, active panel, link, remove with a second browser, stop, axe, 44 px at 390 and 1280 px, no HTML strings).

### Test-only link lifetime (N8)

`web.Config.ShareLinkTTL` replaces the 30-minute link lifetime when it is positive; zero or negative keeps 30 minutes. Only tests set it: Go tests through `shareOpts.linkTTL`, and browser tests through the `-link-ttl` flag of `integration_tests/browser/hosted_fixture` (which also has `-plain`, `-addr` and `-data` so a test can stop a gateway and start it again on the same address and data folder). `watch.spec.mjs` uses it to read the real "expired" refusal instead of an injected reply. The "too many attempts" reply is still injected there; the Go test covers the gateway side.

### Live hub (T12)

`internal/termshare/hub`. One goroutine per share owns the screen (`Write`, `Resize`, `Frame`, `Close`); a second goroutine only watches the clock. Both use an injected `Clock`.

- **Publisher input.** `Share.Write` and `Share.Resize` copy the input into a queue and return at once. The queue is bounded by bytes (1 MiB, counting the batch being rendered; a resize counts 16). A write that would pass the bound stops the share with the "Sharing could not keep up." reason and returns `*StoppedError`. Nothing is dropped silently. The publisher side should write in pieces of at most 64 KiB; a single larger write is refused only if it does not fit.
- **Frames.** The render goroutine publishes `screen.Frame` on a 50 ms tick, only when input arrived since the last frame (at most 20 per second). Frames are shared between viewers and read-only. Every message carries the elapsed time since the share started, for "joined at mm:ss".
- **Viewers.** `Join` returns a `Viewer` with `Messages()` and `Leave()` only, so a viewer cannot reach the publisher. The first message is the newest frame. The queue holds 32 messages; when it is full it is emptied and the viewer gets one `skipped` message followed by the newest frame. A sixth `Join` returns `*FullError`. `Stop(reason)` makes room if needed, sends `ended` with the reason and closes every viewer channel without waiting for any reader; it does not wait for the render goroutine.
- **Render deadline.** "Behind" is the age of the oldest input that is not yet in a published frame (queued, being written to the screen, or written but waiting for `Frame`). The adapter does part of its work inside `Frame`, so that counts too. The watchdog checks on every 50 ms tick; if the age is over 2 s it stops the share with "Sharing could not keep up." (N7; this was "rendering could not keep up with the terminal output"). The same watchdog stops the share at 5 minutes with "The 5-minute limit was reached." (was "time limit").
- **Bounded worker.** There is one render goroutine per share and S14 allows one share at a time, so the number of workers is bounded by that rule. Like the media pool, a stuck worker is abandoned: the screen cannot be interrupted inside one `Write` or `Frame` call, so the goroutine exits after the call in progress returns. The emulator adapter flushes in blocks of up to 32 KiB, so that call can take seconds for line feeds at 300x100 (measured: 1 KiB of line feeds 0.12 s, 16 KiB 2.2 s; with `-race` 1.25 s and 23 s). Viewers and the owner are told at 2 s regardless, and the worker is fed in 1 KiB writes so it notices Stop between them.
- Measured on darwin/arm64, go1.26.4: hub tests take 6 to 9 s under `-race`.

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
| Viewer link expired | "This viewing link has expired." (410, reason `expired`) |
| Viewer link used | "This viewing link was already used." (410, reason `used`) |
| Viewer link unknown | "This viewing link is not valid." (404, reason `unknown`) |
| Share ended before the viewer joined | "This share has ended: <reason>" (410, reason `ended`) |
| Share full | "This share is full: 5 viewers at most" (409, reason `full`; the link stays valid) |
| Second share while one runs | "A share is already running; stop it before starting another" (409, reason `running`) |
| Second share while the stopped one still renders | "The previous share is still shutting down; try again in a moment" (409, reason `stopping`) |
| Viewer skipped frames | "You were behind; skipped to the current screen." |
| Share stopped | "The owner stopped sharing." (the `ended` reason sent to viewers) |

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
| Sixth viewer, reused link, expired link, unknown link and ended share refused, each with its own reason | S14 | web test `TestViewerLinkRefusalsHaveTheirOwnReasons`, `TestSixthViewerIsRefusedAndItsLinkSurvives`, `access` link tests |
| A viewer session reaches only its own watch stream and the code exchange; no route reaches the publisher | S15 | web test `TestViewerSessionReachesOnlyItsWatchAndShareSession`: walks every route found in the package source, hosted and demo |
| One share at a time, counted until the render goroutine has exited | S14, T12 carry-over | web test `TestStoppedShareStillRenderingBlocksANewShare` (stuck screen) |
| A live share is never recorded | S18 | web test `TestLiveShareIsNeverRecorded` |
| Slow viewer does not block others | S16 | hub test: one stalled viewer, publisher and other viewers keep up |
| A share that cannot keep up is stopped, not silently lossy | S13, S16 | hub tests: 2 s render deadline with a fake clock (stuck screen and 1 KiB of line feeds at 300x100), 1 MiB input bound, all bytes reach the screen otherwise |
