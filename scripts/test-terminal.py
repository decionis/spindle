#!/usr/bin/env python3
"""Exercise the actual binary in a PTY and render its terminal cells safely.

Uses a fictional, isolated gateway. No Telegram or other external provider is
enabled. Captured escapes are interpreted by pyte, never replayed on the host.
"""
import codecs
import errno
import fcntl
import hashlib
import json
import os
from pathlib import Path
import pty
import re
import select
import signal
import stat
import struct
import subprocess
import tempfile
import termios
import time
import urllib.parse
import urllib.request

import pyte
from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parent.parent
BINARY = ROOT / "bin/spindle"
OUTPUT = ROOT / "work/terminal-demo"
OUTPUT.mkdir(parents=True, exist_ok=True)
ENV = dict(os.environ)
for key in ("SPINDLE_ACCESS_TOKEN", "SPINDLE_CA_CERT"):
    ENV.pop(key, None)


class TerminalScreen(pyte.Screen):
    # Bubble Tea uses standard CSI S/T scrolling within DECSTBM margins.
    # pyte 0.8.2 omits these two commands; ignoring them leaves stale cells.
    def scroll_up(self, count=1):
        y = self.cursor.y
        self.cursor.y = (self.margins.bottom if self.margins else self.lines-1)
        for _ in range(min(count or 1, self.lines)):
            self.index()
        self.cursor.y = y

    def scroll_down(self, count=1):
        y = self.cursor.y
        self.cursor.y = (self.margins.top if self.margins else 0)
        for _ in range(min(count or 1, self.lines)):
            self.reverse_index()
        self.cursor.y = y


class TerminalStream(pyte.Stream):
    csi = dict(pyte.Stream.csi, S="scroll_up", T="scroll_down")
    events = pyte.Stream.events | frozenset(("scroll_up", "scroll_down"))


class Gateway:
    def __init__(self, data, port=0):
        self.process = subprocess.Popen([str(BINARY), "demo", "--addr", f"127.0.0.1:{port}", "--data", str(data)], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=ENV)
        text = b""
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            ready, _, _ = select.select([self.process.stdout], [], [], .2)
            if ready:
                chunk = os.read(self.process.stdout.fileno(), 4096)
                if not chunk:
                    raise AssertionError(f"gateway exited: {text.decode(errors='replace')}")
                text += chunk
                match = re.search(rb'Open the workspace:\s+(http://127\.0\.0\.1:(\d+))/app', text)
                if match:
                    self.url = match[1].decode()
                    self.port = int(match[2])
                    return
        raise AssertionError("gateway did not start")

    def state(self):
        with urllib.request.urlopen(self.url + "/api/state", timeout=5) as response:
            return json.load(response)

    def stop(self):
        self.process.terminate()
        try:
            self.process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()


