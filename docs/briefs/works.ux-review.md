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
| UX01 | Sending while offline must not lock the draft | P1 | S | done |
| UX02 | Store drafts in one place for every way of starting the UI | P1 | M | done |
| UX03 | Don't count your own posts as unread | P1 | S | done |
| UX04 | Live search with match count | P2 | M | done |
| UX05 | Add the standard terminal editing keys | P2 | S | done |
| UX06 | Clear stale and contradictory status messages | P1 | S | done |
| UX07 | Show that a kept draft exists | P2 | S | done |
| UX08 | Opening the chat box jumps to the latest message | P2 | S | done |
| UX09 | Make key names and the help screen match | P3 | S | done |
| UX10 | Tidy the Sources view and use one timezone | P3 | S | done |
| UX11 | Small visual fixes | P3 | S | done |
| UX12 | Command-line help and error polish | P3 | S | done |
| UX13 | Live pane cuts the last line while blank rows remain | P2 | S | done |

**Priority:** P1 = do first (stuck states, noise in every session) · P2 = expected by terminal users · P3 = polish. **Size:** S ≤ half a day · M ≤ 1.5 days.

---

## UX01 — Sending while offline must not lock the draft

**Status:** done · **Priority:** P1 · **Files:** `internal/tui/tui.go`, `internal/tui/editor.go`, `internal/tui/state.go`

Today any network error marks the send as "maybe delivered" (`tui.go:134`), which freezes the draft as `UNCONFIRMED`. That happens even when the app already knows it's offline, or when the connection was refused before anything was sent.

- [x] If `gatewayOffline` is true, pressing Enter doesn't send. It shows "Offline — your draft is kept. Enter sends once the workspace reconnects." and the draft stays editable.
- [x] Connection refused, and other errors where the request never reached the gateway, count as "not sent": `ambiguous: false`, and the draft is not frozen.
- [x] Timeouts and connection resets after the request was written still freeze the draft, as today. Retrying the unchanged draft must still be safe.
- [x] The frozen-draft hint is rewritten in plain language, e.g. "Spindle isn't sure this was saved. Enter checks without sending twice · Ctrl+X discards".
- [x] Tests: sending with no gateway leaves `frozen == false` and the text editable. A timeout after the request was sent still sets `frozen == true`.

**Result:** `post` sorts failures by whether the request can have reached the gateway (`neverSent` in `tui.go`): a dial error or a name that didn't resolve means it didn't, so the draft stays editable and the notice says "nothing was sent". Every other error still freezes the draft. While the workspace is known to be offline, `submitInput` doesn't send, and the editor hint reads "Offline · Enter sends once the workspace reconnects · Esc keeps". A draft that was already unconfirmed stays frozen even when its check is refused (`retrying`). The frozen hint now reads "Spindle isn't sure this was saved · Enter checks, never resends · Esc keeps"; the label reads `UNCONFIRMED · Ctrl+X discards`. Tests: `TestOfflineEnterKeepsDraftEditable`, `TestRefusedConnectionLeavesDraftEditable`, `TestUnconfirmedDraftStaysFrozenWhenItsCheckIsRefused`, `TestLostConnectionAfterSendStaysFrozen`. Checked in a PTY with no gateway, and with the gateway killed while a draft was open: the draft stayed editable, and it sent once the gateway was back.

## UX02 — Store drafts in one place for every way of starting the UI

**Status:** done · **Priority:** P1 · **Files:** `cmd/spindle/main.go`, `internal/tui/drafts.go`, `README.md`

- [x] `spindle demo --tui` and `spindle tui --url <same gateway>` read and write the same draft file.
- [x] The draft file is named after the workspace ID and a normalised origin, so `127.0.0.1` and `localhost` on the same port give the same file. Alternatively, use the workspace ID alone if the gateway's workspace ID is reliably unique.
- [x] Drafts already saved in `<data>/tui-drafts.json` are loaded once and moved to the shared location, with no data loss.
- [x] Test: keep a draft in a session started with `demo --tui`, quit, attach with `spindle tui`, and the draft is restored.

**Result:** The draft file is named after `canonicalOrigin(url)` and the workspace ID. The canonical origin uses a lower-case scheme and host, an explicit port, and one name for `localhost`, `127.0.0.1` and `::1`. `demo --tui` now calls `tui.RunWithLegacyDrafts`, so it uses the shared file. On first load, drafts from the old URL-keyed cache file or the demo `tui-drafts.json` are moved, and the old file is removed only once the move is written. Tests: `TestDemoAndAttachShareDrafts`, `TestOlderDraftFilesAreMovedOnce`, `TestCanonicalOriginTreatsLoopbackNamesAlike`. Checked in a PTY: a draft kept in `demo --tui` on `127.0.0.1:7442` came back in `spindle tui --url http://localhost:7442`. **Known limits:** different ports are different gateways, so a demo on `--addr 127.0.0.1:0` starts a new draft file on each run. Before this change its data-folder file carried drafts over. If both a shared file and an old file exist, the old one is ignored; they are not merged.

