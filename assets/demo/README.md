# Captured terminal demo and Kiro report

[Play the screen recording](spindle-screen-recording.mp4) — **2:27**, 1920×1080, 30 fps, H.264 MP4.

[Captions](spindle-screen-recording.srt) · [Transcript](transcript.md) · [Contact sheet](contact-sheet.jpg) · [Manifest](manifest.json) · [Export verification](verification.json)

![A saved decision with its original sources and two replies](poster.jpg)

## What was captured

The actual `bin/spindle tui` process, connected to an isolated `bin/spindle demo` gateway, ran in a local xterm.js terminal served by ttyd. Chrome's screencast captured the rendered terminal at **120×36 cells / 1840×1060 pixels**. This is a recording of the live interface; the product frames were not reconstructed from test output or replaced with mockups.

The first 2:07 selects three IRC messages, writes and saves an NNTP decision, opens its sources, exports Markdown, adds a terminal reply, confirms a local simulator handoff and receives its reply. It finishes with a retained draft while the gateway is offline and the same draft after reconnection.

The final 20 seconds capture the saved [Devpost project page](https://devpost.com/software/spindle-irc-energy-usenet-memory). The author's first-person report describes using KiroCrew, agents, project context, specs and steering. It closes with feedback about Kiro's speed and the need for closer attention to context and assigned tasks. This is a screen recording of the written account, not a recording of Kiro executing those tools.

The workspace contains fictional seeded conversations. No real Telegram account or external provider was enabled for this capture. The simulator is labeled in the interface and captions; its local bearer ticket is redacted. The earlier real Telegram Desktop test is documented separately in [Telegram continuation](../../docs/telegram.md).

## Editing and evidence

The edit uses straight cuts, shorter pauses, adjusted pacing and holds on captured frames. Captions sit below the interface; the Kiro segment uses first-person language. There is no spoken narration or captured desktop audio; the MP4 includes a silent AAC track for compatibility. Terminal frame file times were retained, but the original browser timestamp list was lost when the recording connection reset. The later Devpost capture retains per-frame browser timestamps. The manifest describes these limits and records the exported file hashes.

Implementation source: master at `6672251`, including [PR #13](https://github.com/decionis/spindle/pull/13). Documentation changes do not alter the application used in the recording. The [terminal harness](../../docs/terminal-verification.md) supplies independent, repeatable checks for this journey.

The [first-person Kiro report](../../docs/kiro-development.md), [recording guide](../../docs/demo-script.md) and [submission readiness record](../../docs/submission-readiness.md#kiro-evidence-and-attribution) describe the available evidence. Actual Kiro session/version footage and a public YouTube URL remain open.