class Terminal:
    def __init__(self, url, drafts, width=80, height=24, plain=True):
        self.width, self.height = width, height
        self.screen = TerminalScreen(width, height)
        self.stream = TerminalStream(self.screen)
        self.decoder = codecs.getincrementaldecoder("utf8")("replace")
        self.raw = bytearray()
        self.closed = False
        env = dict(ENV, TERM="xterm-256color", COLORTERM="truecolor")
        if plain:
            env.update(NO_COLOR="1", SPINDLE_ASCII="1")
        else:
            env.pop("NO_COLOR", None)
            env.pop("SPINDLE_ASCII", None)
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.execve(str(BINARY), [str(BINARY), "tui", "--url", url, "--drafts", str(drafts)], env)
        self.resize(width, height)
        self.expect("#build-room")

    @property
    def text(self):
        return "\n".join(self.screen.display)

    def pump(self, seconds=.15):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            ready, _, _ = select.select([self.fd], [], [], max(0, deadline-time.monotonic()))
            if not ready:
                break
            try:
                chunk = os.read(self.fd, 65536)
            except OSError as error:
                if error.errno == errno.EIO:
                    return
                raise
            if not chunk:
                return
            self.raw.extend(chunk)
            self.stream.feed(self.decoder.decode(chunk))
            # Respond to ordinary cursor/capability probes like a basic terminal.
            if b"\x1b[6n" in chunk:
                os.write(self.fd, b"\x1b[1;1R")
            if b"\x1b[?u" in chunk:
                os.write(self.fd, b"\x1b[?0u")

    def expect(self, text, timeout=15):
        deadline = time.monotonic() + timeout
        while text not in self.text and time.monotonic() < deadline:
            self.pump(.1)
        if text not in self.text:
            self.capture("failure")
            raise AssertionError(f"terminal did not show {text!r}:\n{self.text}")

    def expect_re(self, pattern, timeout=15):
        deadline = time.monotonic() + timeout
        while not re.search(pattern, self.text) and time.monotonic() < deadline:
            self.pump(.1)
        if not re.search(pattern, self.text):
            self.capture("failure")
            raise AssertionError(f"terminal did not match {pattern!r}:\n{self.text}")

    def send(self, text):
        os.write(self.fd, text.encode())
        self.pump(.25)

    def resize(self, width, height):
        self.width, self.height = width, height
        self.screen.resize(lines=height, columns=width)
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", height, width, 0, 0))
        os.kill(self.pid, signal.SIGWINCH)
        self.pump(.25)

    def capture(self, name):
        (OUTPUT / f"{name}.txt").write_text(self.text)
        (OUTPUT / f"{name}.ansi").write_bytes(bytes(self.raw))
        candidates = ["/System/Library/Fonts/Menlo.ttc", "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"]
        font_path = next((p for p in candidates if Path(p).exists()), None)
        font = ImageFont.truetype(font_path, 16) if font_path else ImageFont.load_default(size=16)
        cell_width, cell_height = 10, 23
        image = Image.new("RGB", (self.width*cell_width+32, self.height*cell_height+32), "#0e171a")
        draw = ImageDraw.Draw(image)
        colors = {"black":"#0e171a", "white":"#e8eee5", "green":"#c3f58a", "yellow":"#f0bd89", "magenta":"#c8b8ee", "cyan":"#83bfc2", "red":"#dd8980", "blue":"#90aeca"}
        def cell_color(value, fallback):
            return colors.get(value, "#"+value if re.fullmatch(r"[0-9a-fA-F]{6}", value) else fallback)
        def cell_colors(char):
            foreground = cell_color(char.fg, "#e8eee5")
            background = cell_color(char.bg, "#0e171a")
            return (background, foreground) if char.reverse else (foreground, background)
        # Paint backgrounds first so the following cell cannot erase a wide glyph.
        for row in range(self.height):
            for column in range(self.width):
                _, background = cell_colors(self.screen.buffer[row][column])
                x, y = 16+column*cell_width, 16+row*cell_height
                draw.rectangle((x, y, x+cell_width-1, y+cell_height-1), fill=background)
        for row in range(self.height):
            for column in range(self.width):
                char = self.screen.buffer[row][column]
                foreground, _ = cell_colors(char)
                draw.text((16+column*cell_width,16+row*cell_height),char.data,font=font,fill=foreground)
        image.save(OUTPUT / f"{name}.png")

    def stop(self):
        if self.closed:
            return
        self.send("\x03")
        deadline = time.monotonic()+5
        while time.monotonic()<deadline:
            self.pump(.1)
            ended,status = os.waitpid(self.pid,os.WNOHANG)
            if ended:
                self.closed=True
                os.close(self.fd)
                if os.waitstatus_to_exitcode(status)!=0:
                    raise AssertionError("TUI exited unsuccessfully")
                return
        os.kill(self.pid,signal.SIGKILL)
        os.waitpid(self.pid,0)
        self.closed=True
        os.close(self.fd)
        raise AssertionError("TUI did not exit and restore its terminal")


