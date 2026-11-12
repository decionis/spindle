# Media-to-ASCII and terminal-sharing pipelines

Supports D10-D11 and optional P5. The bounded image path is now implemented; see [current behavior and limits](../media.md) and [revision verification](../revision-one.md). The terminal-sharing sections below remain design material for a deliberately cut extension.

## Attachment envelope

Represent an attachment with a local asset ID, content hash, verified MIME type, byte size, pixel dimensions if relevant, filename for display, alt text, author/account, access scope, and a durable asset locator. The article contains this envelope or a readable summary. It does not contain a short-lived signed URL as the only permanent reference.

When the user opens the preview, resolve a fresh authorized HTTPS download URL. A public export may show unavailable private media while still retaining its caption and hash. Avoid automatic untrusted remote fetches in text or Markdown.

## Image pipeline

1. Explicit preview request → authorize the asset and resolve its locator.
2. Download with normal TLS validation, redirect policy, timeout, and a byte ceiling. Block unapproved local/private-network destinations in a hosted fetcher; avoid turning attachment URLs into an arbitrary network proxy.
3. Validate actual file format rather than trusting the extension. Check decoded dimensions before expensive work. Proposed initial limits: PNG/JPEG, 10 MiB input, 16 megapixels, two workers, and a two-second rendering budget. These are design defaults to tune after measurement.
4. Decode in a bounded worker, fit to the terminal viewport, and preserve aspect ratio using character-cell geometry. Cache the result by content hash, viewport, and rendering mode.
5. Display text/alt text by default; use Unicode half blocks for requested TrueColor previews, grayscale ASCII for basic or NO_COLOR sessions, and Kitty/Sixel only after positive capability support. Unsupported terminals get a readable attachment card.
6. Cancel stale work on resize, navigation, disconnect, or timeout. Failure must not freeze the chat event loop.

Go's standard image decoders are sufficient for the first PNG/JPEG path. Chafa is an optional mature renderer; invoke it with an argument array and context timeout, never a shell command assembled from filenames. Do not silently install or require it for the core app.

Animated GIF support starts as an explicitly labeled first-frame preview. Continuous animation, video-to-braille, arbitrary formats, and complex color negotiation are later work. Do not use yEnc/PAR2 unless a real binary distribution problem justifies them; they add little to a small HTTPS attachment workflow.

## Screen sharing: read-only terminal content

The first useful screen-share is a terminal recording attached to a decision: “Here is the failed migration that informed this choice.” Asciinema records terminal output and supports playback/streaming. A local recording is the lowest-risk proof before running a shared live service.

Pipeline: explicit Start sharing → selected terminal session → bounded output/timestamp events → secret-conscious capture UX → isolated terminal parser → safe read-only view → optional recording envelope attached to the decision.

Do not send keyboard input to the publisher. Do not stream the whole desktop. Display a persistent sharing indicator, audience/scope, elapsed time, and Stop control. Suggested initial limits are one publisher, five viewers, a five-minute session, and a thirty-minute viewer grant; tune these as capacity targets, not measured capabilities.

Use an isolated emulator or vetted renderer that interprets recording control sequences as data. Never write arbitrary captured escape sequences directly to the host terminal. In particular, do not pass through clipboard, hyperlink, title, image, or other terminal-control operations without an explicit allowlist. Simple removal of ESC bytes is not a correct fidelity-preserving terminal emulator.

Honor backpressure. Batch small output events, cap queued bytes, shed stale frames when necessary, and close revoked or expired viewer sessions. A reconnect resumes from a documented cursor or starts a fresh view; never pretend it replayed missing history.

## Practical staged setup

For local design validation, record only a synthetic, sanitized demo shell using the installed asciinema version's recording command. Inspect the file and replay it privately before attaching it. Consult the installed CLI help rather than relying on old command flags. Do not upload or publish a recording as part of a build script.

For live sharing, choose a private authenticated asciinema-compatible service or implement a small read-only event transport. Confirm its viewer authorization and retention behavior. A tmate alternative would require an explicitly read-only viewer path and an additional SSH boundary; do not distribute a write-access token as a viewer link.

Full GUI screen sharing through WebRTC decoded into braille is outside the competition-critical path. It is expensive in bandwidth and CPU, often worse for reading code, and does not strengthen the chat-to-decision proof as much as a short terminal example.

## UI behavior and validation

Attachment controls: Preview / Alt text / Open authorized original; filename and byte size; explicit loading/cancel/error; visible first-frame or read-only labels. Keyboard focus returns to the source message after closing a preview. Respect reduced motion and never autoplay a recording.

Test oversized bytes and pixels, incorrect MIME labels, malicious filenames, redirect loops, rendering timeouts, interrupted downloads, NO_COLOR, unsupported glyphs, terminal resize, dangerous control sequences, viewer revocation, stop propagation, and slow-reader backpressure. The plain-text decision must remain useful when the media server is unavailable.

References: [asciinema CLI](https://docs.asciinema.org/manual/cli/), [asciinema architecture](https://docs.asciinema.org/how-it-works/), and [Chafa](https://hpjansson.org/chafa/). Exact command flags and hosting settings belong to P5 validation.
