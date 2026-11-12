# Spindle screen recording guide

The [captured demo and Kiro report](../assets/demo/spindle-screen-recording.mp4) is **2 minutes 27 seconds**. The first 2:07 records the actual Bubble Tea application in a local xterm.js terminal: source selection, a decision, its original context, Markdown export, two replies and a draft retained through a gateway restart. The phone segment is explicitly the local simulator. The closing 20 seconds record the saved first-person Kiro report and feedback on Devpost. [Recording notes, transcript and verification](../assets/demo/README.md).

The Kiro segment describes the author's use of KiroCrew, agents, context, specs and steering. It shows the written account and does not depict a Kiro agent execution. Actual session/version evidence can be added when available, keeping the competition upload under three minutes. The recording contains no physical-phone footage.

## Prepare

Build with `go build -o bin/spindle ./cmd/spindle`. Rehearse the isolated journey with `bash scripts/demo.sh --headless` and the [terminal harness](terminal-verification.md). Use fictional conversation data and a 120×36 terminal.

For recording, start `bin/spindle demo --addr 127.0.0.1:7331 --data work/recording-demo`, then attach `bin/spindle tui --url http://127.0.0.1:7331`. Keeping the gateway in a separate terminal lets the recording show a restart without closing the client.

## Shot list

| Time | Screen and action | Caption point |
| --- | --- | --- |
| 0:00–0:13 | Open the live deploy discussion and select three sources | A second life for developer conversations. |
| 0:13–0:44 | Write the title and decision with selected context visible, then save | The draft stays visible until the archive confirms it. |
| 0:44–0:57 | Open original context and export Markdown | The source context remains attached and can be exported. |
| 0:57–1:37 | Add a terminal reply, review the local simulator handoff and receive its reply | Both replies stay on the same decision; the simulator is named explicitly. |
| 1:37–2:07 | Show three sources and two replies, then keep a draft through gateway restart | The confirmed discussion and draft remain visible through recovery. |
| 2:07–2:18 | Show “How I used Kiro” on the saved Devpost page | “I used KiroCrew, agents and project context to guide the work. I used specs and steering to make each task explicit.” |
| 2:18–2:27 | Scroll to “My feedback on Kiro” | “I found Kiro extremely fast when it split work into sub-agents. I want closer attention to my context and the tasks I assign.” |

The observed provider test used Telegram Desktop. A mobile-device segment needs its own real recording. Keep tokens, chat identifiers and unrelated conversations out of the frame. The screen recording and screenshot gallery use fictional test data.

## Delivery

Use the [first-person Kiro report](kiro-development.md) for the author's account and the [submission readiness notes](submission-readiness.md) for evidence and remaining fields. Check the completed video’s duration and visibility, then place its real YouTube URL in Devpost.