def wait_state(gateway, terminal, predicate):
    deadline=time.monotonic()+15
    while time.monotonic()<deadline:
        terminal.pump(.1)
        state=gateway.state()
        if predicate(state):
            return state
    terminal.capture("state-failure")
    (OUTPUT/"state-failure.json").write_text(json.dumps(gateway.state(),indent=2))
    raise AssertionError("gateway did not reach the expected journey state: " + terminal.text)


RECORDING_CAPTION = "Journey demo"
RECORDING_TITLE = "Recording journey decision"


def record_with_pty(gateway):
    """Run `spindle record` against the gateway in a real PTY, as a person would."""
    env = dict(ENV, TERM="xterm-256color")
    env.pop("NO_COLOR", None)
    pid, fd = pty.fork()
    if pid == 0:
        fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
        os.execve(str(BINARY), [str(BINARY), "record", "--url", gateway.url, "--caption", RECORDING_CAPTION, "--", "printf", "hello-recording"], env)
    output = bytearray()
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        ready, _, _ = select.select([fd], [], [], .2)
        if not ready:
            continue
        try:
            chunk = os.read(fd, 65536)
        except OSError as error:
            if error.errno == errno.EIO:
                break
            raise
        if not chunk:
            break
        output.extend(chunk)
    os.close(fd)
    _, status = os.waitpid(pid, 0)
    text = output.decode("utf8", "replace")
    assert os.waitstatus_to_exitcode(status) == 0, "spindle record failed: " + text
    assert "Recording" in text, "the recorder showed no Recording indicator: " + text
    return text


def listed_recordings(gateway):
    with urllib.request.urlopen(gateway.url + "/api/recordings", timeout=5) as response:
        return json.load(response)["recordings"]


def recording_journey(gateway, directory):
    """Record, then attach from the TUI, save, and see the card (S6, S8, S9)."""
    record_with_pty(gateway)
    listed = listed_recordings(gateway)
    assert len(listed) == 1 and listed[0]["caption"] == RECORDING_CAPTION and listed[0]["hits"] == [], listed
    asset = listed[0]["id"]
    drafts = Path(directory) / "drafts-recording.json"
    terminal = None
    try:
        # 80x24, ASCII and NO_COLOR.
        terminal = Terminal(gateway.url, drafts, 80, 24, plain=True)
        terminal.send("\x1b[H ")
        terminal.send("r")
        terminal.expect("Decision title")
        terminal.send(RECORDING_TITLE + "\r")
        terminal.expect("Decision and why")
        terminal.send("The recording shows the command output.")
        terminal.send("\x12")
        terminal.expect("Attach terminal recording")
        terminal.expect(RECORDING_CAPTION)
        terminal.capture("terminal-recording-list-80x24-ascii")
        terminal.send("\r")
        terminal.expect("hello-recording")
        terminal.expect("Space play/pause")
        terminal.capture("terminal-recording-play-80x24-ascii")
        assert not any(r["id"] != asset for r in listed_recordings(gateway)) and len(listed_recordings(gateway)) == 1
        terminal.send("\r")
        terminal.expect("Enter attaches")
        terminal.capture("terminal-recording-confirm-80x24-ascii")
        terminal.send("\r")
        terminal.expect("Recording attached: " + RECORDING_CAPTION)
        assert len(listed_recordings(gateway)) == 1, "the recording left the list before the decision was saved"
        terminal.send("\r")
        state = wait_state(gateway, terminal, lambda s: any(t["root"]["subject"] == RECORDING_TITLE for t in s["threads"]))
        root = next(t["root"] for t in state["threads"] if t["root"]["subject"] == RECORDING_TITLE)
        assert len(root["attachments"]) == 1 and root["attachments"][0]["asset_id"] == asset and root["attachments"][0]["kind"] == "terminal-recording", root["attachments"]
        terminal.expect("Decision saved")
        terminal.expect_re(r"Terminal recording \| " + RECORDING_CAPTION + r" \| \d+:\d\d \| 80x24")
        terminal.capture("terminal-recording-card-80x24-ascii")
        terminal.send("m")
        terminal.expect("hello-recording")
        terminal.expect("Space play/pause")
        terminal.capture("terminal-recording-thread-play-80x24-ascii")
        terminal.send("\x1b")
        assert listed_recordings(gateway) == [], "an attached recording is still offered"
        terminal.send("a")
        terminal.send("\x12")
        terminal.expect("No terminal recordings to attach")
        terminal.send("\x1b")
        terminal.send("\x1b")
        assert b"38;2" not in terminal.raw and b"48;2" not in terminal.raw
        assert b"\x1b]52" not in terminal.raw
        terminal.stop()

        # 120x36 with color.
        terminal = Terminal(gateway.url, drafts, 120, 36, plain=False)
        terminal.send("\t")
        terminal.expect("* DECISIONS")
        terminal.send("/Recording journey\r")
        terminal.expect("Search: Recording journey")
        # The card wraps in the narrow decisions pane, so check its two parts.
        terminal.expect_re("Terminal recording \u00b7 " + RECORDING_CAPTION + r" \u00b7 \d+:\d\d \u00b7")
        terminal.expect("80x24")
        terminal.capture("terminal-recording-card-120x36-color")
        terminal.send("m")
        terminal.expect("hello-recording")
        terminal.expect("Space play/pause")
        terminal.capture("terminal-recording-thread-play-120x36-color")
        assert b"\x1b]52" not in terminal.raw and b"\x1b]8;" not in terminal.raw
        terminal.send("\x1b")
        terminal.stop()
    finally:
        if terminal is not None:
            terminal.stop()
    return {"recording_asset": asset, "decision": root["id"]}


