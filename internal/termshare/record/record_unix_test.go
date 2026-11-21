//go:build unix

package record

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
)

// safeBuffer is a bytes.Buffer that tests can read while Record writes.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func (s *safeBuffer) Bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.b.Bytes()...)
}

// fakeClock is a Clock whose time only moves when a test calls Advance.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	tickers []*fakeTicker
}

type fakeTicker struct {
	c       chan time.Time
	stopped bool
}

func (t *fakeTicker) C() <-chan time.Time { return t.c }
func (t *fakeTicker) Stop()               { t.stopped = true }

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

func (c *fakeClock) tickerCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.tickers)
}

// Advance moves time forward and delivers one tick to each ticker.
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
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

type run struct {
	res     Result
	err     error
	file    safeBuffer
	display safeBuffer
}

func (r *run) cast(t *testing.T) *cast.File {
	t.Helper()
	f, err := cast.Read(bytes.NewReader(r.file.Bytes()))
	if err != nil {
		t.Fatalf("cast.Read: %v\nfile: %.300q", err, r.file.String())
	}
	return f
}

func (r *run) recordedText(t *testing.T) string {
	var b strings.Builder
	for _, e := range r.cast(t).Events {
		if e.Code == "o" {
			b.WriteString(e.Data)
		}
	}
	return b.String()
}

func baseConfig(r *run, clk Clock, args ...string) Config {
	return Config{
		Command:   args[0],
		Args:      args[1:],
		Cols:      80,
		Rows:      24,
		Display:   &r.display,
		Output:    &r.file,
		Clock:     clk,
		KillGrace: 200 * time.Millisecond,
	}
}

// start runs Record in the background and returns a function that waits for it.
func start(ctx context.Context, r *run, cfg Config) (wait func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.res, r.err = Record(ctx, cfg)
	}()
	return func() { <-done }
}

func processGone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

func pidFrom(t *testing.T, r *run) int {
	t.Helper()
	var pid int
	eventually(t, "child pid on the terminal", func() bool {
		for _, f := range strings.Fields(r.display.String()) {
			if n, err := strconv.Atoi(f); err == nil && n > 1 {
				pid = n
				return true
			}
		}
		return false
	})
	return pid
}

func TestCommandExit(t *testing.T) {
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", "echo hello-spindle")
	res, err := Record(context.Background(), cfg)
	r.res = res
	if err != nil {
		t.Fatal(err)
	}
	if res.Reason != StopExited {
		t.Fatalf("reason %v, want StopExited", res.Reason)
	}
	if !strings.Contains(r.recordedText(t), "hello-spindle") {
		t.Errorf("recording lacks the line: %q", r.recordedText(t))
	}
	if !strings.Contains(r.display.String(), "hello-spindle") {
		t.Errorf("user's terminal lacks the line: %q", r.display.String())
	}
	if res.OutputBytes != len(r.recordedText(t)) {
		t.Errorf("OutputBytes %d, recorded %d", res.OutputBytes, len(r.recordedText(t)))
	}
	if f := r.cast(t); f.Header.Width != 80 || f.Header.Height != 24 {
		t.Errorf("header %+v", f.Header)
	}
}

