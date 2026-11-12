# Working terminal captures

These images come from the actual compiled Spindle binary in the isolated PTY journey, using fictional IRC/NNTP data. They were captured on macOS arm64 on 12 November 2026 from the terminal implementation in [PR #13](https://github.com/decionis/spindle/pull/13).

| Asset | Caption |
| --- | --- |
| [terminal-120x36.png](terminal-120x36.png) | Three selected IRC sources beside a saved decision and two replies in the 120×36 workspace. |
| [terminal-compose-80x24.png](terminal-compose-80x24.png) | Selected source context remains visible above the decision editor at 80×24. |
| [terminal-journey.json](terminal-journey.json) | Passing journey report: three sources, one decision and two replies, with editing, export, handoff and restart checks. |

The harness interprets terminal escape sequences through pyte and renders the resulting cells with Pillow. These are terminal-output captures, not native Terminal.app screenshots. The images contain no real account identifiers, bot tokens or personal chat transcripts. The phone reply shown is explicitly from the local simulator.

Reproduce with the commands in [terminal verification](../../docs/terminal-verification.md). Intermediate text and ANSI captures remain under ignored `work/terminal-demo/`. The [submission cover](../submission/README.md) is separate concept artwork.