## UX03 — Don't count your own posts as unread

**Status:** done · **Priority:** P1 · **Files:** `internal/tui/state.go`

- [x] Messages written by the local nick, and the gateway's "Saved decision:" / "[terminal]" echoes of this client's posts, are not added to `unread` / `unreadItems` (`state.go:31`).
- [x] After saving a decision or a reply, the live pane and the left sidebar show no "unread" count.
- [x] Test: apply a state that only adds your own echo while `pane == 1`, and `unread == 0`.

**Result:** In `applyState`, messages whose author matches the snapshot's `Nick` (compared case-insensitively, as IRC nicks are) are not counted as unread. Test: `TestOwnMessagesAreNotUnread`. Checked in a PTY: after a decision was saved, the live pane and the left sidebar showed no unread count.

## UX04 — Live search with match count

**Status:** done · **Priority:** P2 · **Files:** `internal/tui/editor.go`, `internal/tui/view.go`, `internal/tui/tui.go`

- [x] The decisions pane filters on every keystroke. Enter only closes the search box and keeps the filter.
- [x] Esc in the search box puts back the filter that was active before the box opened. Esc in the normal view clears the filter, as today.
- [x] Reopening `/` shows the current query selected or easy to replace: the first typed letter replaces it, or Ctrl+U clears it (see UX05).
- [x] The search box label drops `DRAFT`; it reads `Search decisions`.
- [x] While filtered, the pane header shows `Search: canary · 1 of 3`.
- [x] The matching text in the title and body is highlighted (skipped under `NO_COLOR`; use the ASCII fallback marker).
- [x] The two footer lines in search mode no longer repeat each other.
- [x] Tests: the filter updates on each key; Esc puts back the previous filter; the count is shown.

**Result:** Done by Kiro as K2 (session 28 in `docs/evidence/kiro-run.md`), reviewed by Claude Code. The list filters on every key and paste. Enter keeps the filter, Esc in the box restores the previous filter, and Ctrl+U clears a reopened query. The label is `Search decisions`, the header reads `Search: <query> · n of total`, and the footer lines no longer repeat. Matches are bold in the living colour, or shown as `[match]` under `NO_COLOR` or ASCII mode. Fixed in review: colour was applied before wrapping, leaving escape residue in every decision title in colour mode; `TestColourHighlightLeavesNoEscapeResidue` guards it. Known limits: a match split across a line break is not coloured, and in the title, which is already in the living colour, a match differs only by bold.

## UX05 — Add the standard terminal editing keys

**Status:** done · **Priority:** P2 · **Files:** `internal/tui/editor.go`, `internal/tui/view.go` (help), `README.md`

- [x] Ctrl+W and Alt+Backspace delete the previous word, respecting grapheme boundaries.
- [x] Ctrl+U deletes to the start of the line; Ctrl+K stays as remove-last-attachment. If Ctrl+K stays, document that it does not delete to the end of the line, as it does in most shells.
- [x] Ctrl+A / Ctrl+E move to the start / end of the line.
- [x] Alt+Left / Alt+Right (or Ctrl+Left / Ctrl+Right) move one word.
- [x] None of these keys change a frozen draft (UX01 rules apply).
- [x] The help screen and the README key table list the new keys.
- [x] Tests for each key, including on multi-byte text (emoji and combining characters).

**Result:** Done by Kiro as K1 (session 27 in `docs/evidence/kiro-run.md`), reviewed by Claude Code. `wordEdge` in `editor.go` finds word edges on grapheme clusters. Ctrl+W and Alt+Backspace delete the previous word, Ctrl+U deletes to the start of the line, Ctrl+A and Ctrl+E move within the line, and Alt+Left/Right, Ctrl+Left/Right and Alt+B/F move one word. A frozen draft allows only the movement keys. Ctrl+K stays "remove last attachment", and help says so. Added in review: Alt+B/F. A PTY run with real key bytes behaved as specified. Note: Ctrl+W and word movement cross line breaks, as in readline.

## UX06 — Clear stale and contradictory status messages

