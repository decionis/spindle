# Terminal and browser verification

The terminal implementation is checked against [brief.design.pdf](briefs/brief.design.pdf), especially D07 on page 8 and D12–D14 on pages 14–16. The same requirements are searchable in [brief.design.md](briefs/brief.design.md). Actual terminal captures are compared with the PDF’s room rail, live conversation, decision pane, palette and compose contract.

## Run it interactively

```sh
go build -o bin/spindle ./cmd/spindle
bin/spindle demo --tui --addr 127.0.0.1:0 --data work/terminal-demo-live
```

Use 120×36 cells for room navigation, live messages and decisions together. Resize to 80×24 for the single active pane and visible Tab switch. Prefix the command with `NO_COLOR=1 SPINDLE_ASCII=1` for a plain fallback. Smaller terminals display a resize prompt and retain the draft.

1. Press Home to start at the first message. Move with j/k or arrows and use Space to select up to 12 sources. Unread items show `[new]`. Selected messages show `[x]`; sources already attached to a saved decision show `[saved]`.
2. Press r and write a title, then Enter to write what was decided and why. Tab switches between the two fields. The selected source preview stays above the editor, including after resizing; PageUp/PageDown scrolls it. Enter saves the decision.
3. Press a to reply to the selected decision. Its target stays visible and pinned while the reply is written or sent.
4. Press h to review the named destination and scope. Enter creates the phone link; Esc cancels. In the local demo, p opens the explicitly labeled phone simulator. The complete link is readable; x ends its handoff.
5. Press s to read the original conversation and PageUp/PageDown to scroll. Press e to save Markdown with the decision, sources and replies. The screen displays the file path. Press Esc to return, then / to search titles, decisions and replies.
6. Press c to chat. Ordinary letters such as `crha/` remain text; arrows, Home, End, Backspace and Delete edit at the cursor. Ctrl+J inserts a newline, as does Shift+Enter when supported by the terminal. Enter sends each non-empty line. Esc keeps the draft; Ctrl+X discards it. Ctrl+C exits and flushes the draft to disk.

While writing a decision or reply, Ctrl+O attaches a local image with alt text; Ctrl+K removes the last image. On a saved thread, m opens attachment cards, Enter previews, and o saves the verified original. NO_COLOR uses ASCII; a supported TrueColor session uses half blocks. Resize and Esc cancel stale image work. [Image behavior and limits](media.md).

End returns to the latest live message and clears unread state. Reading older messages or switching panes preserves the unread count and focused source. A request in progress keeps its draft visible; Esc keeps it while the request completes. An unconfirmed or partially acknowledged send permits only an unchanged retry until its receipt is resolved.

For a gateway that stays running while the terminal closes:

```sh
bin/spindle demo --addr 127.0.0.1:7331 --data work/terminal-demo-live
# In another terminal:
bin/spindle tui --url http://127.0.0.1:7331
```

`--drafts /private/path/drafts.json` chooses an explicit draft location. Drafts contain both decision fields, source snapshots, reply targets and retry IDs, scoped to the workspace/gateway. Exports are saved atomically with mode 0600 under `exports/` beside the draft file. See [client recovery](client-recovery.md) for storage and retry behavior.

## Repeatable automated run

```sh
go test -race ./...
go vet ./...
go build -o bin/spindle ./cmd/spindle
python3 -m venv work/terminal-test-env
work/terminal-test-env/bin/python -m pip install -r scripts/terminal-requirements.txt
work/terminal-test-env/bin/python scripts/test-terminal.py
```

The Python 3.12+ harness runs the actual binary in a pseudoterminal against an isolated fictional IRC/NNTP workspace. It interprets captured escapes with pyte, including the scrolling-region commands Bubble Tea uses, then draws the resulting cells and colors with Pillow. These are real terminal output captures, not native Terminal.app screenshots. Captured escapes are never replayed on the host terminal.

| PDF contract | Verification |
| --- | --- |
| D07: 80×24 and 120×36 | Single-pane switch, three-pane workspace, real process resize and bounded Go views |
| D07/D12: focus and palette | Text focus, `[x]`, unread and `[saved]` cues; shared ink/bone/green/violet roles; ASCII/NO_COLOR captures |
| D13: selected context | Three-source preview remains visible while writing, including when opened from the decision pane |
| D13: editing | Cursor insertion, Unicode grapheme deletion/movement, explicit multiline chat, title/body Tab navigation and inline validation |
| D13: delivery | Pending draft stays visible while the isolated gateway is paused; a failed multiline send reuses each line’s receipt on retry |
| D13: handoff | Review and Esc create no handoff; Enter creates only the named scope; replies remain on the same decision; revocation retains an open draft |
| D13: reading/export | Source scrolling, search and an actual 0600 Markdown file containing the decision, context and two replies |
| D14: durability | Draft/process restart, selected-source eviction/restart, failed/truncated receipt, stale snapshot after save/reply and gateway stop/restart |
| D14: honest state | Queued is not saved until the article is confirmed; uncertain, missing-original and delayed-announcement states remain distinct |
| D10: images | Upload with alt text, metadata in NNTP, bounded ASCII/TrueColor preview, resize cancellation and verified private original download |
| Exit | Ctrl+C terminates the process cleanly and flushes the final draft |

The expanded revision-one macOS arm64 run on 12 November 2026 passed with one decision, three sources and two replies. The full Go race suite and vet also passed. The captures were visually inspected against the PDF, including narrow composition, a pending save and the disconnected draft.

Generated files are ignored under `work/terminal-demo/`:

- `terminal-120x36.png` and `terminal-80x24.png`: reading layouts.
- `terminal-compose-120x36.png` and `terminal-compose-80x24-color.png`: selected context and the editor.
- `terminal-compose-80x24.png`, `terminal-compose-120x36-ascii.png`, `terminal-pending-120x36-ascii.png` and `terminal-resized-120x36-ascii.png`: plain fallback, resize and pending delivery.
- `terminal-sources-120x36.png`, `terminal-export-120x36.png` and `terminal-offline-120x36.png`: reading and recovery.
- `terminal-media-80x24-ascii.png` and `terminal-media-120x36-color.png`: actual bounded image previews.
- Matching text/ANSI captures and `report.json`: repeatable evidence. CI retains journey artifacts for seven days on every run.

## Browser and live-provider evidence

The browser suite covers 17 journeys, including first use, retained drafts, ambiguous acknowledgements, per-thread replies, offline recovery, hosted HTTPS owner/device sessions, archive pagination, orphan reconciliation and mobile layouts, attachment lifecycle, pairing expiry and selected-thread navigation. Axe audits cover the workspace, decision composer, 390 px decision view, phone view and Telegram confirmation. CI runs the browser, terminal, Go race/vet and independent Ergo/INN2 checks on each PR.

The separate real Telegram Desktop → NNTP → IRC observation is documented in [Telegram continuation](telegram.md). A physical phone, manual screen-reader assessment and consenting-user study remain separate evidence requirements; these automated tests do not claim those results.
