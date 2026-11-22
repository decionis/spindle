# UX review — implementation tracker

Source: [brief.ux-review.md](brief.ux-review.md) · Opened: 22 November 2026

Each work item has the same ID as its finding. To change an item's status, update the **Status** line and add a row to the [log](#log).

**Status values:** `todo` · `in progress` · `done` · `won't do` (give the reason in the log)

**An item is done when:**
1. every acceptance check for it passes;
2. a test exercises the behaviour where one is practical (see the note at the end of this section);
3. `go test ./...` passes;
4. the README, the help screen and the footer all describe the changed behaviour the same way.

On point 2: TUI behaviour can be tested at model level in `internal/tui/*_test.go`, or end to end with `scripts/test-terminal.py`.

## Summary

| ID | Item | Priority | Size | Status |
| --- | --- | --- | --- | --- |
| UX01 | Sending while offline must not lock the draft | P1 | S | todo |
| UX02 | Store drafts in one place for every way of starting the UI | P1 | M | todo |
| UX03 | Don't count your own posts as unread | P1 | S | todo |
| UX04 | Live search with match count | P2 | M | todo |
| UX05 | Add the standard terminal editing keys | P2 | S | todo |
| UX06 | Clear stale and contradictory status messages | P1 | S | todo |
| UX07 | Show that a kept draft exists | P2 | S | todo |
| UX08 | Opening the chat box jumps to the latest message | P2 | S | todo |
| UX09 | Make key names and the help screen match | P3 | S | todo |
| UX10 | Tidy the Sources view and use one timezone | P3 | S | todo |
| UX11 | Small visual fixes | P3 | S | todo |
| UX12 | Command-line help and error polish | P3 | S | todo |

**Priority:** P1 = do first (stuck states, noise in every session) · P2 = expected by terminal users · P3 = polish. **Size:** S ≤ half a day · M ≤ 1.5 days.

---

## UX01 — Sending while offline must not lock the draft

**Status:** todo · **Priority:** P1 · **Files:** `internal/tui/tui.go`, `internal/tui/editor.go`, `internal/tui/state.go`

Today any network error marks the send as "maybe delivered" (`tui.go:134`), which freezes the draft as `UNCONFIRMED`. That happens even when the app already knows it's offline, or when the connection was refused before anything was sent.

- [ ] If `gatewayOffline` is true, pressing Enter doesn't send. It shows "Offline — your draft is kept. Enter sends once the workspace reconnects." and the draft stays editable.
- [ ] Connection refused, and other errors where the request never reached the gateway, count as "not sent": `ambiguous: false`, and the draft is not frozen.
- [ ] Timeouts and connection resets after the request was written still freeze the draft, as today. Retrying the unchanged draft must still be safe.
- [ ] The frozen-draft hint is rewritten in plain language, e.g. "Spindle isn't sure this was saved. Enter checks without sending twice · Ctrl+X discards".
- [ ] Tests: sending with no gateway leaves `frozen == false` and the text editable. A timeout after the request was sent still sets `frozen == true`.

## UX02 — Store drafts in one place for every way of starting the UI

**Status:** todo · **Priority:** P1 · **Files:** `cmd/spindle/main.go`, `internal/tui/drafts.go`, `README.md`

- [ ] `spindle demo --tui` and `spindle tui --url <same gateway>` read and write the same draft file.
- [ ] The draft file is named after the workspace ID and a normalised origin, so `127.0.0.1` and `localhost` on the same port give the same file. Alternatively, use the workspace ID alone if the gateway's workspace ID is reliably unique.
- [ ] Drafts already saved in `<data>/tui-drafts.json` are loaded once and moved to the shared location, with no data loss.
- [ ] Test: keep a draft in a session started with `demo --tui`, quit, attach with `spindle tui`, and the draft is restored.

## UX03 — Don't count your own posts as unread

**Status:** todo · **Priority:** P1 · **Files:** `internal/tui/state.go`

- [ ] Messages written by the local nick, and the gateway's "Saved decision:" / "[terminal]" echoes of this client's posts, are not added to `unread` / `unreadItems` (`state.go:31`).
- [ ] After saving a decision or a reply, the live pane and the left sidebar show no "unread" count.
- [ ] Test: apply a state that only adds your own echo while `pane == 1`, and `unread == 0`.

## UX04 — Live search with match count

**Status:** todo · **Priority:** P2 · **Files:** `internal/tui/editor.go`, `internal/tui/view.go`, `internal/tui/tui.go`

- [ ] The decisions pane filters on every keystroke. Enter only closes the search box and keeps the filter.
- [ ] Esc in the search box puts back the filter that was active before the box opened. Esc in the normal view clears the filter, as today.
- [ ] Reopening `/` shows the current query selected or easy to replace: the first typed letter replaces it, or Ctrl+U clears it (see UX05).
- [ ] The search box label drops `DRAFT`; it reads `Search decisions`.
- [ ] While filtered, the pane header shows `Search: canary · 1 of 3`.
- [ ] The matching text in the title and body is highlighted (skipped under `NO_COLOR`; use the ASCII fallback marker).
- [ ] The two footer lines in search mode no longer repeat each other.
- [ ] Tests: the filter updates on each key; Esc puts back the previous filter; the count is shown.

## UX05 — Add the standard terminal editing keys

**Status:** todo · **Priority:** P2 · **Files:** `internal/tui/editor.go`, `internal/tui/view.go` (help), `README.md`

