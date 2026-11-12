#!/usr/bin/env python3
"""Exercise the actual binary in a PTY and render its terminal cells safely.

Uses a fictional, isolated gateway. No Telegram or other external provider is
enabled. Captured escapes are interpreted by pyte, never replayed on the host.
"""
import codecs
import errno
import fcntl
import json
import os
from pathlib import Path
import pty
import re
import select
import signal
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
                match = re.search(rb'"workspace":\s*"(http://127\.0\.0\.1:(\d+))/app"', text)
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
        self.screen = pyte.Screen(width, height)
        self.stream = pyte.Stream(self.screen)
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
        self.expect("[LIVE]")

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
        image = Image.new("RGB", (self.width*cell_width+32, self.height*cell_height+32), "#101814")
        draw = ImageDraw.Draw(image)
        colors = {"default":"#d8e1db", "black":"#101814", "white":"#eeeeee", "green":"#9ab476", "yellow":"#dcca89", "magenta":"#c8b8ee", "cyan":"#83bfc2", "red":"#dd8980", "blue":"#90aeca"}
        for row in range(self.height):
            for column in range(self.width):
                char = self.screen.buffer[row][column]
                foreground = colors.get(char.fg, "#"+char.fg if re.fullmatch(r"[0-9a-fA-F]{6}",char.fg) else "#d8e1db")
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
        data=Path(directory)/"workspace"
        drafts=Path(directory)/"drafts.json"
        gateway=Gateway(data)
        terminal=None
        try:
            terminal=Terminal(gateway.url,drafts)
            terminal.expect("mira")
            terminal.capture("terminal-80x24")
            assert not any(c in terminal.text for c in "╭╮╰╯█")
            assert b"38;2" not in terminal.raw and b"48;2" not in terminal.raw
            terminal.send("c")
            draft="crha/ remain ordinary text"
            terminal.send(draft)
            terminal.expect(draft)
            terminal.send("\x1b")
            terminal.expect("Draft kept")
            terminal.stop()
            terminal=Terminal(gateway.url,drafts)
            terminal.send("c")
            terminal.expect(draft)
            terminal.send("\r")
            wait_state(gateway,terminal,lambda s:sum(m["text"]==draft for m in s["messages"])==1)
            terminal.send(" j r")
            terminal.expect("Decision title")
            terminal.send("Terminal demo decision\r")
            terminal.expect("Decision and why")
            terminal.send("Keep the original key across retries.\r")
            state=wait_state(gateway,terminal,lambda s:any(t["root"]["subject"]=="Terminal demo decision" for t in s["threads"]))
            root=next(t["root"] for t in state["threads"] if t["root"]["subject"]=="Terminal demo decision")
            terminal.expect("Decision resurrected")
            terminal.send("aA terminal reply remains attached.\r")
            wait_state(gateway,terminal,lambda s:len(s["threads"][0]["replies"])==1)
            terminal.send("h")
            terminal.expect("Phone simulator")
            terminal.send("pTerminal simulator continuation.\r")
            wait_state(gateway,terminal,lambda s:len(s["threads"][0]["replies"])==2)
            terminal.resize(120,36)
            terminal.expect("WORKSPACE")
            terminal.capture("terminal-resized-120x36-ascii")
            terminal.stop()
            terminal=Terminal(gateway.url,drafts,120,36,plain=False)
            terminal.send("\t")
            terminal.expect("* DECISIONS")
            terminal.expect("Terminal demo decision")
            terminal.capture("terminal-120x36")
            terminal.send("s")
            for _ in range(3):
                if "ORIGINAL CONVERSATION" in terminal.text:
                    break
                terminal.send("\x1b[6~")
            terminal.expect("ORIGINAL CONVERSATION")
            terminal.send("e")
            terminal.expect("Export:")
            with urllib.request.urlopen(gateway.url+"/api/export?id="+urllib.parse.quote(root["id"])) as response:
                markdown=response.read().decode()
            assert root["id"] in markdown and "Terminal simulator continuation." in markdown
            terminal.send("/terminal demo\r")
            terminal.expect("Terminal demo decision")
            port=gateway.port
            gateway.stop()
            terminal.expect("Workspace offline")
            terminal.send("cDraft through disconnect")
            terminal.expect("Draft through disconnect")
            gateway=Gateway(data,port)
            terminal.pump(1.5)
            terminal.expect("Draft through disconnect")
            terminal.send("\r")
            state=wait_state(gateway,terminal,lambda s:any(m["text"]=="Draft through disconnect" for m in s["messages"]))
            thread=next(t for t in state["threads"] if t["root"]["id"]==root["id"])
            assert len(thread["replies"])==2
            report={"result":"PASS","sizes":["80x24 ASCII + NO_COLOR","resize to 120x36","120x36 color"],"root_id":root["id"],"replies":len(thread["replies"]),"checks":["ordinary compose keys","draft restart","source selection","decision","reply","phone simulator","source scrolling","export","search","gateway disconnect/restart","Ctrl+C cleanup"]}
            (OUTPUT/"report.json").write_text(json.dumps(report,indent=2)+"\n")
            print(json.dumps(report,indent=2))
        finally:
            if terminal is not None:
                terminal.stop()
            gateway.stop()


if __name__=="__main__":
    main()
