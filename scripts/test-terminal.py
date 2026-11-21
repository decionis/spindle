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
            report = {
                "result": "PASS",
                "sizes": ["80x24 ASCII + NO_COLOR", "resize to 120x36", "120x36 color", "80x24 color compose"],
                "root_id": root["id"], "sources": len(root["source_ids"]), "replies": len(thread["replies"]),
                "checks": ["ordinary compose keys", "cursor insertion", "explicit multiline chat", "draft restart", "selected context in composer", "decision title/body navigation", "pending draft visibility", "saved source markers", "network-scoped source IDs", "image upload and private persistence", "ASCII image preview and resize cancellation", "TrueColor image preview", "verified private original download", "reply", "handoff review/cancel/confirm", "phone simulator", "source scrolling", "private Markdown export", "search", "gateway disconnect/restart", "Ctrl+C cleanup"],
            }
            (OUTPUT/"report.json").write_text(json.dumps(report, indent=2)+"\n")
            print(json.dumps(report, indent=2))
        finally:
            if terminal is not None:
                terminal.stop()
            gateway.stop()


if __name__=="__main__":
    main()