class Keyboard:
    """Send keys the way a person presses them and count them.

    A command key is one press of a letter command, Enter, Tab, Esc, Space, an
    arrow or one Ctrl/Alt chord. Typed characters are the printable characters
    of text a person writes (chat, title, body, reply), counted separately.
    """
    NAMED = {"enter": "\r", "tab": "\t", "esc": "\x1b", "space": " ", "up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D"}

    def __init__(self, terminal):
        self.terminal = terminal
        self.command_keys = 0
        self.typed_chars = 0
        self.writes = 0

    def press(self, *keys):
        for key in keys:
            if key in self.NAMED:
                data = self.NAMED[key]
            elif len(key) == 1 and key.isprintable():
                data = key
            else:
                raise AssertionError(f"{key!r} is not a single key a person presses")
            self.command_keys += 1
            self.writes += 1
            self.terminal.send(data)

    def type(self, text):
        if not text or not text.isprintable():
            raise AssertionError("typed text must be printable on one line")
        self.typed_chars += len(text)
        self.writes += 1
        self.terminal.send(text)


CORE_MESSAGE = "Keyboard journey: ship the retry fix"
CORE_TITLE = "Adopt retry backoff"
CORE_BODY = "Retries reuse one key and back off."
CORE_REPLY = "Agreed, rolling out Monday."


