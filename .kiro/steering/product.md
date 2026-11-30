---
inclusion: always
---

# Product

Spindle uses IRC for live chat and NNTP (Usenet) for threaded decisions that last. It fixes the biggest weakness of IRC, lost history, and stays keyboard-driven and terminal-native.

## The one story

1. A team talks in an IRC room.
2. Someone selects the messages that matter and **resurrects** them: a person writes a title and the reasons, and Spindle posts one NNTP article that keeps the source messages.
3. The thread continues: replies in the terminal or browser, or on a phone the owner chose to pair.

Everything else (images, terminal recordings, live sharing) is optional and must never weaken identity, persistence, keyboard use or the one handoff.

## Source of truth

- `docs/briefs/brief.implement.md` is the source of truth for scope, phases P0-P7, exits and evidence.
- `docs/briefs/brief.design.md` holds the stable design IDs D01-D17. Cite them; do not renumber them.
- `.kiro/specs/spindle/` turns both into requirements, design and tasks. If the spec and `docs/briefs/brief.implement.md` disagree, `docs/briefs/brief.implement.md` wins and the spec is fixed.
- `docs/implementation-status.md` records what actually works. Mockups, fixtures and prepared `.kiro` files are not proof that a feature works.

## Users

| User | Needs |
| --- | --- |
| Developer in the room | Chat fast, select sources, save a decision without leaving the keyboard |
| Teammate later | Find a decision and see exactly which messages explain it |
| Owner on the move | Continue one chosen thread on a phone, then return to the terminal |
| Viewer of a share | Watch one terminal command live, read-only, through a one-use link |

## Product rules

- A decision is human-written. Spindle never invents a summary.
- "Saved" means the NNTP server confirmed the article. Archive success and the IRC announcement are reported separately.
- Nothing leaves the workspace unless the owner chose it: no idle relay, no automatic upload, no whole-channel forwarding.
- Every failure has a visible, specific state and keeps the user's text.
- Record measured results only. A target is not a result. Never invent logs, screenshots, users, timings or Kiro usage.

## Out of scope

GUI video, WebRTC-to-braille, PAR2, libp2p, extra messenger bridges, remote control of a shared terminal, AI-written decisions.