func TestSplitMultibyteAcrossReads(t *testing.T) {
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", `printf '\342\202'; sleep 0.3; printf '\254\n'`)
	res, err := Record(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reason != StopExited {
		t.Fatalf("reason %v", res.Reason)
	}
	if !strings.Contains(r.recordedText(t), "€") {
		t.Errorf("euro sign lost: %q", r.recordedText(t))
	}
}

func TestInvalidBytesStillGiveValidFile(t *testing.T) {
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", `printf 'a\377b\n'`)
	if _, err := Record(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if got := r.recordedText(t); !strings.HasPrefix(got, "a") || !strings.Contains(got, "b") {
		t.Errorf("got %q", got)
	}
}

func TestTimeLimit(t *testing.T) {
	clk := newFakeClock()
	var r run
	var mu sync.Mutex
	var seen []Status
	cfg := baseConfig(&r, clk, "sh", "-c", "echo $$; exec sleep 600")
	cfg.Status = func(s Status) {
		mu.Lock()
		seen = append(seen, s)
		mu.Unlock()
	}
	wait := start(context.Background(), &r, cfg)
	eventually(t, "recorder to start", func() bool { return clk.tickerCount() > 0 })
	pid := pidFrom(t, &r)

	clk.Advance(2 * time.Second)
	eventually(t, "a status at 2s", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, s := range seen {
			if s.Elapsed == 2*time.Second && s.Remaining == MaxDuration-2*time.Second {
				return true
			}
		}
		return false
	})
	mu.Lock()
	if seen[0].Elapsed != 0 || seen[0].Remaining != MaxDuration {
		t.Errorf("first status %+v", seen[0])
	}
	mu.Unlock()

	clk.Advance(MaxDuration)
	wait()
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.res.Reason != StopTimeLimit {
		t.Fatalf("reason %v, want StopTimeLimit", r.res.Reason)
	}
	if r.res.Duration < MaxDuration {
		t.Errorf("duration %v", r.res.Duration)
	}
	if !processGone(pid) {
		t.Errorf("child %d still exists", pid)
	}
	r.cast(t) // valid file, times within 5 minutes
}

func TestOutputLimit(t *testing.T) {
	cases := map[string]string{
		"plain":    `head -c 3000000 /dev/zero | tr '\0' a`,
		"newlines": `yes | head -c 3000000`,
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			var r run
			res, err := Record(context.Background(), baseConfig(&r, nil, "sh", "-c", script))
			if err != nil {
				t.Fatal(err)
			}
			if res.Reason != StopOutputLimit {
				t.Fatalf("reason %v, want StopOutputLimit", res.Reason)
			}
			f := r.cast(t)
			total := 0
			for _, e := range f.Events {
				total += len(e.Data)
			}
			if total > cast.MaxOutputBytes {
				t.Errorf("recording holds %d bytes, limit %d", total, cast.MaxOutputBytes)
			}
			if res.OutputBytes != total {
				t.Errorf("OutputBytes %d, file holds %d", res.OutputBytes, total)
			}
			if total < cast.MaxOutputBytes/2 {
				t.Errorf("stopped far below the limit: %d bytes", total)
			}
			if name == "plain" && total != cast.MaxOutputBytes {
				t.Errorf("plain output should reach the limit exactly, got %d", total)
			}
		})
	}
}

