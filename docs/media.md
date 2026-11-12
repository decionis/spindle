# Images in decisions and replies

Images are optional context. A decision, its original conversation and its replies remain readable when an image is unavailable.

## Use it

In the terminal, press **Ctrl+O** while writing a decision or reply. Enter a local PNG, JPEG or GIF path, then alt text. Tab changes the field; Enter adds the image; Esc cancels while retaining the written draft. Ctrl+K removes the last image from that draft. Saving the decision or reply commits its attachment references with the original operation ID.

Press **m** on a saved thread to inspect its attachments. j/k selects an image; Enter requests a preview; o downloads and verifies its original into the private `exports/media/` directory beside the terminal drafts. Esc returns to the thread. Image work is cancelled on resize, navigation, disconnect or timeout. The chat event loop stays responsive.

In the browser, choose **Attach image** in a decision or reply composer. Each saved card contains its filename, caption, type, size, dimensions, scope and hash. **Preview image** loads a still image only when requested. Cancel closes it and restores focus. The phone view can read attachments only from its selected thread, including that thread's replies; revoking the handoff also removes access to its media.

GIF previews show the first frame. Browser previews are re-encoded PNGs, without animation or embedded source metadata. Original downloads retain the original image bytes and use an attachment disposition.

A local file can also be previewed without a workspace:

```sh
bin/spindle ascii --plain --width 60 --height 20 diagram.png
bin/spindle ascii --renderer chafa --width 60 --height 20 diagram.png
```

The built-in renderer needs no external binary. Chafa is an optional explicit CLI choice; it must already be installed. It receives bounded image bytes through stdin and a fixed argument array, uses ASCII symbols, and shares the two-second deadline. Spindle does not install it. Kitty/Sixel output remains disabled without verified native terminal capability; the supported fallback is ASCII or TrueColor half blocks. `NO_COLOR=1`, `SPINDLE_ASCII=1` and basic terminals use ASCII; the TUI uses TrueColor only when `COLORTERM` advertises it.

## Limits and storage

| Boundary | Enforced behavior |
| --- | --- |
| Formats | Verified PNG/JPEG/GIF contents; extension and declared MIME alone are insufficient |
| Input | 10 MiB, 16 megapixels, at most 10 images per article |
| Work | Two image workers per gateway; a two-second job deadline including transfer/decode/render |
| Cancellation | Timed-out decoding retains its worker until it exits, preventing accumulating background work |
| Terminal viewport | At most 160 columns × 100 rows, fitted to the available cells with aspect ratio preserved |
| Browser viewport | Re-encoded still PNG, at most 1280 × 960 pixels |
| Render cache | At most 16 results and 8 MiB, keyed by verified metadata/content hash, viewport and mode |
| Files | Workspace-specific directory beside the SQLite store (`<store>.assets/`); directory 0700, assets and metadata 0600 |
| Retention | No automatic image garbage collection yet; retain the asset directory with the workspace backup |

NNTP carries repeated folded `X-Spindle-Attachment` headers. Each contains base64-encoded UTF-8 JSON with `asset_id`, SHA-256 `hash`, verified `mime_type`, `bytes`, `width`, `height`, `filename`, `alt_text`, `author_id`, `scope` and a stable `locator`. Images stay outside NNTP. Invalid imported attachment metadata produces a warning while retaining the article text. The complete serialized article still has the 64 KiB limit.

Local imports use a workspace-scoped `spindle://` locator. Hosted imports use a stable HTTPS owner endpoint, without a bearer credential or expiring signed URL in the article. The gateway resolves locally owned assets after checking the article/session scope; a device uses a separate handoff endpoint. Outbox hashes and archive verification include attachment metadata, so an unchanged retry retains the same references and changed attachments conflict.

When importing an external article, only explicitly previewed **public HTTPS** references can be fetched remotely. Private references from another workspace stay unavailable. The fetcher uses normal TLS validation, HTTPS port 443, no environment proxy, at most three same-origin redirects, and public DNS answers pinned to the validated IP for the connection. Loopback, private, link-local, multicast, reserved and transition-network destinations are rejected. Every fetched original must match its recorded size, SHA-256, format and dimensions.

Markdown export retains the caption, dimensions, scope and hash. It omits private locators and does not embed a remote image that a Markdown viewer might fetch automatically.

See [revision verification](revision-one.md), [terminal walkthrough](terminal-verification.md), and the original [D10/D11 design](design/media-and-sharing.md). Live terminal sharing remains cut from this release.
