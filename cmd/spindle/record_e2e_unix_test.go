//go:build unix

package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// The whole path in one process: record `printf hello` under a real PTY,
// upload to the real gateway handler, then play the ID back as text.
func TestRecordUploadAndPlayEndToEnd(t *testing.T) {
	base := startGateway(t)
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skip("no PTY available:", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: 100, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	screen := &safeBuffer{}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			screen.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()

	term := fdTerminal(tty)
	if term == nil {
		t.Fatal("the PTY slave is not seen as a terminal")
	}
	stderr := &safeBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- runRecord(stdio{In: tty, Out: tty, Err: stderr, InTerm: term, OutTerm: term, ErrIsTerminal: true, TempDir: t.TempDir()},
			[]string{"--url", base, "--caption", "e2e hello", "--", "printf", "hello"})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("record: %v\nstderr: %s\nscreen: %q", err, stderr.String(), screen.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("record did not finish")
	}
	// The PTY reader runs on its own goroutine, so the scan line can land
	// after the ID line: wait for both, not just the first.
	var id string
	for i := 0; i < 500; i++ {
		out := screen.String()
		if m := regexp.MustCompile(`Recording ID: (\S+)`).FindStringSubmatch(out); m != nil && strings.Contains(out, "No likely secrets found.") {
			id = m[1]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" || !strings.Contains(screen.String(), "No likely secrets found.") {
		t.Fatalf("no recording ID or scan result on the terminal: %q", screen.String())
	}

	played := &safeBuffer{}
	if err := runPlay(stdio{Out: played, Err: &safeBuffer{}}, []string{"--text", "--url", base, id}); err != nil {
		t.Fatal(err)
	}
	if got := played.String(); !strings.Contains(got, "hello") || strings.ContainsRune(got, 0x1b) {
		t.Fatalf("play --text printed %q", got)
	}
}