func TestNoEnvironmentInRecording(t *testing.T) {
	const marker = "SPINDLE_TEST_SECRET"
	const value = "hunter2-marker-value"
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", "true")
	cfg.Env = append([]string{marker + "=" + value}, "PATH=/usr/bin:/bin")
	if _, err := Record(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if s := r.file.String(); strings.Contains(s, marker) || strings.Contains(s, value) {
		t.Errorf("recording contains the environment: %q", s)
	}
}

func TestChildReceivesEnvironment(t *testing.T) {
	// Guards the test above: the marker really is in the child's environment.
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", `echo "got:$SPINDLE_TEST_SECRET"`)
	cfg.Env = []string{"SPINDLE_TEST_SECRET=xyz", "PATH=/usr/bin:/bin"}
	if _, err := Record(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.recordedText(t), "got:xyz") {
		t.Errorf("child did not get its environment: %q", r.recordedText(t))
	}
}

// With terminal echo on, the terminal driver echoes typed keys back as
// output, and that output is recorded like any other. Spindle never records
// input events: the cast writer rejects them. The test therefore turns echo
// off in the child (as a password prompt does), waits until that has taken
// effect, types a marker and checks that nothing of it reached the file.
func TestNoKeystrokesWhenEchoOff(t *testing.T) {
	const typed = "TYPED-SECRET-MARKER"
	in, inW := io.Pipe()
	defer inW.Close()
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", "stty -echo; echo READY; cat > /dev/null")
	cfg.Input = in
	ctx, cancel := context.WithCancel(context.Background())
	wait := start(ctx, &r, cfg)
	eventually(t, "child to turn echo off", func() bool { return strings.Contains(r.display.String(), "READY") })
	if _, err := inW.Write([]byte(typed + "\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	cancel()
	wait()
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.res.Reason != StopCancelled {
		t.Errorf("reason %v, want StopCancelled", r.res.Reason)
	}
	if strings.Contains(r.file.String(), typed) {
		t.Errorf("typed text found in recording: %q", r.file.String())
	}
	for _, e := range r.cast(t).Events {
		if e.Code != "o" && e.Code != "r" {
			t.Errorf("unexpected event code %q", e.Code)
		}
	}
	if strings.Contains(r.file.String(), `"i"`) {
		t.Errorf("input event in file")
	}
}

func TestKeystrokesReachTheChildAndEchoIsOutput(t *testing.T) {
	// Control for the test above: keys do reach the child, and with echo on
	// the terminal's echo of them is recorded as output, not as input.
	const typed = "ECHOED-MARKER"
	in, inW := io.Pipe()
	defer inW.Close()
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", "echo READY; cat > /dev/null")
	cfg.Input = in
	ctx, cancel := context.WithCancel(context.Background())
	wait := start(ctx, &r, cfg)
	eventually(t, "READY", func() bool { return strings.Contains(r.display.String(), "READY") })
	if _, err := inW.Write([]byte(typed + "\n")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "echo", func() bool { return strings.Contains(r.display.String(), typed) })
	cancel()
	wait()
	if !strings.Contains(r.recordedText(t), typed) {
		t.Errorf("echoed keys should be in the recording as output")
	}
	if strings.Contains(r.file.String(), `"i"`) {
		t.Errorf("input event in file")
	}
}

func TestStoppedByCaller(t *testing.T) {
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", "echo $$; exec sleep 600")
	ctx, cancel := context.WithCancel(context.Background())
	wait := start(ctx, &r, cfg)
	pid := pidFrom(t, &r)
	cancel()
	wait()
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.res.Reason != StopCancelled {
		t.Fatalf("reason %v, want StopCancelled", r.res.Reason)
	}
	if !processGone(pid) {
		t.Errorf("child %d still exists after Record returned", pid)
	}
}

func TestChildCleanupWhenHangupIsIgnored(t *testing.T) {
	var r run
	// The shell and its children ignore SIGHUP, so only SIGKILL stops them.
	script := `trap '' HUP; echo $$; while :; do sleep 1; done`
	cfg := baseConfig(&r, nil, "sh", "-c", script)
	ctx, cancel := context.WithCancel(context.Background())
	wait := start(ctx, &r, cfg)
	pid := pidFrom(t, &r)
	began := time.Now()
	cancel()
	wait()
	if r.err != nil {
		t.Fatal(r.err)
	}
	if !processGone(pid) {
		t.Errorf("child %d still exists after Record returned", pid)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("stop took %v", took)
	}
	eventually(t, "process group to disappear", func() bool {
		return errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH)
	})
}

func TestChildCleanupAfterOutputLimit(t *testing.T) {
	var r run
	cfg := baseConfig(&r, nil, "sh", "-c", `echo $$; yes`)
	wait := start(context.Background(), &r, cfg)
	wait()
	if r.res.Reason != StopOutputLimit {
		t.Fatalf("reason %v err %v", r.res.Reason, r.err)
	}
	if !processGone(pidFrom(t, &r)) {
		t.Errorf("child still exists after Record returned")
	}
}

func TestBadConfig(t *testing.T) {
	var r run
	cfg := baseConfig(&r, nil, "true")
	cfg.Cols = 0
	if _, err := Record(context.Background(), cfg); err == nil {
		t.Error("zero columns accepted")
	}
	cfg = baseConfig(&r, nil, "true")
	cfg.Cols = cast.MaxCols + 1
	if _, err := Record(context.Background(), cfg); err == nil {
		t.Error("oversized terminal accepted")
	}
	cfg = baseConfig(&r, nil, "true")
	cfg.Output = nil
	if _, err := Record(context.Background(), cfg); err == nil {
		t.Error("missing recording writer accepted")
	}
	cfg = baseConfig(&r, nil, "/nonexistent/spindle-command")
	if _, err := Record(context.Background(), cfg); err == nil {
		t.Error("missing command accepted")
	}
}

func TestDefaultCommandIsShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	var r run
	cfg := baseConfig(&r, nil, "x")
	cfg.Command = ""
	cfg.Args = nil
	in := strings.NewReader("echo from-default-shell\nexit\n")
	cfg.Input = in
	res, err := Record(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reason != StopExited || !strings.Contains(r.recordedText(t), "from-default-shell") {
		t.Errorf("reason %v text %q", res.Reason, r.recordedText(t))
	}
}
