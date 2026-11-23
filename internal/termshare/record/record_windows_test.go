//go:build windows

package record

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
)

// These tests need a real ConPTY (Windows 10 build 17763 or later). They run
// in the windows-latest CI job; they cannot run on a Unix machine.

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) Bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.b.Bytes()...)
}

func (s *safeBuffer) String() string { return string(s.Bytes()) }

// fakeClock only moves when a test calls Advance.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	tickers []*fakeTicker
}

type fakeTicker struct{ c chan time.Time }

func (t *fakeTicker) C() <-chan time.Time { return t.c }
func (t *fakeTicker) Stop()               {}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Unix(1_700_000_000, 0)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTicker(time.Duration) Ticker {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTicker{c: make(chan time.Time, 1)}
	c.tickers = append(c.tickers, t)
	return t
}

func (c *fakeClock) started() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.tickers) > 0
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	ts := append([]*fakeTicker(nil), c.tickers...)
	c.mu.Unlock()
	for _, t := range ts {
		select {
		case t.c <- now:
		default:
		}
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

type outcome struct {
	res Result
	err error
}

// launch runs Record in the background and returns where its result arrives.
func launch(ctx context.Context, cfg Config) <-chan outcome {
	done := make(chan outcome, 1)
	go func() {
		res, err := Record(ctx, cfg)
		done <- outcome{res, err}
	}()
	return done
}

func await(t *testing.T, done <-chan outcome, d time.Duration) outcome {
	t.Helper()
	select {
	case o := <-done:
		return o
	case <-time.After(d):
		t.Fatal("Record did not return")
		return outcome{}
	}
}

func readCast(t *testing.T, b *safeBuffer) *cast.File {
	t.Helper()
	f, err := cast.Read(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatalf("cast.Read: %v\nfile: %.300q", err, b.String())
	}
	return f
}

func outputText(f *cast.File) string {
	var s strings.Builder
	for _, e := range f.Events {
		if e.Code == "o" {
			s.WriteString(e.Data)
		}
	}
	return s.String()
}

func baseConfig(file, display *safeBuffer, clk Clock, command string, args ...string) Config {
	return Config{Command: command, Args: args, Cols: 80, Rows: 24, Output: file, Display: display, Clock: clk, KillGrace: 500 * time.Millisecond}
}

// slow keeps a command alive for about 30 seconds without printing.
var slow = []string{"powershell.exe", "-NoProfile", "-Command", "Start-Sleep -Seconds 30"}

func TestAvailableOnTheCIRunner(t *testing.T) {
	if err := Available(); err != nil {
		t.Fatalf("Available() = %v; the runner must be Windows 10 build 17763 or later", err)
	}
}

func TestShortCommandsOutputIsRecordedThroughConPTY(t *testing.T) {
	var file, display safeBuffer
	res, err := Record(context.Background(), baseConfig(&file, &display, nil, "cmd.exe", "/c", "echo spindle-conpty-ok"))
	if err != nil || res.Reason != StopExited {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	f := readCast(t, &file)
	if got := outputText(f); !strings.Contains(got, "spindle-conpty-ok") {
		t.Fatalf("recorded %q", got)
	}
	if !strings.Contains(display.String(), "spindle-conpty-ok") {
		t.Fatalf("display got %q", display.String())
	}
	if f.Header.Width != 80 || f.Header.Height != 24 {
		t.Fatalf("header size %dx%d", f.Header.Width, f.Header.Height)
	}
	if res.OutputBytes == 0 {
		t.Fatal("OutputBytes = 0")
	}
}

func TestNoCommandRunsComSpecAndExitsWhenTheShellExits(t *testing.T) {
	var file, display safeBuffer
	cfg := baseConfig(&file, &display, nil, "")
	cfg.Input = strings.NewReader("echo spindle-comspec\r\nexit\r\n")
	done := launch(context.Background(), cfg)
	o := await(t, done, 60*time.Second)
	if o.err != nil || o.res.Reason != StopExited {
		t.Fatalf("res=%+v err=%v\n%s", o.res, o.err, display.String())
	}
	if !strings.Contains(outputText(readCast(t, &file)), "spindle-comspec") {
		t.Fatalf("the default shell did not run the typed command: %q", display.String())
	}
}

func TestCancelStopsTheCommandAndReturns(t *testing.T) {
	var file, display safeBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := launch(ctx, baseConfig(&file, &display, nil, slow[0], slow[1:]...))
	time.Sleep(500 * time.Millisecond)
	cancel()
	o := await(t, done, 20*time.Second)
	if o.err != nil || o.res.Reason != StopCancelled {
		t.Fatalf("res=%+v err=%v", o.res, o.err)
	}
}

func TestOutputLimitStopsTheRecordingWithItsReason(t *testing.T) {
	var file, display safeBuffer
	script := "$s = 'z' * 78; for ($i = 0; $i -lt 60000; $i++) { [Console]::Out.WriteLine($s) }"
	done := launch(context.Background(), baseConfig(&file, &display, nil, "powershell.exe", "-NoProfile", "-Command", script))
	o := await(t, done, 120*time.Second)
	if o.err != nil || o.res.Reason != StopOutputLimit {
		t.Fatalf("res=%+v err=%v", o.res, o.err)
	}
	if o.res.OutputBytes > cast.MaxOutputBytes {
		t.Fatalf("OutputBytes = %d, over the %d limit", o.res.OutputBytes, cast.MaxOutputBytes)
	}
	readCast(t, &file) // the file is still a valid recording
}

func TestTimeLimitStopsTheRecordingOnAFakeClock(t *testing.T) {
	var file, display safeBuffer
	clk := newFakeClock()
	done := launch(context.Background(), baseConfig(&file, &display, clk, slow[0], slow[1:]...))
	eventually(t, "the recorder to start", clk.started)
	clk.Advance(MaxDuration)
	o := await(t, done, 20*time.Second)
	if o.err != nil || o.res.Reason != StopTimeLimit {
		t.Fatalf("res=%+v err=%v", o.res, o.err)
	}
	if o.res.Duration < MaxDuration {
		t.Fatalf("Duration = %v", o.res.Duration)
	}
}

func TestResizeIsRecordedAndOutOfRangeSizesAreIgnored(t *testing.T) {
	var file, display safeBuffer
	sizes := make(chan Size, 2)
	cfg := baseConfig(&file, &display, nil, slow[0], slow[1:]...)
	cfg.Resize = sizes
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := launch(ctx, cfg)
	time.Sleep(500 * time.Millisecond)
	sizes <- Size{Cols: cast.MaxCols + 1, Rows: 10}
	sizes <- Size{Cols: 100, Rows: 30}
	eventually(t, "the resize event", func() bool { return strings.Contains(file.String(), `"100x30"`) })
	cancel()
	if o := await(t, done, 20*time.Second); o.err != nil {
		t.Fatal(o.err)
	}
	var resizes []string
	for _, e := range readCast(t, &file).Events {
		if e.Code == "r" {
			resizes = append(resizes, e.Data)
		}
	}
	if len(resizes) != 1 || resizes[0] != "100x30" {
		t.Fatalf("resize events = %q, want [100x30]", resizes)
	}
}

func TestNeitherInputNorEnvironmentIsRecorded(t *testing.T) {
	var file, display safeBuffer
	cfg := baseConfig(&file, &display, nil, "cmd.exe", "/c", "echo done")
	cfg.Env = []string{"SystemRoot=C:\\Windows", "SPINDLE_SECRET_PROBE=hunter2-env"}
	cfg.Input = strings.NewReader("hunter2-typed")
	if _, err := Record(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(file.Bytes(), []byte("hunter2")) {
		t.Fatalf("input or environment reached the recording: %.300q", file.String())
	}
}

func TestNoRecordingRunsWithoutAFile(t *testing.T) {
	var display safeBuffer
	cfg := Config{Command: "cmd.exe", Args: []string{"/c", "echo spindle-share"}, Cols: 80, Rows: 24, NoRecording: true, Display: &display}
	res, err := Record(context.Background(), cfg)
	if err != nil || res.Reason != StopExited || res.OutputBytes != 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if !strings.Contains(display.String(), "spindle-share") {
		t.Fatalf("display got %q", display.String())
	}
}

func TestMissingCommandIsAnErrorThatNamesIt(t *testing.T) {
	var file, display safeBuffer
	_, err := Record(context.Background(), baseConfig(&file, &display, nil, "spindle-no-such-command.exe"))
	if err == nil || !strings.Contains(err.Error(), "spindle-no-such-command.exe") {
		t.Fatalf("err = %v", err)
	}
}
