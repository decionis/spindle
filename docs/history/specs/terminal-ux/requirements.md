# Terminal UX requirements

Source: [brief.ux-review.md](../../../briefs/brief.ux-review.md), a review of the real `spindle tui` running in a pseudo-terminal (PTY), made on 22 November 2026. Progress is tracked in [works.ux-review.md](../../../briefs/works.ux-review.md). Requirement IDs U01–U12 match the finding IDs UX01–UX12.

U01, U02, U03 and U06 (P1) are being done by Claude Code on branch `ux-review`. The other requirements are for Kiro and start only after the P1 work is committed (see tasks.md).

## P1 — Claude Code

- U01: A draft must never be frozen when the send never reached the gateway. While the TUI knows the workspace is offline, Enter must keep the draft editable and say it will send after reconnecting. Pressing Enter while offline does not send.
- U02: `spindle demo --tui` and `spindle tui --url` for the same gateway must read and write the same draft file. Drafts already saved by either one must still load.
- U03: Messages this client posted, and the gateway's echoes of its own decisions and replies, must not count as unread.
- U06: A one-off status message must not stay on screen into an unrelated view. Pressing Esc when nothing is selected or filtered must say nothing. Before the gateway has ever answered, the header and the empty room must not claim there is a past conversation or invite the user to chat.

## P2 — Kiro

- U04: Search filters the decisions on every keystroke and shows the match position and count, e.g. `Search: canary · 1 of 3`. Esc in the search box restores the filter that was active before. Reopening `/` lets the user replace the old query quickly. The search box is never labelled as a draft.
- U05: The editor supports Ctrl+W and Alt+Backspace (delete the previous word), Ctrl+U (delete to the start of the line), Ctrl+A and Ctrl+E (start and end of the line), and moving one word left or right. All of them respect grapheme boundaries, and none can change a frozen draft.
- U07: When the user keeps a draft, Spindle names the key that reopens it. While the editor is closed, the screen shows which drafts are kept.
- U08: Opening the chat box scrolls to the latest message without clearing the selection. At 80×24, the latest message is fully visible above the editor.

## P3 — Kiro

- U09: Each action has one name in the footer, the help screen and the README. Every key the TUI handles is listed in the help screen. `?` and `q` close the help screen. Help rows line up.
- U10: The Sources view shows no raw archive delimiter, and its times are in the same local format as the live room.
- U11: The header doesn't show the terminal size. The thread's key hints sit at the bottom of the pane. Checkboxes appear only while selecting. In ASCII mode no separator is doubled. `e` with no decision explains why. Overlay footers offer scrolling only when the content doesn't fit.
- U12: `--help` exits 0 with no error line. An unknown command prints the error first and exits 2. The usage columns line up.

## Found during review

- U13: The live pane fills its real height. It never cuts the last wrapped line of a message while blank rows remain below it, at 80×24 and 120×36, with the editor open or closed. Found in the K4 review; see UX13 in works.ux-review.md.