def keyboard_completion(gateway, directory, width, height, plain):
    """Chat, select, resurrect, save, reply and export, by keyboard only (Req 20.1, 21.1).

    The clock starts at the first key and stops when the export is confirmed on
    screen. The gateway is started and the TUI attached before the clock starts.
    """
    label = f"{width}x{height}"
    started = time.monotonic()
    folder = Path(directory) / f"keyboard-{label}"
    folder.mkdir()
    fresh = Gateway(folder / "workspace")
    startup = time.monotonic() - started
    terminal = None
    try:
        terminal = Terminal(fresh.url, folder / "drafts.json", width, height, plain=plain)
        terminal.expect("#build-room / LIVE")
        keys = Keyboard(terminal)
        begin = time.monotonic()
        keys.press("c")
        terminal.expect("Message #build-room")
        keys.type(CORE_MESSAGE)
        keys.press("enter")
        wait_state(fresh, terminal, lambda s: any(m["text"] == CORE_MESSAGE for m in s["messages"]))
        terminal.expect(CORE_MESSAGE)
        keys.press("space")
        terminal.expect("1 selected")
        keys.press("r")
        terminal.expect("Decision title")
        keys.type(CORE_TITLE)
        keys.press("enter")
        terminal.expect("Decision and why")
        keys.type(CORE_BODY)
        keys.press("enter")
        state = wait_state(fresh, terminal, lambda s: any(t["root"]["subject"] == CORE_TITLE for t in s["threads"]))
        terminal.expect("Decision saved")
        root = next(t["root"] for t in state["threads"] if t["root"]["subject"] == CORE_TITLE)
        assert [m["text"] for m in root["sources"]] == [CORE_MESSAGE], root["sources"]
        keys.press("a")
        keys.type(CORE_REPLY)
        keys.press("enter")
        wait_state(fresh, terminal, lambda s: any(len(t["replies"]) == 1 for t in s["threads"] if t["root"]["id"] == root["id"]))
        terminal.expect("Reply saved")
        keys.press("e")
        terminal.expect("Saved on this device:")
        seconds = time.monotonic() - begin
        terminal.capture(f"terminal-keyboard-completion-{label}")
        exported = list((folder / "exports").glob("*.md"))
        assert any(root["id"] in f.read_text() and CORE_REPLY in f.read_text() for f in exported), "the export does not hold the decision and reply"
        terminal.stop()
        return {"size": label, "mode": "ASCII + NO_COLOR" if plain else "color", "command_keys": keys.command_keys, "typed_chars": keys.typed_chars, "writes": keys.writes, "seconds": round(seconds, 2), "startup_seconds": round(startup, 2)}
    finally:
        if terminal is not None:
            terminal.stop()
        fresh.stop()