**Status:** done · **Priority:** P1 · **Files:** `internal/tui/navigation.go`, `internal/tui/state.go`, `internal/tui/view.go`

- [x] A one-off status message (export, handoff, delete, "cleared") goes away on the next unrelated action, or after a short timeout, so it never shows over an unrelated screen.
- [x] Esc with no selection and no filter shows nothing (`navigation.go:148`).
- [x] With a gateway that was never reached, the header reads `CONNECTING  |  No workspace yet` instead of "Showing the last confirmed conversation" (`view.go:99`).
- [x] With a gateway that was never reached, the empty room tells the user to start a gateway instead of "Press c to start the conversation" (`view.go:428`).
- [x] Tests: the export message is gone after opening `m`; Esc on a clean view leaves the status empty; the header text is right before the first connection.

**Result:** Confirmations use `m.flash`. A flash expires after 8 s and is cleared by the next navigation key. Errors still go straight to `m.notice` and stay until resolved. Esc says "Selection cleared." or "Search cleared." only when there was something to clear. Before any gateway has answered, the header reads `CONNECTING | No workspace yet; retrying every second`, and the empty room reads "Waiting for the workspace. You can write a draft now; Enter sends it once connected." Tests: `TestSuccessNoticeDoesNotGoStale`, `TestEscReportsOnlyWhatItCleared`, `TestNeverReachedGatewayDoesNotClaimHistory`. Checked in a PTY: "Exported Markdown" no longer showed in the attachments view.

## UX07 — Show that a kept draft exists

**Status:** done · **Priority:** P2 · **Files:** `internal/tui/view.go`, `internal/tui/editor.go`

- [x] The "Draft kept" message names the key, e.g. "Draft kept. Press c to continue it." (r for a decision; a on the same thread for a reply).
- [x] With the editor closed, the footer or the left sidebar shows each kept draft, e.g. `✎ chat · decision`. ASCII mode shows `* drafts: chat, decision`.
- [x] A reply draft shows a marker on its decision in the decisions pane.
- [x] Test: after Esc from the chat box, the view shows the draft marker; after Ctrl+X it's gone.

**Result:** Done by Kiro as K3 (session 29 in `docs/evidence/kiro-run.md`), reviewed by Claude Code with no defects found. Esc names the key that reopens the draft (c, r, a on this decision, p). While the editor is closed, kept drafts are listed in a DRAFTS section of the rail (wide layout) or on the header switcher line (80×24); unconfirmed drafts are marked. A decision with a kept reply shows "✎ Reply draft kept · a continues". The restore notice names the drafts. ASCII mode shows `*`. Known limits: the 14-cell rail shows about 5 characters of a reply's decision title, and a restored reply is named just "reply" in the restore notice.

## UX08 — Opening the chat box jumps to the latest message

**Status:** done · **Priority:** P2 · **Files:** `internal/tui/navigation.go`, `internal/tui/view.go`

- [x] Pressing `c` turns live-follow back on and scrolls to the latest message, without clearing the current selection.
- [x] At 80×24, with the chat box open, the latest message is fully visible above it.
- [x] Test: scroll up, press `c`, and the visible rows include the last message.

**Result:** Done by Kiro as K4 (session 30 in `docs/evidence/kiro-run.md`), reviewed by Claude Code. `c` calls `followLatest` (live-follow on, cursor on the newest message, unread cleared, selection kept) before opening the chat box; restoring a kept chat draft does the same. Added in review: the colour test now asserts colour is actually on. Known limit: at 80×24 with the editor open about 5 message rows fit, so only the newest message is guaranteed to be fully visible.

## UX09 — Make key names and the help screen match

**Status:** done · **Priority:** P3 · **Files:** `internal/tui/view.go`, `internal/tui/navigation.go`, `README.md`

- [x] Pick one name for `r` ("save decision" or "resurrect") and use it in the footer, help, editor label and README.
- [x] `q`: either list it in help and the footer, or require confirmation when messages are selected, or remove it. Record the choice in the log.
- [x] The help screen lists `p` (reply in the simulator), `x` (end a handoff), and `Enter` / `o` in the attachments screen.
- [x] `?` and `q` close the help screen as well as Esc.
- [x] Fix the one-column misalignment of the "Arrows/Home/End" help row (`view.go:542`). Build the help rows from a two-column table so they can't drift again.

**Decisions (owner):** `r` is "resurrect" in the footer, help and README; "save decision" names only the final step (the decision body hint reads "Enter saves the decision"). `q` stays as quit from the normal view and is documented ("q or Ctrl+C exits" in the footer, "q / Ctrl+C" in help); in the help screen `q` and `?` close it. `s` stays as sources; `d` goes to the Decisions pane (not a toggle; `D` still removes a decision, after asking).

