# Working terminal captures

These images come from the actual compiled Spindle binary in the isolated PTY journey, using fictional IRC/NNTP data. They were captured on macOS arm64 on 12 November 2026 from the terminal implementation in [PR #13](https://github.com/decionis/spindle/pull/13).

| Asset | Caption |
| --- | --- |
| [terminal-120x36.png](terminal-120x36.png) | Three selected IRC sources beside a saved decision and two replies in the 120×36 workspace. |
| [terminal-compose-80x24.png](terminal-compose-80x24.png) | Selected source context remains visible above the decision editor at 80×24. |
| [terminal-journey.json](terminal-journey.json) | Passing journey report: three sources, one decision and two replies, with editing, export, handoff and restart checks. |

The harness interprets terminal escape sequences through pyte and renders the resulting cells with Pillow. These are terminal-output captures, not native Terminal.app screenshots. The images contain no real account identifiers, bot tokens or personal chat transcripts. The phone reply shown is explicitly from the local simulator.

Reproduce with the commands in [terminal verification](../../docs/terminal-verification.md). Intermediate text and ANSI captures remain under ignored `work/terminal-demo/`. The [submission cover](../submission/README.md) is separate concept artwork.

## Revision 1 captures

Captured on 12 November 2026 while verifying the [revision 1 implementation](../../docs/revision-one.md). The terminal images use the same compiled-binary PTY harness; the mobile image is a screenshot from the automated browser journey at 390 px. The image attachment is a generated color-grid test fixture, and all conversations are fictional. These captures do not establish a physical-phone or developer-study result.

| Asset | Caption |
| --- | --- |
| [revision1-terminal-120x36.png](revision1-terminal-120x36.png) | Live IRC context beside a saved decision with an image and two threaded replies. This capture also appears on the landing page. |
| [revision1-media-80x24.png](revision1-media-80x24.png) | Explicit ASCII image preview at 80×24 with NO_COLOR, caption, scope and keyboard controls. |
| [revision1-media-120x36.png](revision1-media-120x36.png) | TrueColor half-block preview at 120×36 when the terminal advertises support. |
| [revision1-mobile-thread.png](revision1-mobile-thread.png) | Dedicated selected-thread view at 390 px, with a retained reply draft and a return-to-decisions control. |
| [revision1-terminal-journey.json](revision1-terminal-journey.json) | Passing PTY report, including image upload, both preview modes, resize cancellation and a verified private original download. |

The earlier PR #13 captures and screen recording retain their original provenance. The revision captures have not been uploaded to Devpost.