def main():
    with tempfile.TemporaryDirectory(prefix="spindle-terminal-") as directory:
        data = Path(directory)/"workspace"
        drafts = Path(directory)/"drafts.json"
        gateway = Gateway(data)
        terminal = None
        try:
            terminal = Terminal(gateway.url, drafts)
            terminal.expect("mira")
            terminal.expect("[LIVE]")
            terminal.capture("terminal-80x24")
            assert not any(c in terminal.text for c in "╭╮╰╯█")
            assert b"38;2" not in terminal.raw and b"48;2" not in terminal.raw

            # Ordinary command letters, cursor insertion, and explicit newline.
            terminal.send("c")
            draft = "crha/ remain ordinary text"
            terminal.send(draft + "\nSecond line")
            terminal.send("\x1b[H")
            terminal.send("Edited: ")
            terminal.send("\x1b[F")
            second_line = "Edited: Second line"
            terminal.expect(draft)
            terminal.expect(second_line)
            terminal.send("\x1b")
            terminal.expect("Draft kept")
            terminal.stop()
            terminal = Terminal(gateway.url, drafts)
            terminal.send("c")
            terminal.expect(draft)
            terminal.expect(second_line)
            terminal.send("\r")
            wait_state(gateway, terminal, lambda s: all(sum(m["text"] == line for m in s["messages"]) == 1 for line in (draft, second_line)))
            terminal.expect("2 message lines delivered")

            # Begin on the decision pane; composing must bring sources into view.
            terminal.send("\x1b[H j j \tr")
            terminal.expect("Decision title")
            terminal.expect("SELECTED CONTEXT")
            terminal.expect("3 sources")
            terminal.send("Keep deploy retries idempotent\r")
            terminal.expect("Decision and why")
            terminal.send("Reuse the original key.\nThree attempts with backoff.")
            terminal.send("\t")
            terminal.expect("Decision title")
            terminal.send("\t")
            terminal.expect("Three attempts with backoff.")
            terminal.send("\x0f")
            terminal.expect("ATTACH IMAGE")
            image_path = ROOT/"integration_tests/browser/fixtures/diagram.png"
            terminal.send(str(image_path)+"\r")
            terminal.send("Deployment flow for the retry policy\r")
            terminal.expect("Image added to this draft")
            terminal.expect("1 image(s) attached")
            terminal.capture("terminal-compose-80x24")
            terminal.resize(120, 36)
            terminal.expect("ROOMS")
            terminal.expect("SELECTED CONTEXT")
            terminal.capture("terminal-compose-120x36-ascii")

            # Pause only this isolated gateway to inspect a real pending request.
            os.kill(gateway.process.pid, signal.SIGSTOP)
            try:
                terminal.send("\r")
                terminal.expect("Saving decision")
                terminal.expect("Three attempts with backoff.")
                terminal.expect("SELECTED CONTEXT")
                terminal.capture("terminal-pending-120x36-ascii")
            finally:
                os.kill(gateway.process.pid, signal.SIGCONT)
            state = wait_state(gateway, terminal, lambda s: any(t["root"]["subject"] == "Keep deploy retries idempotent" for t in s["threads"]))
            root = next(t["root"] for t in state["threads"] if t["root"]["subject"] == "Keep deploy retries idempotent")
            assert len(root["source_ids"]) == 3
            terminal.expect("Decision saved")
            assert len(root["sources"]) == 3 and all(m["event_id"].startswith("irc-event:") for m in root["sources"])
            assert len(root["attachments"]) == 1
            terminal.send("m")
            terminal.expect("ATTACHMENTS")
            terminal.expect("Deployment flow for the retry policy")
            terminal.send("\r")
            terminal.expect("preview ready")
            terminal.resize(80,24)
            terminal.expect("Preview cancelled")
            terminal.send("\r")
            terminal.expect("preview ready")
            terminal.capture("terminal-media-80x24-ascii")
            assert b"38;2" not in terminal.raw and b"48;2" not in terminal.raw
            terminal.send("o")
            terminal.expect("Original saved on this device")
            originals = list((drafts.parent/"exports/media").glob("*.png"))
            assert len(originals)==1
            assert hashlib.sha256(originals[0].read_bytes()).hexdigest()==root["attachments"][0]["hash"]
            assert stat.S_IMODE(originals[0].stat().st_mode)==0o600
            terminal.send("\x1b")
            terminal.resize(120,36)
            terminal.send("aA terminal reply remains attached.\r")
            wait_state(gateway, terminal, lambda s: len(s["threads"][0]["replies"]) == 1)
            terminal.expect("Reply saved")

            # Reviewing or cancelling a handoff must not create one.
            terminal.send("h")
            terminal.expect("CONTINUE THIS DECISION")
            terminal.expect("Local phone simulator")
            assert not gateway.state()["handoffs"]
            terminal.send("\x1b")
            assert not gateway.state()["handoffs"]
            terminal.send("h\r")
            terminal.expect("LOCAL PHONE SIMULATOR")
            terminal.expect("/phone?ticket=")
            terminal.send("pTerminal simulator continuation.\r")
            wait_state(gateway, terminal, lambda s: len(s["threads"][0]["replies"]) == 2)
            terminal.expect("Reply saved")
            terminal.capture("terminal-resized-120x36-ascii")
            terminal.stop()

            terminal = Terminal(gateway.url, drafts, 120, 36, plain=False)
            terminal.send("m\r")
            terminal.expect("preview ready")
            terminal.capture("terminal-media-120x36-color")
            terminal.send("\x1b")
            terminal.send("\x1b[H j j ")
            terminal.expect("[saved]")
            terminal.expect("Keep deploy retries idempotent")
            terminal.capture("terminal-120x36")
            terminal.send("rKeep the decision context visible\rA new draft keeps selected sources in view.")
            terminal.expect("SELECTED CONTEXT")
            terminal.capture("terminal-compose-120x36")
            terminal.resize(80, 24)
            terminal.expect("SELECTED CONTEXT")
            terminal.expect("A new draft keeps selected sources in view.")
            terminal.capture("terminal-compose-80x24-color")
            terminal.send("\x1b")
            terminal.resize(120, 36)
            terminal.send("\t")
            terminal.expect("* DECISIONS")
            terminal.send("s")
            terminal.expect("ORIGINAL CONVERSATION")
            terminal.send("\x1b[6~")
            terminal.capture("terminal-sources-120x36")
            terminal.send("e")
            terminal.expect("Saved on this device:")
            terminal.capture("terminal-export-120x36")
            exported = list((drafts.parent/"exports").glob("*.md"))
            assert len(exported) == 1
            assert stat.S_IMODE(exported[0].stat().st_mode) == 0o600
            markdown = exported[0].read_text()
            assert root["id"] in markdown and "Terminal simulator continuation." in markdown
            assert "A terminal reply remains attached." in markdown
            assert "Context from #build-room" in markdown
            assert "Could that deploy twice?" in markdown and "idempotency key" in markdown
            assert root["attachments"][0]["hash"] in markdown
            assert root["attachments"][0]["locator"] not in markdown
            terminal.send("\x1b")
            terminal.send("/keep deploy\r")
            terminal.expect("Search: keep deploy")

            port = gateway.port
            terminal.send("cDraft through disconnect")
            gateway.stop()
            terminal.expect("Workspace offline")
            terminal.expect("Draft through disconnect")
            terminal.capture("terminal-offline-120x36")
            gateway = Gateway(data, port)
            terminal.pump(1.5)
            terminal.expect("Draft through disconnect")
            assert not any(m["text"] == "Draft through disconnect" for m in gateway.state()["messages"])
            terminal.send("\r")
            state = wait_state(gateway, terminal, lambda s: any(m["text"] == "Draft through disconnect" for m in s["messages"]))
            thread = next(t for t in state["threads"] if t["root"]["id"] == root["id"])
            assert len(thread["replies"]) == 2
            terminal.stop()
            journey = recording_journey(gateway, directory)
            gateway.stop()
            completion = [keyboard_completion(gateway, directory, 80, 24, True), keyboard_completion(gateway, directory, 120, 36, False)]
            report = {
                "result": "PASS",
                "sizes": ["80x24 ASCII + NO_COLOR", "resize to 120x36", "120x36 color", "80x24 color compose", "recording: 80x24 ASCII + NO_COLOR", "recording: 120x36 color"],
                "keyboard_completion": completion, "recording": journey, "root_id": root["id"], "sources": len(root["source_ids"]), "replies": len(thread["replies"]),
                "checks": ["ordinary compose keys", "cursor insertion", "explicit multiline chat", "draft restart", "selected context in composer", "decision title/body navigation", "pending draft visibility", "saved source markers", "network-scoped source IDs", "image upload and private persistence", "ASCII image preview and resize cancellation", "TrueColor image preview", "verified private original download", "reply", "handoff review/cancel/confirm", "phone simulator", "source scrolling", "private Markdown export", "search", "gateway disconnect/restart", "spindle record in a PTY", "recording list, private play, explicit confirm, save", "recording card at 80x24 ASCII/NO_COLOR and 120x36 color", "thread recording player", "attached recording no longer offered", "keyboard-only core task at 80x24 and 120x36", "Ctrl+C cleanup"],
            }
            (OUTPUT/"report.json").write_text(json.dumps(report, indent=2)+"\n")
            print(json.dumps(report, indent=2))
        finally:
            if terminal is not None:
                terminal.stop()
            gateway.stop()


if __name__=="__main__":
    main()
