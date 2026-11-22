# Spindle terminal UX review

Review date: 22 November 2026 · Branch: `codex/fix-azure-ci` at `b48fd2d` · Implementation tracker: [works.ux-review.md](works.ux-review.md)

The question: is the user journey good? That means navigation people can work out, onboarding that makes the first steps clear, interactions that make sense in a terminal, and polish better than most terminal apps.

Finding IDs (UX01–UX12) are stable references and match the tracker.

## Method

- I built `./cmd/spindle` and ran `spindle tui` in a pseudo-terminal. Screens were rendered with pyte 0.8.2, patched for CSI S/T scrolling the same way as `scripts/test-terminal.py`. The gateway was `spindle demo --addr 127.0.0.1:0` with a throwaway `--data` folder.
- **Journeys covered at 120×36 and 80×24:**
  - first screen and the help screen (`?`)
  - selecting messages with Space, writing a decision (title, then body), and saving it
  - replying, viewing sources (`s`), search (`/`) with and without matches, and Esc
  - handoff (`h`, Enter, link screen), export (`e`), attachments (`m`) and delete (`D`)
- **Failure states covered:**
  - no gateway when the app starts
  - the gateway killed while a draft was open
  - a window resized below 80×24
  - `NO_COLOR=1 SPINDLE_ASCII=1`
- **Command line:** no arguments, `--help`, an unknown command, and `tui --help` / `demo --help`.
- **Code read:** all of `internal/tui` (non-test files) and the command-line entry points in `cmd/spindle/main.go` and `cmd/spindle/firstrun.go`.

Two problems I saw on the first run came from the harness, not the app, so they are left out: broken pane borders, which went away once scrolling was handled, and the help screen closing on PgDn, caused by sending the ESC byte on its own.

## Verdict

Spindle beats most terminal apps on error recovery, empty states and safe deletes. It is not yet ahead on polish. Most of the gap is in three places: sending while the gateway is down, the search box, and status messages. Each is a small fix.

## Strengths to keep

- **Writing a decision is the best part of the journey.** The selected messages stay visible while you write. Title and body are two fields you switch with Tab, and the other field shows "(not written yet)" until it is filled. The editor says in plain words what Enter, Esc and Ctrl+X will do.
- **Empty states tell you what to do next.** For example: "Select messages in the live room. Press r to write the decision." With no gateway, the app names the exact command to start one.
- **Small terminals and plain output work.** At 80×24 the app shows one pane at a time with a `View: [LIVE] Decisions` switcher. Below 80×24 it shows a clear resize message instead of a broken layout. The `NO_COLOR` and ASCII fallbacks render cleanly.
- **`D` (remove a decision) asks first.** The confirmation says what is removed and what stays on the NNTP server, phones and Telegram.
- **Drafts are kept** through Esc, restarts and outages, and the app says so.

## Findings, most important first

### UX01 — Sending while offline locks the draft (high)

`internal/tui/tui.go:134` treats every network error as "maybe delivered", including connection refused, where the message clearly never left. I reproduced this twice:

1. with no gateway at all
2. after killing the gateway while a draft was open

In both cases the header already said `WORKSPACE OFFLINE`, yet Enter submitted the draft and then froze it as `UNCONFIRMED · unchanged retry`. Typing is blocked ("The submitted draft is unchanged…"). The only hint is "Enter checks the original receipt", which a new user won't understand. Their way out is Ctrl+X, which throws the draft away. This is the worst moment in the journey.

### UX02 — Drafts are stored in different places depending on how the UI was started (high)

- `spindle demo --tui` saves drafts to `<data>/tui-drafts.json` (`cmd/spindle/main.go:435`).
- `spindle tui`, the attach command the README recommends, saves them to `UserCacheDir/spindle/terminal-drafts/<sha256(url, workspace)>.json` (`internal/tui/drafts.go:62`).

So a draft kept in one session is invisible from the other. Because the file name comes from the URL, `127.0.0.1` and `localhost` also count as different places. This breaks the README's promise that drafts survive a restart.

### UX03 — Your own posts are counted as unread (medium)

After you save a decision or a reply, the gateway echoes it into the room ("Saved decision: …", "[terminal] …"). Because focus has moved to the decisions pane, `state.go:31` counts that echo as new. It shows a `[new]` tag and "1 unread" in the room view and the left sidebar. An unread count should only mean messages you haven't seen.

