# Terminal and browser verification

The terminal journey runs the actual compiled Bubble Tea application in a pseudoterminal with a fictional isolated IRC/NNTP gateway. This checks the D07 keyboard/layout contract and D13/D14 recovery/accessibility states in `brief.design.md`.

## Run it interactively

```sh
go build -o bin/spindle ./cmd/spindle
bin/spindle demo --tui --addr 127.0.0.1:0 --data work/terminal-demo-live
```

Use a 120×36 terminal for room navigation, live messages and decisions together. Resize to 80×24 for the single active pane and visible Tab switch. Prefix the command with `NO_COLOR=1 SPINDLE_ASCII=1` for a plain fallback.

1. Move with j/k or arrows; use Space to select two sources.
2. Press r, write a title, then the decision. Enter saves each step.
3. Press a to reply immediately to the saved decision.
4. Press h for a scoped handoff. In the local demo, p lets you exercise its explicitly labeled phone simulator from the terminal.
5. Press s and PageUp/PageDown to inspect source context; e opens the export notice; / searches decisions and replies.
6. Compose with c, type ordinary letters such as `crha/`, then Esc. Exit with Ctrl+C and restart against the same workspace to restore the draft.

For a gateway that stays running while the terminal closes:

```sh
bin/spindle demo --addr 127.0.0.1:7331 --data work/terminal-demo-live
# In another terminal:
bin/spindle tui --url http://127.0.0.1:7331
```

## Repeatable automated run

```sh
go build -o bin/spindle ./cmd/spindle
python3 -m venv work/terminal-test-env
work/terminal-test-env/bin/python -m pip install -r scripts/terminal-requirements.txt
work/terminal-test-env/bin/python scripts/test-terminal.py
```

Python 3.12+ is supported by CI. The harness interprets escape sequences through pyte and draws the resulting cells with Pillow; it never replays captured escapes to the host terminal. Captures show real terminal output rendered from those cells, rather than a native Terminal.app screenshot or a design mockup.

| Design requirement | Actual automated observation |
| --- | --- |
| 80×24 fallback | One pane, visible focus switch, ASCII and no color escapes |
| 120×36 workspace | Room navigation, live messages and decision pane together |
| Resize | The same running process receives a real terminal-size change |
| Ordinary input | `crha/` remains text while composing |
| Retained draft | Esc, process exit, restart, restore and one acknowledged chat |
| Decision continuity | Two selected sources, save, immediate reply, simulator reply on the same root |
| Reading | Source scrolling, export notice and search |
| Disconnect | Gateway stop/restart preserves unsent text |
| Exit | Ctrl+C terminates the TUI cleanly |

Generated files are ignored under `work/terminal-demo/`: `terminal-80x24.png`, `terminal-120x36.png`, `terminal-resized-120x36-ascii.png`, matching text/ANSI captures and `report.json`. The completed run verifies one root and two replies through the gateway API. Failure captures are uploaded by CI.

Observed on macOS arm64, 12 November 2026: the complete PTY journey passed, including one root and two replies. The Go race suite, vet, headless demo and independent Ergo/INN2 interoperability also passed. The final 14-browser run passed in 27.6 seconds using installed Chrome. A prior run hit a 30-second timeout under local machine load; the successful local rerun used `--timeout=60000`. CI retains the default 30-second browser-test timeout.

## Browser and live-provider evidence

The browser suite covers 14 journeys, including first use, retained drafts, ambiguous acknowledgements, per-thread replies, offline recovery, hosted HTTPS owner/device sessions, archive pagination, orphan reconciliation and mobile layouts. Axe audits check the workspace, decision composer, 390 px decision view, phone view and Telegram confirmation dialog against WCAG 2 A/AA and 2.1 A/AA rules.

Telegram UI automation uses a fake provider response for uncertain delivery and explicit duplicate acceptance. The separate real Telegram Desktop → NNTP → IRC test is documented in [Telegram continuation](telegram.md). A physical phone, manual screen-reader assessment and consenting-user study remain separate evidence requirements; the automated tests do not claim those results.
