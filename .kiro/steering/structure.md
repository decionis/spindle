---
inclusion: always
---

# Structure

## Documents

| Path | Holds |
| --- | --- |
| `docs/briefs/brief.implement.md` | Source of truth: phases P0-P7, exits, evidence, traceability |
| `docs/briefs/brief.concept.md`, `docs/briefs/brief.design.md` / `.pdf` | Concept and stable design IDs D01-D17 |
| `.kiro/specs/spindle/` | The application spec: `requirements.md`, `design.md`, `tasks.md` |
| `.kiro/steering/` | Rules Kiro reads on every task (this folder) |
| `docs/implementation-status.md` | What actually works, with measurements |
| `docs/evidence/kiro-run.md` | One record per Kiro session |
| `docs/history/specs/` | Earlier specs, kept for the evidence that links to them. Read-only |
| `assets/brand`, `assets/design` | Tokens and identity; mockups and diagrams |

## Code

| Path | Layer | Rule |
| --- | --- | --- |
| `cmd/spindle` | CLI entry, flags, demo wiring | No protocol or storage logic of its own |
| `internal/domain` | Portable model: messages, articles, threads, decisions | No UI, network or SQL imports |
| `internal/wire` | IRC and NNTP adapters | No UI imports |
| `internal/store` | SQLite outbox, cache, migrations | Only package that writes SQL |
| `internal/workspace` | The gateway core: state, outbox, retries, handoffs, retention | Talks to adapters through interfaces |
| `internal/access` | Owner session, device links, viewer links | |
| `internal/client` | CLI/TUI authentication to a verified gateway origin | |
| `internal/web` | HTTP API, SSE, embedded static files | |
| `internal/tui` | Bubble Tea terminal UI | Talks to the gateway over HTTP only; may import `workspace` types (`Snapshot`), never call it |
| `internal/telegram` | Telegram Bot API bridge | |
| `internal/media` | Bounded image preview and storage | |
| `internal/termshare/*` | `cast`, `screen`, `record`, `scan`, `play`, `hub`, `reason` | No raw captured byte reaches a viewer |
| `internal/lab` | Loopback-only IRC and NNTP fixtures and sample data | Never used in hosted mode |
| `internal/measure` | Performance measurements | |
| `integration_tests/` | Go journeys, interop, browser (Playwright) specs | |
| `deploy/judge`, `deploy/azure` | Hosted stack and Azure infrastructure | |
| `scripts/` | Install, demo, PTY journey, interop, install-time measurement | |
| `.github/workflows/` | `test`, `secrets`, `packaging`, `release`, `deploy` | |

## Ownership

- One tool owns a file area at a time. The task file names the area; stay inside it.
- Preserve edits you did not make. Never reformat or rewrite unrelated files.
- Keep domain, wire adapters, persistence, bridge, presentation and fixtures separate.
