# Spindle screen recording and competition cut

The [captured terminal demo](../assets/demo/spindle-screen-recording.mp4) is **2 minutes 7 seconds**: a screen recording of the actual Bubble Tea application in a local xterm.js terminal, with captions. It shows source selection, a decision, its original context, Markdown export, two replies and a draft retained through a gateway restart. The phone segment is explicitly the local simulator. [Recording notes, transcript and verification](../assets/demo/README.md).

The recording contains no Kiro session or physical-phone footage. A competition cut can add available Kiro session/version evidence before the public YouTube upload. Target length for that cut: **2 minutes 40 seconds**.

## Prepare

Build with `go build -o bin/spindle ./cmd/spindle`. Rehearse the isolated journey with `bash scripts/demo.sh --headless` and the [terminal harness](terminal-verification.md). Use fictional conversation data and a 120×36 terminal.

For recording, start `bin/spindle demo --addr 127.0.0.1:7331 --data work/recording-demo`, then attach `bin/spindle tui --url http://127.0.0.1:7331`. Keeping the gateway in a separate terminal lets the recording show a restart without closing the client.

## Shot list

| Time | Screen and action | Narration point |
| --- | --- | --- |
| 0:00–0:15 | Open on the actual live deploy discussion | “We decided how retries should work. The next developer needs the reasoning behind it.” |
| 0:15–0:45 | Home, select three sources, r, title, Enter, decision. Briefly switch title/body with Tab | The developer writes the conclusion while its sources remain visible. |
| 0:45–1:10 | Save; show the article and s for original context; e for the Markdown export | The decision has an independent NNTP identity, original context and a readable export. |
| 1:10–1:40 | Show one selected-thread continuation, then its reply in the terminal | A paired Telegram reply returns to this decision. If recording the local phone simulator instead, name it explicitly. |
| 1:40–2:00 | Keep a draft, stop/restart the gateway using the same data directory, then continue | The draft survives; saved and pending states remain distinct. |
| 2:00–2:25 | Show the Kiro requirement, the recorded outbox change and its test | Explain the persist-before-send and changed-payload boundary. Use the actual development record; do not stage a tool session. |
| 2:25–2:40 | Return to the decision with its sources and reply | “A second life for developer conversations.” |

The observed provider test used Telegram Desktop. A mobile-device segment needs its own real recording. Keep tokens, chat identifiers and unrelated conversations out of the frame. The screen recording and screenshot gallery use fictional test data.

## Delivery

Use the [Kiro development record](kiro-development.md) for attribution and the [submission readiness notes](submission-readiness.md) for remaining fields. Check the completed video’s duration and visibility, then place its real YouTube URL in Devpost. A still image or protocol test report does not replace the video.