**Result:** Done by Kiro as K5 (session 32 in `docs/evidence/kiro-run.md`), reviewed by Claude Code with no defects found. Help rows come from one `helpRows` table padded to the widest key, and list every handled key (a go/parser test checks the switch cases). `?` and `q` close help. The footer reads "q or Ctrl+C exits". `r` is "resurrect" everywhere, and the decision body hint reads "Enter saves the decision".

## UX10 — Tidy the Sources view and use one timezone

**Status:** done · **Priority:** P3 · **Files:** `internal/tui/view.go` (and the archive formatter if needed)

- [x] The Sources view starts with a clean heading (e.g. `ORIGINAL CONVERSATION · #build-room`) and no leftover `#build-room ---` (`view.go:463`).
- [x] Source timestamps use the same local `15:04` format as the live room. The UTC form stays only in the exported Markdown and the archive.
- [x] Test: render `s` on a saved decision; there is no `---` delimiter and the time matches the live row.

**Result:** Done by Kiro as K6 (session 35 in `docs/evidence/kiro-run.md`), reviewed by Claude Code with no defects found. `sourceRows` in the new `internal/tui/sources.go` shows "ORIGINAL CONVERSATION · #build-room", then each source as `author  15:04` in local time with the text wrapped below, as the live room does. It uses the article's structured `Sources` (full timestamps). For older body-only articles it parses `[HH:MM:SS UTC] author: text` and converts using the article's date; lines that don't parse are kept. The archive format and export are unchanged, and search highlighting still works.

## UX11 — Small visual fixes

**Status:** done · **Priority:** P3 · **Files:** `internal/tui/view.go`, `internal/tui/navigation.go`

- [x] Remove the terminal size from the header, or show it only while resizing or when `SPINDLE_DEBUG` is set.
- [x] The thread's key hints sit on the bottom row of the decisions pane.
- [x] Message checkboxes appear only once at least one message is selected. The `>` cursor and `[saved]` / `[new]` tags still show.
- [x] ASCII mode doesn't produce `SYSTEMS LAB | demo  |`. Use `-` for the in-label dot, or change the header separator.
- [x] `e` with no decision explains why, like `a`, `h` and `D` do.
- [x] The overlay footer leaves out "PgUp/PgDn scroll" when everything fits on screen.
- [x] Update the design tests in `internal/tui/design_test.go` and re-capture `assets/screenshots/` if the layout changes. *Design tests needed no change. At the owner's request, the README top image, the landing page image and the terminal images in `assets/screenshots/` were replaced on 23 November 2026 with captures from `e4a06da`. The browser-only `revision1-mobile-thread.png` and the demo recording were not replaced.*

**Result:** Done by Kiro as K7 (session 36 in `docs/evidence/kiro-run.md`), reviewed by Claude Code. The header shows the terminal size only with `SPINDLE_DEBUG`. The thread hint sits on the Decisions pane's bottom content row. Live-room checkboxes appear only while something is selected. ASCII mode uses `-` for in-label dots (`SYSTEMS LAB - demo`). `e` with no decision explains itself. Text-overlay footers drop "PgUp/PgDn scroll" when the content fits. Fixed in review: a doubled "PgUp/PgDn scroll" on the media and attach-input footers.

## UX12 — Command-line help and error polish

**Status:** done · **Priority:** P3 · **Files:** `cmd/spindle/main.go`

- [x] `spindle <cmd> --help` exits 0 and doesn't print `flag: help requested` (handle `flag.ErrHelp`).
- [x] An unknown command prints `spindle: unknown command "x"` first, then a short hint (`Run spindle --help for commands.`), and exits 2.
- [x] Line up the usage columns (`main.go:182`); build them with `text/tabwriter`.
- [x] Tests in `cmd/spindle/main_test.go` for the exit codes and output.

**Result:** Done by Kiro as K8 (session 34 in `docs/evidence/kiro-run.md`), reviewed by Claude Code with no defects found. `main` calls `exitCode`, which returns 0 for success and `flag.ErrHelp`, 2 for usage errors and 1 otherwise. `parseFlags` replaces all 9 `FlagSet.Parse` calls, so a bad flag's message prints once. An unknown command prints only `spindle: unknown command "x"` and `Run spindle --help for commands.`. The usage text is built with `text/tabwriter`. Known limit: a subcommand's `--help` options still go to stderr, where the flag package writes them.

## UX13 — Live pane cuts the last line while blank rows remain

