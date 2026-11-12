# Captured terminal demo

[Play the screen recording](spindle-screen-recording.mp4) — **2:07**, 1920×1080, 30 fps, H.264 MP4.

[Captions](spindle-screen-recording.srt) · [Transcript](transcript.md) · [Contact sheet](contact-sheet.jpg) · [Manifest](manifest.json) · [Export verification](verification.json)

![A saved decision with its original sources and two replies](poster.jpg)

## What was captured

The actual `bin/spindle tui` process, connected to an isolated `bin/spindle demo` gateway, ran in a local xterm.js terminal served by ttyd. Chrome's screencast captured the rendered terminal at **120×36 cells / 1840×1060 pixels**. This is a recording of the live interface; the product frames were not reconstructed from test output or replaced with mockups.

The sequence selects three IRC messages, writes and saves an NNTP decision, opens its sources, exports Markdown, adds a terminal reply, confirms a local simulator handoff and receives its reply. The final sequence shows a retained draft while the gateway is offline and the same draft after reconnection.

The workspace contains fictional seeded conversations. No real Telegram account or external provider was enabled for this capture. The simulator is labeled in the interface and captions; its local bearer ticket is redacted. The earlier real Telegram Desktop test is documented separately in [Telegram continuation](../../docs/telegram.md).

## Editing and evidence

The edit uses straight cuts, shorter pauses, adjusted pacing and holds on captured frames. Captions sit below the interface. There is no spoken narration or captured desktop audio; the MP4 includes a silent AAC track for compatibility. Frame file times were retained; the original browser timestamp list was lost when the recording connection reset. The manifest describes these limits and records the exported file hashes.

Implementation source: master at `6672251`, including [PR #13](https://github.com/decionis/spindle/pull/13). Documentation changes do not alter the application used in the recording. The [terminal harness](../../docs/terminal-verification.md) supplies independent, repeatable checks for this journey.

This product recording does not depict a Kiro session. The [recorded Kiro contributions](../../docs/kiro-development.md) and [competition cut plan](../../docs/demo-script.md) identify the additional evidence to add. A public YouTube URL is still needed for the competition form.
