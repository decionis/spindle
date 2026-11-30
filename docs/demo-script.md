# Recording the Resurrection demo

The submission film runs **2:30**. Apple Terminal runs the compiled Spindle CLI on screen. The film follows a fictional deploy decision from its IRC sources to NNTP, opens the same thread in the browser, then shows the project in the Kiro IDE. Spoken narration and captions follow the actions. [Film and capture notes](../assets/demo/README.md) · [Timed transcript](../assets/demo/transcript.md)

## Follow the recording

Build the current source with Go 1.26 or later. The v0.12.0 installer predates the terminal’s nested replies.

```sh
git clone https://github.com/decionis/spindle.git
cd spindle
go build -o bin/spindle ./cmd/spindle
bin/spindle demo --tui
```

Use a 120×36 terminal. Open the browser workspace at the address printed by the gateway. The opening scrollback is the separate `--sample retry` discussion. The main journey uses the default five-message seed.

| Time | Action on screen |
| --- | --- |
| 0:00–0:20 | Launch the Spindle demo from the native shell prompt, scroll through the retry discussion, then open the public website. |
| 0:20–0:55 | Use Space three times, press **r**, and write “Keep the retry key.” Attach the diagram with Ctrl+O and press Enter to save. |
| 0:55–1:18 | Open Sources with **s**. Return to the decision, add a question, mark it with **]**, then answer with **a**. Read the nested article’s Message-ID and folded References header. |
| 1:18–1:31 | Press **e** and read the Markdown file. Search with **/**. |
| 1:31–1:46 | Preview the image in the browser. Send a browser reply and read it in the terminal. Press **h** to inspect the phone handoff. |
| 1:46–1:58 | Send the selected decision to the paired Bot API fixture. Observe its reply on the same NNTP article and the corresponding IRC announcement. |
| 1:58–2:16 | In the Kiro IDE, open the Spindle spec and product steering, select the 53-session record and inspect the enabled Stop hook. Find the recorder’s 476,823-byte cutoff and 50 ms fix in the session log. |
| 2:16–2:30 | Find the separate RFC 2047 subject regression. Run its Go test with the race detector in Kiro’s integrated terminal, read the saved Playwright and PTY results, then return to the public install instructions. |

The local Telegram fixture exercises Spindle’s production bridge without requiring a Telegram account. The [live provider record](telegram.md#observed-live-test--12-november-2026) describes the earlier Desktop test. The hosted gateway uses a private owner token. [Judge sign-in](https://spindle.decionis.com/app)

## YouTube upload

Decionis published the inset-window cut on 30 November 2026. The repository also contains the full-frame cut with the same narration and timing. [Public watch page](https://www.youtube.com/watch?v=PGz9E-0Erco) · [Full-frame MP4](../assets/demo/spindle-screen-recording.mp4)

### Title

Spindle | Resurrect a decision from IRC | Kiroween 2026

### Description

A deploy times out. Was it safe to retry? See the three IRC messages behind the answer become a Usenet article, follow a reply to its precise parent, and export the reasoning to Markdown. The browser and terminal read the same thread. The Telegram segment uses a local Bot API fixture. At 1:58, see the spec, Stop hook and an article regression running inside Kiro.

Built for Kiroween’s Resurrection category with Kiro CLI and Kiro Crew. The project is available under Apache-2.0. Try the seeded workspace with `spindle demo --tui`. For nested replies, build the current source. The demo uses synthetic narration.

[Public repository and quickstart](https://github.com/decionis/spindle) · [Hosted judge workspace](https://spindle.decionis.com/app) · [Kiro evidence](https://github.com/decionis/spindle/blob/master/docs/evidence/kiro-run.md)

The selectable English captions on YouTube use the [timed SRT](../assets/demo/spindle-screen-recording.srt).