### UX04 — Search doesn't behave the way terminal users expect (medium)

- It only filters when you press Enter, even though the field comment in `tui.go` calls it a "live-search filter". The browser and fzf-style tools teach people to expect live filtering.
- Pressing `/` again pre-fills the previous query with the cursor at the end, so typing adds to it. Searching "canary" and then typing "zzz" gave `No decisions match "canaryzzz"`.
- The search box is labelled `Search decisions / DRAFT`. A search is not a draft.
- During a search, the pane shows `Search: canary` instead of "1 of N", so you lose your position and the match count. Matches are not highlighted.
- The footer repeats itself across its two lines ("Search saved titles…" and then "Typing mode…").

### UX05 — The editor lacks standard terminal editing keys (medium)

Ctrl+W (delete word), Ctrl+U (delete to line start), Alt+Backspace, and Ctrl+A/Ctrl+E (line start/end) all do nothing. `editKey` sends any key without text to the `default` branch, which ignores it. Terminal users reach for these keys without thinking, and Ctrl+U would also fix the pre-filled search in UX04.

### UX06 — Status messages go stale or contradict the screen (medium)

- After an export, "Exported Markdown on this device." stayed in the footer when I opened the unrelated Attachments screen.
- Pressing Esc with nothing selected or searched still says "Selection and search cleared. Kept drafts are unchanged." (`navigation.go:148`).
- With a gateway that was never reached, the header says "Showing the last confirmed conversation" when there isn't one (`view.go:99`). At the same time, the room invites "The room is ready. Press c to start the conversation." (`view.go:428`), but anything sent then hits UX01.

### UX07 — You can't tell a kept draft exists (medium)

When you press Esc in the editor, the message reads "Draft kept. Open the same composer to continue." It doesn't name the key to press. Once the editor is closed, nothing on screen shows that a chat, decision or reply draft is waiting.

### UX08 — Opening the chat box doesn't jump to the latest message (medium)

At 80×24, pressing `c` while scrolled up left the editor under an older message cut off mid-text. The newest messages, which are what you're replying to, were off screen (`navigation.go:90`).

### UX09 — Key names and the help screen don't match the actual keys (low–medium)

- The same action has three names: the footer says `r resurrect`, the help screen says "save decision", and the README uses both.
- `q` quits immediately (`navigation.go:66`), with no confirmation and losing up to 12 selected messages. Neither the help screen nor the footer mentions it.
- The help screen leaves out `p` (reply in the phone simulator), `x` (end a handoff), and `Enter`/`o` in the attachments screen.
- Only Esc closes the help screen; `?` and `q` don't, though most people expect them to.
- The "Arrows/Home/End" row in the help screen is one column out of line (`view.go:542`).

### UX10 — The Sources view shows raw formatting (low–medium)

- `s` cuts the message text at `"\n\n--- Context from "` (`view.go:463`), so the leftover `#build-room ---` appears on screen.
- The source lines use UTC timestamps (`[18:10:57 UTC]`), while the live room shows the same messages in local time (`19:10`).

### UX11 — Small visual issues (low)

- The header always shows the terminal size (`120 × 36`), which looks like debug output.
- The thread's key hints ("a reply · h handoff · s sources · e export") sit right under the last line of text instead of at the bottom of the pane.
- Every message shows an empty `[ ]` checkbox, even when you aren't selecting anything.
- In ASCII mode, `·` becomes `|`, so the header reads "SYSTEMS LAB | demo  |  IRC connected".
- `e` with no decision does nothing, while `a`, `h` and `D` each explain why they can't run.
- Overlays with only a few lines still say "PgUp/PgDn scroll" in the footer.

### UX12 — Command-line rough edges (low)

- `spindle <cmd> --help` exits with status 1 and prints `spindle: flag: help requested`.
- An unknown command prints the full 15-line usage, with the error message underneath.
- The usage columns are out of line on the `demo --sample` and `migrate` rows (`cmd/spindle/main.go:182`).

## Recommended order

1. UX01. It is the only finding where a user gets stuck.
2. UX03 and UX06. A few lines each, and they remove noise from every session.
3. UX04 and UX05. These are what terminal users notice first.
4. UX02. One draft location for every way of starting the UI.
5. UX07 and UX08. These make drafts and composing easier to follow.
6. UX09–UX12. Consistency and polish.
