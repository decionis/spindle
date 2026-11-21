//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/record"
)

const deadURL = "http://127.0.0.1:1" // nothing listens on port 1

type recEnv struct {
	stdio
	stdout, stderr *safeBuffer
	term           *fakeTerm
	temp           string
}

func newRecEnv(t *testing.T, in io.Reader) *recEnv {
	e := &recEnv{stdout: &safeBuffer{}, stderr: &safeBuffer{}, term: &fakeTerm{}, temp: t.TempDir()}
	e.stdio = stdio{In: in, Out: e.stdout, Err: e.stderr, InTerm: e.term, OutTerm: e.term, ErrIsTerminal: true, TempDir: e.temp}
	return e
}

// writeCast is what a fake Record does with cfg.Output.
func writeCast(t *testing.T, cfg record.Config, events ...cast.Event) {
	t.Helper()
	if _, err := cfg.Output.Write(castBytes(t, 80, 24, events...)); err != nil {
		t.Fatal(err)
	}
}

func TestCtrlBracketStopsTheRecordingAndIsNeverRecorded(t *testing.T) {
	pr, pw := io.Pipe()
	e := newRecEnv(t, pr)
	keep := filepath.Join(t.TempDir(), "kept.cast")
	// The shell echoes what it is typed, so "hi" is recorded. The stop key
	// must not reach the shell, so it cannot be echoed or recorded.
	e.Out = &safeBuffer{}
	display := e.Out.(*safeBuffer)
	done := make(chan error, 1)
	go func() {
		done <- runRecord(e.stdio, []string{"--url", deadURL, "--caption", "stop key", "--keep", keep, "--", "cat"})
	}()
	go func() {
		_, _ = pw.Write([]byte("hi"))
		for i := 0; i < 500 && !strings.Contains(display.String(), "hi"); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		_, _ = pw.Write([]byte("\x1d"))
	}()
	var err error
	select {
	case err = <-done:
	case <-time.After(20 * time.Second):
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
	if got := e.stderr.String(); !strings.Contains(got, record.StopCancelled.Message()) || !strings.Contains(got, "Ctrl+]") {
		t.Fatalf("stderr lacks the stop hint or reason:\n%s", got)
	}
	if e.term.isRaw() || e.term.restores < 1 {
		t.Fatalf("terminal left raw: raw=%v restores=%d", e.term.isRaw(), e.term.restores)
	}
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("boom in the copy loop") }

func TestTerminalIsRestoredOnEveryExitPath(t *testing.T) {
	fakeStops := func(ctx context.Context, cfg record.Config) (record.Result, error) {
		go func() { _, _ = io.Copy(io.Discard, cfg.Input) }()
		<-ctx.Done()
		return record.Result{Reason: record.StopCancelled}, nil
	}
	for _, tc := range []struct {
		name      string
		in        io.Reader
		rec       func(*recEnv) func(context.Context, record.Config) (record.Result, error)
		wantErr   string
		wantPanic bool
	}{
		{"stopped by the user", strings.NewReader("\x1d"), func(*recEnv) func(context.Context, record.Config) (record.Result, error) { return fakeStops }, "", false},
		{"command exited", strings.NewReader(""), func(e *recEnv) func(context.Context, record.Config) (record.Result, error) {
			return func(ctx context.Context, cfg record.Config) (record.Result, error) {
				if !e.term.isRaw() {
					return record.Result{}, errors.New("terminal was not raw while recording")
				}
				return record.Result{Reason: record.StopExited}, nil
			}
		}, "", false},
		{"error", strings.NewReader(""), func(*recEnv) func(context.Context, record.Config) (record.Result, error) {
			return func(context.Context, record.Config) (record.Result, error) {
				return record.Result{}, errors.New("record: start failed")
			}
		}, "start failed", false},
		{"panic in Record", strings.NewReader(""), func(*recEnv) func(context.Context, record.Config) (record.Result, error) {
			return func(context.Context, record.Config) (record.Result, error) { panic("boom") }
		}, "", true},
		{"panic reading the keyboard", panicReader{}, func(*recEnv) func(context.Context, record.Config) (record.Result, error) {
			return func(ctx context.Context, cfg record.Config) (record.Result, error) {
				_, _ = cfg.Input.Read(make([]byte, 8)) // the copy loop's read
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
					return record.Result{}, errors.New("the panic did not stop the recording")
				}
				return record.Result{Reason: record.StopCancelled}, nil
			}
		}, "panic", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newRecEnv(t, tc.in)
			e.Record = tc.rec(e)
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil != tc.wantPanic {
						t.Fatalf("panic = %v, want panic %v", r, tc.wantPanic)
					}
				}()
				err = runRecord(e.stdio, []string{"--url", deadURL, "--caption", "x"})
			}()
			if e.term.makeRaw != 1 || e.term.restores != 1 || e.term.isRaw() {
				t.Fatalf("makeRaw=%d restores=%d raw=%v", e.term.makeRaw, e.term.restores, e.term.isRaw())
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestUnreachableGatewayKeepsThePrivateFileAndSaysHowToUploadLater(t *testing.T) {
	events := func(t *testing.T) func(context.Context, record.Config) (record.Result, error) {
		return func(ctx context.Context, cfg record.Config) (record.Result, error) {
			writeCast(t, cfg, out(0.1, "hello\r\n"))
			return record.Result{Reason: record.StopExited, OutputBytes: 7}, nil
		}
	}
	t.Run("temp file", func(t *testing.T) {
		e := newRecEnv(t, strings.NewReader(""))
		e.Record = events(t)
		err := runRecord(e.stdio, []string{"--url", deadURL, "--caption", "my demo", "--", "true"})
		if err == nil {
			t.Fatal("upload to a dead gateway reported success")
		}
		files, _ := filepath.Glob(filepath.Join(e.temp, "*"))
		if len(files) != 1 {
			t.Fatalf("temp files = %v", files)
		}
		st, serr := os.Stat(files[0])
		if serr != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v, %v", st.Mode(), serr)
		}
		msg := e.stderr.String()
		if !strings.Contains(msg, files[0]) || !strings.Contains(msg, "spindle record --upload "+files[0]+" --caption 'my demo'") {
			t.Fatalf("stderr does not say how to upload later:\n%s", msg)
		}
		if !strings.Contains(err.Error(), "no Spindle gateway is running") {
			t.Fatalf("the error lacks the unreachable explanation: %v", err)
		}
	})
	t.Run("keep file", func(t *testing.T) {
		e := newRecEnv(t, strings.NewReader(""))
		e.Record = events(t)
		keep := filepath.Join(t.TempDir(), "mine.cast")
		if err := runRecord(e.stdio, []string{"--url", deadURL, "--caption", "c", "--keep", keep}); err == nil {
			t.Fatal("upload to a dead gateway reported success")
		}
		st, err := os.Stat(keep)
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("keep file: %v %v", st, err)
		}
		if !strings.Contains(e.stderr.String(), "spindle record --upload "+keep+" --caption 'c'") {
			t.Fatalf("stderr:\n%s", e.stderr.String())
		}
		if left, _ := filepath.Glob(filepath.Join(e.temp, "*")); len(left) != 0 {
			t.Fatalf("--keep left a temp file too: %v", left)
		}
	})
}

