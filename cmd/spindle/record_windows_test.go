//go:build windows

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/record"
)

// These run a real ConPTY, so they run only on Windows (the windows-latest
// CI job).

const winDeadURL = "http://127.0.0.1:1" // nothing listens on port 1

type winEnv struct {
	stdio
	stdout, stderr *safeBuffer
	term           *fakeTerm
}

func newWinEnv(t *testing.T, in io.Reader) *winEnv {
	e := &winEnv{stdout: &safeBuffer{}, stderr: &safeBuffer{}, term: &fakeTerm{}}
	e.stdio = stdio{In: in, Out: e.stdout, Err: e.stderr, InTerm: e.term, OutTerm: e.term, ErrIsTerminal: true, TempDir: t.TempDir()}
	return e
}

func TestRecordShortCommandOnWindowsKeepsItsOutput(t *testing.T) {
	e := newWinEnv(t, strings.NewReader(""))
	keep := filepath.Join(t.TempDir(), "kept.cast")
	err := runRecord(e.stdio, []string{"--url", winDeadURL, "--caption", "short", "--keep", keep, "--", "cmd.exe", "/c", "echo spindle-win-ok"})
	if err == nil {
		t.Fatal("expected the upload to the dead gateway to fail")
	}
	data, rerr := os.ReadFile(keep)
	if rerr != nil {
		t.Fatal(rerr)
	}
	f, rerr := cast.Read(bytes.NewReader(data))
	if rerr != nil {
		t.Fatal(rerr)
	}
	var text strings.Builder
	for _, ev := range f.Events {
		text.WriteString(ev.Data)
	}
	if !strings.Contains(text.String(), "spindle-win-ok") {
		t.Fatalf("recorded %q", text.String())
	}
	if got := e.stderr.String(); !strings.Contains(got, record.StopExited.Message()) {
		t.Fatalf("stderr lacks the stop reason:\n%s", got)
	}
}

func TestCtrlBracketStopsTheRecordingOnWindowsAndIsNeverRecorded(t *testing.T) {
	pr, pw := io.Pipe()
	e := newWinEnv(t, pr)
	keep := filepath.Join(t.TempDir(), "kept.cast")
	display := &safeBuffer{}
	e.Out = display
	done := make(chan error, 1)
	go func() {
		done <- runRecord(e.stdio, []string{"--url", winDeadURL, "--caption", "stop key", "--keep", keep, "--", "cmd.exe"})
	}()
	go func() {
		// Wait for the shell's prompt (it ends in ">") before typing.
		winWaitFor(func() bool { return strings.Contains(display.String(), ">") })
		mark := len(display.String())
		_, _ = pw.Write([]byte("hi"))
		winWaitFor(func() bool { return strings.Contains(display.String()[min(mark, len(display.String())):], "hi") })
		_, _ = pw.Write([]byte("\x1d"))
	}()
	var err error
	select {
	case err = <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("Ctrl+] did not stop the recording")
	}
	if err == nil {
		t.Fatal("expected the upload to the dead gateway to fail")
	}
	data, rerr := os.ReadFile(keep)
	if rerr != nil {
		t.Fatal(rerr)
	}
	f, rerr := cast.Read(bytes.NewReader(data))
	if rerr != nil {
		t.Fatal(rerr)
	}
	var text strings.Builder
	for _, ev := range f.Events {
		text.WriteString(ev.Data)
	}
	if !strings.Contains(text.String(), "hi") {
		t.Fatalf("the typed text is terminal output and should be recorded: %q", text.String())
	}
	if strings.ContainsRune(text.String(), 0x1d) || strings.Contains(text.String(), "^]") || bytes.Contains(data, []byte(`\u001d`)) {
		t.Fatalf("the stop key reached the recording: %q", data)
	}
	if got := e.stderr.String(); !strings.Contains(got, record.StopCancelled.Message()) {
		t.Fatalf("stderr lacks the stop reason:\n%s", got)
	}
	if e.term.isRaw() || e.term.restores < 1 {
		t.Fatalf("terminal left raw: raw=%v restores=%d", e.term.isRaw(), e.term.restores)
	}
}

func TestRecordingStartsAtTheConsoleSize(t *testing.T) {
	e := newWinEnv(t, strings.NewReader(""))
	e.term.cols, e.term.rows = 100, 30
	if c, r := recordSize(e.stdio); c != 100 || r != 30 {
		t.Fatalf("recordSize = %dx%d", c, r)
	}
}

// winWaitFor polls cond until it holds or 30 s pass.
func winWaitFor(cond func() bool) {
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline) && !cond(); {
		time.Sleep(20 * time.Millisecond)
	}
}
