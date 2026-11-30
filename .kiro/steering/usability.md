---
inclusion: fileMatch
fileMatchPattern: "{internal/tui/**,internal/web/static/**,cmd/spindle/**,integration_tests/browser/**,README.md,docs/install.md}"
---

# Usability and accessibility

Design sources: `docs/briefs/brief.design.md` D07, D08, D08A, D12, D13, D14; tokens in `assets/brand/tokens.css`; mockups in `assets/design/ui-*.svg`.

## Terminal UI

- The core task (chat, select, resurrect, save, reply, export) works by keyboard only.
- Readable at 80×24 and 120×36. Below the wide layout, one pane at a time; Tab switches.
- `NO_COLOR=1` and `SPINDLE_ASCII=1` give a plain, ASCII-only screen with the same meaning.
- Two modes: navigation keys work only while no editor is open; while typing, letters type.
- Every action has one name, used the same way in the footer, the `?` guide and the README.
- Every key the TUI handles is in the `?` guide. `?`, `q` and Esc close it.
- Status is never colour alone: selected, unread, saved, offline and failed all have a text cue.
- Esc keeps a draft and names the key that reopens it. Ctrl+X discards it. Drafts survive restart.
- No terminal size, debug text or raw protocol delimiters in the normal view.

## Browser

- Semantic HTML: landmarks, headings, `<form>`, `<button>`, `<dialog>`. One `aria-live="polite"` region per view for status.
- No horizontal overflow at 390, 768, 1280 and 1440 px.
- Primary touch targets are at least 44×44 px.
- Focus moves into a dialog when it opens and returns to the control that opened it when it closes.
- Unsent text survives a reload in the same tab and a reconnect.
- Protocol details (Message-IDs, References, server IDs) sit behind an optional disclosure.
- axe reports no violations on any view.

## States

Every view designs these states: loading, empty, offline, failed, saved, retry. Each one says what happened and what the user can do next, and keeps the user's text.

## Words

- Short, plain sentences. Name the thing the user sees ("decision", "sources", "reply"), not the protocol.
- "Saved" only after the archive confirmed it.
- An error names the part that failed, the cause and the setting or command to fix it.
- CLI: `--help` exits 0; an unknown command prints the error first and exits 2; `spindle` commands that need a terminal say so and point to `spindle demo --open`.
