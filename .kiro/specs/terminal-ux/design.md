# Terminal UX design

Follow the tech steering file. All the changes below are in presentation code (`internal/tui`, `cmd/spindle`). Don't change the gateway API, the archive format or the retry identities. Domain, wire and persistence packages stay unchanged unless a task says otherwise.

## Rules every task keeps

- **Retry safety comes first.** A draft that *may* have reached the gateway keeps its request ID and stays frozen (R-series retry rules, `docs/client-recovery.md`). Only an error that proves the request was never sent may unfreeze it.
- **Every key is in three places.** A key the TUI handles is listed in the help screen (`view.go`, `overlay == "help"`), in the README key table, and in the footer when it's relevant to what's on screen.
- **Same text with colours turned off.** `NO_COLOR=1` and `SPINDLE_ASCII=1` show the same information as colour mode, using text cues instead of colour. Highlighting (U04) needs a text fallback.
- **80×24 is the floor.** The editor and its hints must stay visible at 80×24. `View()` already reserves the editor and footer rows first; keep it that way.
- **Tests go through the model.** Use the existing pattern in `internal/tui/*_test.go`: build a `model`, send it `tea.KeyPressMsg` and `stateMsg` values, and check the fields and `View()`. If a task changes the journey, add a step to `scripts/test-terminal.py`.

## Notes per area

| Area | Where | Approach |
|---|---|---|
| U04 search | `editor.go` `editKey`, `submitInput`; `view.go` `memory` | Apply `m.filter = buffer` on each key while `mode == "search"`. Remember the previous filter when `/` opens so Esc can restore it. Add the count to the pane's `meta` line. For highlighting, wrap matches with the `living` colour; with `NO_COLOR`, mark them with `[` `]`. |
| U05 editing keys | `editor.go` | Find word edges with `uniseg` grapheme clusters, treating Unicode spaces as separators. Ctrl+K stays "remove last attachment"; say so in help. |
| U07 draft marker | `view.go` `footerRows` or the rail | Read the keys of `m.drafts`. Label `chat`, `decision`, `reply:<id>` (show the decision's title), `phone:<ticket>`. |
| U08 compose jump | `navigation.go` case `c` | Set `liveFollow = true` and `liveOffset = 0`, and point the cursor at the last message. Keep `selected`. |
| U09 help | `view.go` | Build the help rows from a `[]struct{keys, action string}` table padded to the widest key, so rows can't drift out of line. |
| U10 sources | `view.go` `memory` | Remove everything up to the end of the first line after `--- Context from `. Parse `[hh:mm:ss UTC]` and show it as local `15:04`. |
| U12 CLI | `cmd/spindle/main.go` | Handle `flag.ErrHelp` (exit 0). Use `text/tabwriter` for the usage text. Unknown command → stderr, exit 2. |