- [ ] Ctrl+W and Alt+Backspace delete the previous word, respecting grapheme boundaries.
- [ ] Ctrl+U deletes to the start of the line; Ctrl+K stays as remove-last-attachment. If Ctrl+K stays, document that it does not delete to the end of the line, as it does in most shells.
- [ ] Ctrl+A / Ctrl+E move to the start / end of the line.
- [ ] Alt+Left / Alt+Right (or Ctrl+Left / Ctrl+Right) move one word.
- [ ] None of these keys change a frozen draft (UX01 rules apply).
- [ ] The help screen and the README key table list the new keys.
- [ ] Tests for each key, including on multi-byte text (emoji and combining characters).

## UX06 — Clear stale and contradictory status messages

**Status:** todo · **Priority:** P1 · **Files:** `internal/tui/navigation.go`, `internal/tui/state.go`, `internal/tui/view.go`

- [ ] A one-off status message (export, handoff, delete, "cleared") goes away on the next unrelated action, or after a short timeout, so it never shows over an unrelated screen.
- [ ] Esc with no selection and no filter shows nothing (`navigation.go:148`).
- [ ] With a gateway that was never reached, the header reads `CONNECTING  |  No workspace yet` instead of "Showing the last confirmed conversation" (`view.go:99`).
- [ ] With a gateway that was never reached, the empty room tells the user to start a gateway instead of "Press c to start the conversation" (`view.go:428`).
- [ ] Tests: the export message is gone after opening `m`; Esc on a clean view leaves the status empty; the header text is right before the first connection.

## UX07 — Show that a kept draft exists

**Status:** todo · **Priority:** P2 · **Files:** `internal/tui/view.go`, `internal/tui/editor.go`

- [ ] The "Draft kept" message names the key, e.g. "Draft kept. Press c to continue it." (r for a decision; a on the same thread for a reply).
- [ ] With the editor closed, the footer or the left sidebar shows each kept draft, e.g. `✎ chat · decision`. ASCII mode shows `* drafts: chat, decision`.
- [ ] A reply draft shows a marker on its decision in the decisions pane.
- [ ] Test: after Esc from the chat box, the view shows the draft marker; after Ctrl+X it's gone.

## UX08 — Opening the chat box jumps to the latest message

**Status:** todo · **Priority:** P2 · **Files:** `internal/tui/navigation.go`, `internal/tui/view.go`

- [ ] Pressing `c` turns live-follow back on and scrolls to the latest message, without clearing the current selection.
- [ ] At 80×24, with the chat box open, the latest message is fully visible above it.
- [ ] Test: scroll up, press `c`, and the visible rows include the last message.

## UX09 — Make key names and the help screen match

**Status:** todo · **Priority:** P3 · **Files:** `internal/tui/view.go`, `internal/tui/navigation.go`, `README.md`

- [ ] Pick one name for `r` ("save decision" or "resurrect") and use it in the footer, help, editor label and README.
- [ ] `q`: either list it in help and the footer, or require confirmation when messages are selected, or remove it. Record the choice in the log.
- [ ] The help screen lists `p` (reply in the simulator), `x` (end a handoff), and `Enter` / `o` in the attachments screen.
- [ ] `?` and `q` close the help screen as well as Esc.
- [ ] Fix the one-column misalignment of the "Arrows/Home/End" help row (`view.go:542`). Build the help rows from a two-column table so they can't drift again.

## UX10 — Tidy the Sources view and use one timezone

**Status:** todo · **Priority:** P3 · **Files:** `internal/tui/view.go` (and the archive formatter if needed)

- [ ] The Sources view starts with a clean heading (e.g. `ORIGINAL CONVERSATION · #build-room`) and no leftover `#build-room ---` (`view.go:463`).
- [ ] Source timestamps use the same local `15:04` format as the live room. The UTC form stays only in the exported Markdown and the archive.
- [ ] Test: render `s` on a saved decision; there is no `---` delimiter and the time matches the live row.

## UX11 — Small visual fixes

**Status:** todo · **Priority:** P3 · **Files:** `internal/tui/view.go`, `internal/tui/navigation.go`

- [ ] Remove the terminal size from the header, or show it only while resizing or when `SPINDLE_DEBUG` is set.
- [ ] The thread's key hints sit on the bottom row of the decisions pane.
- [ ] Message checkboxes appear only once at least one message is selected. The `>` cursor and `[saved]` / `[new]` tags still show.
- [ ] ASCII mode doesn't produce `SYSTEMS LAB | demo  |`. Use `-` for the in-label dot, or change the header separator.
- [ ] `e` with no decision explains why, like `a`, `h` and `D` do.
- [ ] The overlay footer leaves out "PgUp/PgDn scroll" when everything fits on screen.
- [ ] Update the design tests in `internal/tui/design_test.go` and re-capture `assets/screenshots/` if the layout changes.

## UX12 — Command-line help and error polish

**Status:** todo · **Priority:** P3 · **Files:** `cmd/spindle/main.go`

- [ ] `spindle <cmd> --help` exits 0 and doesn't print `flag: help requested` (handle `flag.ErrHelp`).
- [ ] An unknown command prints `spindle: unknown command "x"` first, then a short hint (`Run spindle --help for commands.`), and exits 2.
- [ ] Line up the usage columns (`main.go:182`); build them with `text/tabwriter`.
- [ ] Tests in `cmd/spindle/main_test.go` for the exit codes and output.

---

## Final check

Once all P1 and P2 items are done, run these and tick each one:

- [ ] Re-run the full journey at 120×36 and 80×24 with `scripts/test-terminal.py`.
- [ ] Repeat the offline checks: no gateway at start, and the gateway killed while a draft is open.
- [ ] Check `NO_COLOR=1 SPINDLE_ASCII=1`, and a resize below 80×24 and back.
- [ ] Update `brief.ux-review.md` with a "Resolved" note per finding, linking to the commit.

## Log

| Date | ID | Change | By |
| --- | --- | --- | --- |
| 2026-11-22 | all | Tracker created from brief.ux-review.md | — |