**Status:** done · **Priority:** P2 · **Files:** `internal/tui/view.go` (`liveViewport`, `live`, `frame`, `panelHeight`) · Found in the K4 review (22 November 2026), not caused by K4.

At 120×36, when the live pane was scrolled to the top, the last visible message lost its last wrapped line ("…healthy for" without "an hour"), while 2 blank rows stayed empty below it. The same blank rows appear in the original review screenshots. The row budget `capacity = panelHeight() - 7` in `liveViewport` doesn't match the rows the framed pane really has (border, padding, the heading and meta rows).

- [x] Work out the real content rows of the framed live pane from `frame` (border + vertical padding) and the two heading rows; use the same number in `liveViewport`, `scrollLive`, `positionLive` and PgUp/PgDn.
- [x] Check whether the decisions pane (`memory`, `height-8`) and overlays (`height-6`) have the same mismatch.
- [x] Test: at 80×24 and 120×36, the rows rendered inside the live pane equal its capacity, with no blank rows while content is clipped.
- [x] PTY check at both sizes, with the editor open and closed.

**Result:** Done by Kiro as K9 (session 31 in `docs/evidence/kiro-run.md`), reviewed by Claude Code with no defects found. Measured: a framed pane has `panelHeight - 4` content rows, so the live pane shows `panelHeight - 6` message rows. The code used `- 7`, one row short; that unused row plus the bottom padding row made the 2-row gap. `paneRows(headings)` and `liveCapacity()` in `view.go` now set the live capacity. Second finding: PgUp/PgDn stepped `panelHeight - 7` in every pane, so the decisions pane skipped one row per page. Each pane now pages by its own capacity. The decisions pane (`-8`) and overlays (`-6`) were already rendering correctly.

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
| 2026-11-22 | all | Kiro spec `docs/history/specs/terminal-ux` added; P2/P3 queued as K1–K8 after P1 | Claude Code |
| 2026-11-23 | — | Owner request: header wordmark capitalised to "Spindle" (`e4a06da`); screenshots re-captured from it, because the earlier replacement commit was pushed after #62 had merged. Branch `ux-wordmark-capital` | Claude Code |
| 2026-11-23 | UX11 | K7 by Kiro (session 36), reviewed; doubled overlay footer fixed in review; screenshots replaced at the owner's request. Branch `kiro/ux-k7-visual-fixes`, PR #62 | Kiro, Claude Code |
| 2026-11-22 | UX10 | K6 by Kiro (session 35), reviewed with no defects found. Branch `kiro/ux-k6-sources-view`, PR #61 | Kiro, Claude Code |
| 2026-11-23 | — | Log rows for UX10 and UX11 added late: the original edits used an anchor row that didn't exist on those branches | Claude Code |
| 2026-11-22 | UX12 | K8 by Kiro (session 34), reviewed with no defects found. Branch `kiro/ux-k8-cli-help` | Kiro, Claude Code |
| 2026-11-22 | UX09 | Owner follow-up: `d` goes to the Decisions pane (session 33), reviewed with no defects found | Kiro, Claude Code |
| 2026-11-22 | UX09 | K5 by Kiro (session 32), reviewed with no defects found. Owner decisions: r = resurrect, q documented as quit. Branch `kiro/ux-k5-keys-help` | Kiro, Claude Code |
| 2026-11-22 | UX13 | K9 by Kiro (session 31), reviewed with no defects found; PgUp/PgDn page skip also fixed. Branch `kiro/ux-k9-live-rows` | Kiro, Claude Code |
| 2026-11-22 | UX08 | K4 by Kiro (session 30), reviewed; colour-test assertion added in review. UX13 opened from the review. Branch `kiro/ux-k4-compose-jump` | Kiro, Claude Code |
| 2026-11-22 | UX07 | K3 by Kiro (session 29), reviewed with no defects found. Branch `kiro/ux-k3-draft-marker` | Kiro, Claude Code |
| 2026-11-22 | UX04 | K2 by Kiro (session 28), reviewed; colour-mode escape residue fixed in review. Branch `kiro/ux-k2-live-search` | Kiro, Claude Code |
| 2026-11-22 | UX05 | K1 by Kiro (session 27), reviewed; Alt+B/F added in review. Branch `kiro/ux-k1-editing-keys` | Kiro, Claude Code |
| 2026-11-22 | UX01 UX02 UX03 UX06 | Done on `ux-review`. `go vet ./...`, `go test ./...`, `-race` on `internal/tui` and `cmd/spindle`, and `scripts/test-terminal.py` all pass; PTY checks are recorded under each result | Claude Code |
