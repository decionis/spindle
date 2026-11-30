# Working terminal captures

These images come from the actual compiled Spindle binary in the isolated PTY journey (`scripts/test-terminal.py`), using fictional IRC/NNTP data. The terminal images were **replaced on 23 November 2026**. They were captured on macOS arm64 from commit `e4a06da`, which includes all of the terminal UX fixes in [works.ux-review.md](../../docs/briefs/works.ux-review.md) and the capitalised "Spindle" wordmark. The 12 November captures from [PR #13](https://github.com/decionis/spindle/pull/13) and revision 1 are still in git history, for example at commit `f8c81c7`.

| Asset | Caption |
| --- | --- |
| [terminal-120x36.png](terminal-120x36.png) | Three selected IRC sources beside a saved decision with an image and two replies in the 120×36 workspace. |
| [terminal-compose-80x24.png](terminal-compose-80x24.png) | Selected source context stays visible above the decision editor at 80×24, in the ASCII and NO_COLOR fallback. |
| [terminal-journey.json](terminal-journey.json) | Passing journey report: three sources, one decision and two replies, with checks for editing, export, handoff, restart, images and recordings. |

The harness interprets terminal escape sequences through pyte and renders the resulting cells with Pillow. These are terminal-output captures, not native Terminal.app screenshots. The images contain no real account identifiers, bot tokens or personal chat transcripts. The phone reply shown comes from the local simulator.

Reproduce with the commands in [terminal verification](../../docs/terminal-verification.md). The intermediate text and ANSI captures stay in the ignored `work/terminal-demo/` folder. The [submission cover](../submission/README.md) is separate concept artwork.

## Revision 1 captures

The revision 1 file names are kept so existing links still work. Their contents were replaced on 23 November 2026 with captures from the same harness and commit as above. The 120×36 workspace now shows the decision's image and threaded replies, so `revision1-terminal-120x36.png` is the same capture as `terminal-120x36.png`. The image attachment is a generated colour-grid test fixture, and all conversations are fictional. These captures do not establish a physical-phone or developer-study result.

| Asset | Caption |
| --- | --- |
| [revision1-terminal-120x36.png](revision1-terminal-120x36.png) | Live IRC context beside a saved decision with an image and two threaded replies. The same image is on the landing page (`internal/web/static/terminal-120x36.png`). |
| [revision1-media-80x24.png](revision1-media-80x24.png) | Explicit ASCII image preview at 80×24 with NO_COLOR, caption, scope and keyboard controls. |
| [revision1-media-120x36.png](revision1-media-120x36.png) | TrueColor half-block preview at 120×36 when the terminal advertises support. |
| [revision1-mobile-thread.png](revision1-mobile-thread.png) | Dedicated selected-thread view at 390 px, with a retained reply draft and a return-to-decisions control. **Not replaced:** this is a browser screenshot from the automated browser journey, captured on 12 November 2026, and the terminal changes do not affect it. |
| [revision1-terminal-journey.json](revision1-terminal-journey.json) | Passing PTY report from the 23 November run, the same report as `terminal-journey.json`. |

The 30 November submission film follows a new decision through the live terminal, browser and archive. [Watch the narrated screen recording](../demo/README.md)