func TestCaptionIsPromptedForWhenMissing(t *testing.T) {
	e := newRecEnv(t, strings.NewReader("typed caption\nignored later input"))
	e.Record = func(ctx context.Context, cfg record.Config) (record.Result, error) {
		writeCast(t, cfg, out(0.1, "x"))
		return record.Result{Reason: record.StopExited}, nil
	}
	_ = runRecord(e.stdio, []string{"--url", deadURL})
	msg := e.stderr.String()
	if !strings.Contains(msg, "Caption") || !strings.Contains(msg, "--caption 'typed caption'") {
		t.Fatalf("stderr:\n%s", msg)
	}
}

func TestIndicatorIsPrintedBeforeStartAndRefreshedOnlyWhenSafe(t *testing.T) {
	status := func(times ...time.Duration) func(context.Context, record.Config) (record.Result, error) {
		return func(ctx context.Context, cfg record.Config) (record.Result, error) {
			for _, el := range times {
				cfg.Status(record.Status{Elapsed: el, Remaining: record.MaxDuration - el})
			}
			writeCast(t, cfg, out(0.1, "x"))
			return record.Result{Reason: record.StopTimeLimit}, nil
		}
	}
	steps := []time.Duration{0, 400 * time.Millisecond, time.Second, 1500 * time.Millisecond, 2 * time.Second}

	t.Run("stdout is the recorded terminal", func(t *testing.T) {
		e := newRecEnv(t, strings.NewReader(""))
		e.Record = status(steps...)
		_ = runRecord(e.stdio, []string{"--url", deadURL, "--caption", "x"})
		got := e.stderr.String()
		want := record.FormatStatus(record.Status{Remaining: record.MaxDuration}, "Press Ctrl+] to stop.")
		if !strings.HasPrefix(got, want+"\n") {
			t.Fatalf("stderr does not start with the indicator %q:\n%q", want, got)
		}
		if strings.Contains(got, "\x1b") || strings.Count(got, "Recording  ") != 1 {
			t.Fatalf("the indicator was redrawn over the recorded screen:\n%q", got)
		}
		if !strings.Contains(got, record.StopTimeLimit.Message()) {
			t.Fatalf("no final reason:\n%q", got)
		}
	})
	t.Run("stdout is redirected", func(t *testing.T) {
		e := newRecEnv(t, strings.NewReader(""))
		e.OutTerm = nil
		e.Record = status(steps...)
		_ = runRecord(e.stdio, []string{"--url", deadURL, "--caption", "x"})
		got := e.stderr.String()
		// Once before the start, then at most once per second: at 1 s and 2 s.
		if n := strings.Count(got, "Recording  "); n != 3 {
			t.Fatalf("indicator drawn %d times, want 3:\n%q", n, got)
		}
		if !strings.Contains(got, "\r\x1b[2K") || !strings.Contains(got, "0:01 elapsed, 4:59 left") {
			t.Fatalf("no in-place refresh:\n%q", got)
		}
	})
}

