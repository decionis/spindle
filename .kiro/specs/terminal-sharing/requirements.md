# Terminal sharing requirements

Source of truth: brief.design.md D11, and the screen-sharing sections of docs/design/media-and-sharing.md. Drafted 21 November 2026 for implementation in Kiro. Nothing here is implemented yet.

Stage A (local recording, review, attach, playback) is the deliverable. Stage B (live read-only stream) starts only after Stage A passes every check, and is cut first if time is short (D15).

## Stage A: record, review, attach, play

- S1: When the user starts a recording, Spindle shall run only the command the user named (default: their login shell) in a new pseudo-terminal. It shall never capture another window, the desktop or an existing terminal session.
- S2: While recording, Spindle shall show a persistent text indicator with the word "Recording", the elapsed and remaining time, and how to stop. The indicator shall not depend on color.
- S3: Spindle shall record terminal output and resize events only. It shall never record keyboard input or environment variables. Terminal echo of typed keys is output and is recorded; Spindle records no input events, and a program that turns echo off (such as a password prompt) leaves nothing typed in the recording.
- S4: A recording shall stop at the first of: the command exits, the user stops it, 5 minutes elapse, or 2 MiB of output is reached. Spindle shall say which limit ended it.
- S5: A recording shall be stored privately in the workspace, like an image attachment. It shall never be uploaded, published or attached automatically.
- S6: Before a recording can be attached, the user shall be able to play it back privately. Spindle shall scan it for likely secrets (private-key headers, cloud access keys, common token formats) and show the times and line numbers of any hits, never the matched values. Attaching shall then need an explicit confirmation.
- S7: When attached, the decision's NNTP article shall carry an envelope with the recording's content hash, byte size, duration, terminal size, a required one-line caption, and its private locator. The bytes shall stay outside NNTP (as R13).
- S8: Playback in the terminal and the browser shall interpret the recording in an isolated terminal emulator and display only the resulting text and an allowlisted set of attributes (bold, faint, italic, underline, reverse, 16/256/true colors). No captured byte shall be written to the user's terminal or into HTML unescaped. Clipboard (OSC 52), hyperlinks (OSC 8), window title, bell, image protocols (Sixel, Kitty, iTerm2), mode changes and device queries shall be dropped.
- S9: Playback shall offer play/pause, seek by 5 s, speed 1x/2x, and a text-only view. With NO_COLOR, attributes shall become plain text.
- S10: Export shall include the caption, duration and hash, and say "terminal recording kept in the workspace". It shall never include the recording bytes.
- S11: Deleting a recording (and R17 when it exists) shall remove the local bytes and leave the NNTP envelope readable as "recording no longer available".
- S12: On a platform without pseudo-terminal support in this release, Spindle shall say so plainly. Playback shall still work there.

## Stage B: live read-only stream

- S13: The owner shall start a share for one command, see the audience count, elapsed time and a Stop control, and stop it at any time. Stopping shall end every viewer session within 1 second.
- S14: A viewer shall join only through a one-use, owner-created link that expires 30 minutes after creation. At most 5 viewers per share, one share at a time, 5 minutes per share. A sixth viewer, an expired link and a reused link shall be refused with a reason.
- S15: Viewers shall receive rendered screen frames from the gateway's emulator, never raw terminal bytes. There shall be no path from a viewer to the publisher's input.
- S16: A slow viewer shall never slow the publisher or other viewers. Each viewer's queue shall be bounded. A viewer that falls behind shall skip to the latest full frame and be told it skipped.
- S17: A reconnecting viewer shall resume from the current screen and be told "joined at mm:ss". Spindle shall never claim to have replayed output the viewer missed.
- S18: A share shall require owner sign-in in hosted mode and work on loopback in demo mode, matching hosted-access rules. A live share shall not be recorded unless the owner started a recording too.

## Traceability

S1-S5 → D11 explicit capture. S6-S7 → D11 attach a recording envelope, R13. S8-S9 → D11 safe playback, D07 accessible fallback. S10-S11 → D14 practical defaults. S12 → D14 honest state. S13-S18 → D11 transport limits, D09 scoped access.
