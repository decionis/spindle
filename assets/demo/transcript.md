# Spindle demo transcript

[Watch the screen recording](spindle-screen-recording.mp4) · [Timed English captions](spindle-screen-recording.srt)

## 0:00–0:10 · The lost decision

The deploy worker timed out. Did we just ship twice? Someone answered that in chat yesterday. By morning, the answer is buried.

## 0:10–0:20 · Resurrection

For Kiroween, Spindle brings back two ideas from the eighties. IRC carries the conversation. Usenet gives the decision a lasting address.

## 0:20–0:29 · Choose the sources

Mira asks about the timeout. Sol spots the retry key. In Spindle’s terminal, I select their three messages with Space.

## 0:29–0:41 · Resurrect a decision

Press R to resurrect the decision. Those messages stay beside the editor. We’ll reuse the original key, back off between attempts, and stop after three. Here’s why.

## 0:41–0:50 · Attach the diagram

Control O attaches the retry diagram. Its caption and hash travel with the article, so a reader can verify the original.

## 0:50–0:55 · Publish to Usenet

Enter publishes it. Saved means the archive acknowledged the article.

## 0:55–1:04 · Inspect the receipts

S reopens the original exchange, with each IRC message ID, its network, and the sender’s account when available.

## 1:04–1:18 · Answer a reply

What should we test? I add that question to the thread. With the bracket key, I mark the question and answer it directly. The References header links my answer to the decision and its parent.

## 1:18–1:26 · Export the thread

E exports Markdown. Here’s the file with the decision, sources, and follow-up. It can live beside the code.

## 1:26–1:31 · Find it again

Slash searches as I type. There’s the retry decision again.

## 1:31–1:40 · The same workspace

The browser opens the same decision, diagram and replies. I add a browser reply and it appears in the terminal.

## 1:40–1:46 · Choose a destination

H previews a phone handoff. The browser offers a paired Telegram destination.

## 1:46–1:58 · Follow the reply

Here the Telegram Bot API is a local fixture. Its reply lands on the decision and appears in IRC. We verified the provider separately with Telegram Desktop.

## 1:58–2:08 · Build with Kiro

Kiro CLI and Kiro Crew helped build Spindle across fifty-three logged sessions. Reviewers checked the changes. The Stop hook runs tests and vet.

## 2:08–2:16 · A hook changed the code

That hook caught a recorder filling early. Kiro traced it to one event per read and batched them over fifty milliseconds.

## 2:16–2:23 · Verify the result

A separate test caught a changing article title. The race, browser and terminal checks pass.

## 2:23–2:30 · Try Spindle

Try Spindle’s terminal demo. Resurrect the decision, and leave the next engineer the reason.