func TestResizeIsForwardedWithinTheCastLimits(t *testing.T) {
	e := newRecEnv(t, strings.NewReader(""))
	sizes := make(chan record.Size, 1)
	e.Resize = func(context.Context, terminal) <-chan record.Size { return sizes }
	var got record.Size
	e.Record = func(ctx context.Context, cfg record.Config) (record.Result, error) {
		sizes <- record.Size{Cols: 500, Rows: 200}
		select {
		case got = <-cfg.Resize:
		case <-time.After(5 * time.Second):
			return record.Result{}, errors.New("no resize reached Record")
		}
		writeCast(t, cfg, out(0.1, "x"))
		return record.Result{Reason: record.StopExited}, nil
	}
	err := runRecord(e.stdio, []string{"--url", deadURL, "--caption", "x"})
	if got != (record.Size{Cols: 300, Rows: 100}) {
		t.Fatalf("resize = %+v, err %v", got, err)
	}
}

func TestUploadedHitsArePrintedAsPositionsOnly(t *testing.T) {
	base := startGateway(t)
	// Built at run time so this file holds no secret-shaped text.
	header := "-----BEGIN " + "RSA PRIVATE KEY-----"
	body := "MIIEowIBAAKCAQEA" + strings.Repeat("Zm9vYmFy", 8)
	secret := castBytes(t, 80, 24, out(0.1, "line one\r\n"), out(0.5, "line two\r\n"), out(1.0, header+"\r\n"+body+"\r\n"))
	clean := castBytes(t, 80, 24, out(0.1, "nothing to see\r\n"))

	upload := func(t *testing.T, data []byte) (stdout, stderr string, err error) {
		file := filepath.Join(t.TempDir(), "r.cast")
		if werr := os.WriteFile(file, data, 0o600); werr != nil {
			t.Fatal(werr)
		}
		e := newRecEnv(t, strings.NewReader(""))
		err = runRecord(e.stdio, []string{"--url", base, "--upload", file, "--caption", "demo"})
		return e.stdout.String(), e.stderr.String(), err
	}
	stdout, stderr, err := upload(t, secret)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !regexp.MustCompile(`Recording ID: \S+`).MatchString(stdout) {
		t.Fatalf("no recording ID:\n%s", stdout)
	}
	if !regexp.MustCompile(`1 possible secret at 00:01 \(line \d+\)\. Review before attaching\.`).MatchString(stdout) {
		t.Fatalf("hits not printed as positions:\n%s", stdout)
	}
	for _, s := range []string{header, body, "MIIEow", "Zm9vYmFy"} {
		if strings.Contains(stdout+stderr, s) {
			t.Fatalf("matched text %q was printed:\n%s%s", s, stdout, stderr)
		}
	}
	stdout, stderr, err = upload(t, clean)
	if err != nil || !strings.Contains(stdout, "No likely secrets found.") {
		t.Fatalf("clean upload: %v\n%s%s", err, stdout, stderr)
	}
}
