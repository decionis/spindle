package hub_test

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/hub"
	"spindle.local/spindle/internal/termshare/screen"
)

// ---- fake clock -----------------------------------------------------------

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	tickers []*fakeTicker
}

type fakeTicker struct {
	c    chan time.Time
	stop chan struct{}
	once sync.Once
}

func (t *fakeTicker) C() <-chan time.Time { return t.c }
func (t *fakeTicker) Stop()               { t.once.Do(func() { close(t.stop) }) }

func newFakeClock() *fakeClock { return &fakeClock{now: time.Unix(1_700_000_000, 0)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTicker(time.Duration) hub.Ticker {
	t := &fakeTicker{c: make(chan time.Time), stop: make(chan struct{})}
	c.mu.Lock()
	c.tickers = append(c.tickers, t)
	c.mu.Unlock()
	return t
}

// Advance moves time forward and delivers two ticks to every ticker. The
// channels are unbuffered, so when Advance returns, the receiver has finished
// handling the first tick.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	ts := append([]*fakeTicker(nil), c.tickers...)
	c.mu.Unlock()
	for _, t := range ts {
		for range 2 {
			select {
			case t.c <- now:
			case <-t.stop:
			case <-time.After(time.Second):
			}
		}
	}
}

// ---- fake screen ----------------------------------------------------------

type fakeScreen struct {
	mu      sync.Mutex
	got     []byte
	gate    chan struct{} // when non-nil, Write blocks until it is closed
	frames  int
	closed  bool
	started chan struct{}
	once    sync.Once
}

func (s *fakeScreen) Write(p []byte) {
	s.once.Do(func() {
		if s.started != nil {
			close(s.started)
		}
	})
	if s.gate != nil {
		<-s.gate
	}
	s.mu.Lock()
	s.got = append(s.got, p...)
	s.mu.Unlock()
}
func (s *fakeScreen) Resize(int, int) {}
func (s *fakeScreen) Frame() screen.Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frames++
	return screen.Frame{Cols: 80, Rows: 24, Lines: []screen.Line{{{Text: strings.Repeat("x", len(s.got)%70)}}}}
}
func (s *fakeScreen) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}
func (s *fakeScreen) written() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.got...)
}

// ---- helpers --------------------------------------------------------------

func realShare(t *testing.T) *hub.Share {
	t.Helper()
	s := hub.New(hub.Config{Cols: 80, Rows: 24})
	t.Cleanup(func() { s.Stop("test over"); s.Wait() })
	return s
}

func next(t *testing.T, v *hub.Viewer, within time.Duration) hub.Message {
	t.Helper()
	select {
	case m, ok := <-v.Messages():
		if !ok {
			t.Fatal("viewer channel closed")
		}
		return m
	case <-time.After(within):
		t.Fatal("no message in time")
	}
	return hub.Message{}
}

func join(t *testing.T, s *hub.Share) *hub.Viewer {
	t.Helper()
	v, err := s.Join()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !cond() {
		if time.Now().After(end) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func isStopped(err error) (*hub.StoppedError, bool) {
	var se *hub.StoppedError
	return se, errors.As(err, &se)
}

// ---- tests ----------------------------------------------------------------

func TestFiveViewersReceiveFramesAndSixthIsRefused(t *testing.T) {
	s := realShare(t)
	var vs []*hub.Viewer
	for range hub.MaxViewers {
		vs = append(vs, join(t, s))
	}
	_, err := s.Join()
	var full *hub.FullError
	if !errors.As(err, &full) || full.Max != 5 {
		t.Fatalf("sixth Join error = %v, want *FullError{Max:5}", err)
	}
	if s.Audience() != 5 {
		t.Fatalf("audience = %d", s.Audience())
	}
	if err := s.Write([]byte("hello world\r\n")); err != nil {
		t.Fatal(err)
	}
	for i, v := range vs {
		deadline := time.After(2 * time.Second)
		for seen := false; !seen; {
			select {
			case m := <-v.Messages():
				if m.Kind == hub.KindFrame && strings.Contains(m.Frame.Text(), "hello world") {
					seen = true
				}
			case <-deadline:
				t.Fatalf("viewer %d never saw the text", i)
			}
		}
	}
	vs[0].Leave()
	if _, err := s.Join(); err != nil {
		t.Fatalf("Join after Leave: %v", err)
	}
}

func TestViewerHasNoPathToPublisher(t *testing.T) {
	typ := reflect.TypeOf(&hub.Viewer{})
	var names []string
	for i := range typ.NumMethod() {
		names = append(names, typ.Method(i).Name)
	}
	if strings.Join(names, ",") != "Leave,Messages" {
		t.Fatalf("Viewer methods = %v, want only Leave and Messages", names)
	}
	for i := range typ.Elem().NumField() {
		if f := typ.Elem().Field(i); f.IsExported() {
			t.Fatalf("Viewer has exported field %s", f.Name)
		}
		if typ.Elem().Field(i).Type == reflect.TypeOf(&hub.Share{}) {
			t.Fatal("Viewer holds the Share")
		}
	}
}

func TestStopEndsAllViewersWithin1sAndWritesFail(t *testing.T) {
	s := realShare(t)
	var vs []*hub.Viewer
	for range 5 {
		vs = append(vs, join(t, s))
	}
	start := time.Now()
	s.Stop("owner stopped")
	for i, v := range vs {
		deadline := time.After(time.Second)
		for done := false; !done; {
			select {
			case m, ok := <-v.Messages():
				if !ok {
					t.Fatalf("viewer %d: channel closed without ended notice", i)
				}
				if m.Kind == hub.KindEnded {
					if m.Reason != "owner stopped" {
						t.Fatalf("reason = %q", m.Reason)
					}
					done = true
				}
			case <-deadline:
				t.Fatalf("viewer %d not ended in 1s", i)
			}
		}
		if _, ok := <-v.Messages(); ok {
			t.Fatalf("viewer %d: channel open after ended", i)
		}
	}
	if time.Since(start) > time.Second {
		t.Fatal("took over 1s")
	}
	if _, ok := isStopped(s.Write([]byte("x"))); !ok {
		t.Fatal("Write after Stop must fail with *StoppedError")
	}
	if _, ok := isStopped(s.Resize(10, 10)); !ok {
		t.Fatal("Resize after Stop must fail with *StoppedError")
	}
	if _, err := s.Join(); err == nil {
		t.Fatal("Join after Stop must fail")
	} else if se, ok := isStopped(err); !ok || se.Reason != "owner stopped" {
		t.Fatalf("Join error = %v", err)
	}
	s.Stop("second reason")
	if s.Reason() != "owner stopped" {
		t.Fatalf("first reason must win, got %q", s.Reason())
	}
}

func TestStalledViewerDoesNotSlowOthers(t *testing.T) {
	s := realShare(t)
	stalled := join(t, s)
	var active []*hub.Viewer
	counts := make([]int, 4)
	for range 4 {
		active = append(active, join(t, s))
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i, v := range active {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case m := <-v.Messages():
					if m.Kind == hub.KindFrame {
						counts[i]++
					}
				case <-stop:
					return
				}
			}
		}()
	}
	var maxWrite time.Duration
	end := time.Now().Add(2 * time.Second)
	for n := 0; time.Now().Before(end); n++ {
		t0 := time.Now()
		if err := s.Write([]byte("line " + strings.Repeat("y", n%40) + "\r\n")); err != nil {
			t.Fatal(err)
		}
		maxWrite = max(maxWrite, time.Since(t0))
		time.Sleep(time.Millisecond)
	}
	close(stop)
	wg.Wait()
	if maxWrite > 200*time.Millisecond {
		t.Fatalf("a publisher write took %v", maxWrite)
	}
	for i, c := range counts {
		if c < 25 { // 2 s at 20/s is about 40
			t.Fatalf("active viewer %d got %d frames", i, c)
		}
	}
	// The stalled viewer never read; its queue holds at most 32 messages.
	if n := len(stalled.Messages()); n > hub.ViewerQueue {
		t.Fatalf("stalled queue holds %d", n)
	}
	m := next(t, stalled, time.Second)
	if m.Kind != hub.KindSkipped {
		t.Fatalf("first message after stall = %v, want skipped", m.Kind)
	}
	m = next(t, stalled, time.Second)
	if m.Kind != hub.KindFrame {
		t.Fatalf("second message = %v, want frame", m.Kind)
	}
	if !strings.Contains(m.Frame.Text(), "line") {
		t.Fatalf("frame after skip is not current: %q", m.Frame.Text())
	}
	// Drain: from here on only frames until a new overflow, and no second skip is pending.
	for len(stalled.Messages()) > 0 {
		if m := <-stalled.Messages(); m.Kind == hub.KindSkipped {
			t.Fatal("a second skipped notice for one overflow")
		}
	}
}

func TestFrameRateAtMost20PerSecond(t *testing.T) {
	// Frames are paced by the ticker, so the test drives a fake clock one
	// FrameInterval at a time. Each step writes output in one chunk, waits
	// (real-time deadline) until a frame shows that chunk, and only then moves
	// fake time on. The property is the upper bound: 1 s of fake time yields at
	// most 20 frames, plus one allowed for the join snapshot.
	clk := newFakeClock()
	s := hub.New(hub.Config{Cols: 80, Rows: 24, Clock: clk})
	t.Cleanup(func() { s.Stop("test over"); s.Wait() })
	v := join(t, s)
	if m := next(t, v, 10*time.Second); m.Kind != hub.KindFrame {
		t.Fatalf("first message kind %v, want the join frame", m.Kind)
	}
	steps := int(time.Second / hub.FrameInterval)
	frames := 0
	deadline := time.After(10 * time.Second)
	for i := range steps {
		marker := fmt.Sprintf("step %02d", i)
		out := strings.Repeat("fast output line\r\n", 4) + marker + "\r\n"
		if err := s.Write([]byte(out)); err != nil {
			t.Fatal(err)
		}
		// Advance(0) delivers ticks without moving fake time, so a slow
		// renderer cannot make the step longer than FrameInterval. A tick that
		// arrives before the renderer has taken the chunk produces no frame.
		for seen := false; !seen; {
			clk.Advance(0)
			for drained := false; !drained && !seen; {
				select {
				case m := <-v.Messages():
					if m.Kind == hub.KindFrame {
						frames++
						seen = strings.Contains(m.Frame.Text(), marker)
					}
				case <-s.Done():
					t.Fatalf("share stopped: %q", s.Reason())
				case <-deadline:
					t.Fatalf("no frame showing %q in time", marker)
				default:
					drained = true
				}
			}
			if !seen {
				time.Sleep(time.Millisecond)
			}
		}
		// The step's one interval elapses, with two ticks, and must not
		// produce a second frame because nothing new was written.
		clk.Advance(hub.FrameInterval)
	}
	// Collect anything still queued for the viewer.
	for drained := false; !drained; {
		select {
		case m := <-v.Messages():
			if m.Kind == hub.KindFrame {
				frames++
			}
		default:
			drained = true
		}
	}
	if frames < 1 || frames > 21 {
		t.Fatalf("%d frames in 1 s of fake time, want 1..21", frames)
	}
	if frames != steps {
		t.Fatalf("%d frames for %d ticked intervals, want one each", frames, steps)
	}
}

func TestFiveMinuteLimit(t *testing.T) {
	clk := newFakeClock()
	s := hub.New(hub.Config{Cols: 80, Rows: 24, Clock: clk})
	t.Cleanup(func() { s.Stop("test over"); s.Wait() })
	v := join(t, s)
	clk.Advance(4*time.Minute + 59*time.Second)
	select {
	case <-s.Done():
		t.Fatal("stopped before 5 minutes")
	default:
	}
	clk.Advance(time.Second)
	select {
	case <-s.Done():
	case <-time.After(time.Second):
		t.Fatal("not stopped at 5 minutes")
	}
	if s.Reason() != "The 5-minute limit was reached." {
		t.Fatalf("reason = %q", s.Reason())
	}
	for {
		m := next(t, v, time.Second)
		if m.Kind == hub.KindEnded {
			if m.Reason != "The 5-minute limit was reached." {
				t.Fatalf("viewer reason = %q", m.Reason)
			}
			break
		}
	}
}

func TestElapsedIsOnEveryMessage(t *testing.T) {
	clk := newFakeClock()
	s := hub.New(hub.Config{Cols: 80, Rows: 24, Clock: clk})
	t.Cleanup(func() { s.Stop("test over"); s.Wait() })
	clk.Advance(83 * time.Second)
	v := join(t, s)
	m := next(t, v, time.Second)
	if m.Kind != hub.KindFrame || m.Elapsed != 83*time.Second {
		t.Fatalf("first message = %+v, want a frame at 83s", m)
	}
}

func TestLateJoinerGetsCurrentFrameFirst(t *testing.T) {
	s := realShare(t)
	if err := s.Write([]byte("already on screen\r\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	v := join(t, s)
	m := next(t, v, time.Second)
	if m.Kind != hub.KindFrame || !strings.Contains(m.Frame.Text(), "already on screen") {
		t.Fatalf("first message = %+v", m)
	}
}

func TestRenderDeadlineStopsShare(t *testing.T) {
	clk := newFakeClock()
	scr := &fakeScreen{gate: make(chan struct{}), started: make(chan struct{})}
	s := hub.New(hub.Config{Cols: 80, Rows: 24, Clock: clk, NewScreen: func(int, int) screen.Screen { return scr }})
	t.Cleanup(func() {
		select {
		case <-scr.gate:
		default:
			close(scr.gate)
		}
		s.Stop("test over")
		s.Wait()
	})
	v := join(t, s)
	if err := s.Write([]byte("stuck")); err != nil {
		t.Fatal(err)
	}
	<-scr.started
	clk.Advance(1900 * time.Millisecond)
	select {
	case <-s.Done():
		t.Fatal("stopped before 2 s")
	default:
	}
	if err := s.Write([]byte("more")); err != nil {
		t.Fatalf("write before the deadline must be accepted: %v", err)
	}
	clk.Advance(200 * time.Millisecond)
	select {
	case <-s.Done():
	case <-time.After(time.Second):
		t.Fatal("not stopped after 2 s behind")
	}
	if s.Reason() != "Sharing could not keep up." {
		t.Fatalf("reason = %q", s.Reason())
	}
	for {
		m := next(t, v, time.Second)
		if m.Kind == hub.KindEnded {
			if m.Reason != "Sharing could not keep up." {
				t.Fatalf("viewer reason = %q", m.Reason)
			}
			break
		}
	}
	if _, ok := isStopped(s.Write([]byte("x"))); !ok {
		t.Fatal("write after deadline stop must fail")
	}
	close(scr.gate)
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not exit after the screen returned")
	}
	if got := string(scr.written()); !strings.HasPrefix(got, "stuck") {
		t.Fatalf("screen got %q", got)
	}
	scr.mu.Lock()
	closed := scr.closed
	scr.mu.Unlock()
	if !closed {
		t.Fatal("screen not closed")
	}
}

func TestHeavyLineFeedStreamStopsShare(t *testing.T) {
	clk := newFakeClock()
	s := hub.New(hub.Config{Cols: 300, Rows: 100, Clock: clk})
	t.Cleanup(func() { s.Stop("test over"); s.Wait() })
	// 1 KiB of line feeds at 300x100 costs the emulator 0.12 s (about 1.3 s
	// under -race); the share counts the time from enqueue to the frame.
	if err := s.Write([]byte(strings.Repeat("\n", 1<<10))); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	clk.Advance(100 * time.Millisecond) // frame tick: the emulator starts the heavy work
	clk.Advance(1800 * time.Millisecond)
	select {
	case <-s.Done():
		t.Fatal("stopped before 2 s")
	default:
	}
	clk.Advance(200 * time.Millisecond)
	select {
	case <-s.Done():
	case <-time.After(time.Second):
		t.Fatal("heavy stream did not stop the share")
	}
	if s.Reason() != "Sharing could not keep up." {
		t.Fatalf("reason = %q", s.Reason())
	}
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("render worker kept running after Stop")
	}
}

func TestNormalStreamIsNotStopped(t *testing.T) {
	clk := newFakeClock()
	s := hub.New(hub.Config{Cols: 80, Rows: 24, Clock: clk})
	t.Cleanup(func() { s.Stop("test over"); s.Wait() })
	v, err := s.Join()
	if err != nil {
		t.Fatal(err)
	}
	last := "line " + strings.Repeat("z", 199%50)
	for i := range 200 {
		if err := s.Write([]byte("line " + strings.Repeat("z", i%50) + "\r\n")); err != nil {
			t.Fatal(err)
		}
	}
	// Let the renderer catch up before fake time moves. Advance(0) delivers
	// frame ticks without changing the clock, so no fake time passes while
	// output is pending, however slow the machine is. The wait ends on the
	// condition (a frame that shows the last line) or on a real deadline.
	deadline := time.After(10 * time.Second)
	for rendered := false; !rendered; {
		clk.Advance(0)
		for drained := false; !drained && !rendered; {
			select {
			case m := <-v.Messages():
				rendered = m.Kind == hub.KindFrame && strings.HasSuffix(m.Frame.Text(), last+"\n")
			case <-s.Done():
				t.Fatalf("normal stream stopped while rendering: %q", s.Reason())
			case <-deadline:
				t.Fatal("renderer did not show the last line in time")
			default:
				drained = true
			}
		}
		if !rendered {
			time.Sleep(time.Millisecond)
		}
	}
	// Nothing is pending now, so fake time far beyond RenderDeadline must not
	// stop the share.
	for range 10 {
		clk.Advance(500 * time.Millisecond)
	}
	select {
	case <-s.Done():
		t.Fatalf("normal stream stopped: %q", s.Reason())
	default:
	}
}

func TestInputQueueOverflowStopsInsteadOfDropping(t *testing.T) {
	scr := &fakeScreen{gate: make(chan struct{}), started: make(chan struct{})}
	s := hub.New(hub.Config{Cols: 80, Rows: 24, Clock: newFakeClock(), NewScreen: func(int, int) screen.Screen { return scr }})
	t.Cleanup(func() { close(scr.gate); s.Stop("test over"); s.Wait() })
	if err := s.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	<-scr.started
	chunk := make([]byte, 64<<10)
	var err error
	accepted := 1
	for accepted <= hub.MaxInputBytes+len(chunk) {
		if err = s.Write(chunk); err != nil {
			break
		}
		accepted += len(chunk)
	}
	se, ok := isStopped(err)
	if !ok {
		t.Fatalf("overflow must return *StoppedError, got %v", err)
	}
	if se.Reason != "Sharing could not keep up." {
		t.Fatalf("reason = %q", se.Reason)
	}
	if accepted > hub.MaxInputBytes+1 {
		t.Fatalf("accepted %d bytes, bound is %d", accepted, hub.MaxInputBytes)
	}
	select {
	case <-s.Done():
	default:
		t.Fatal("share not stopped after overflow")
	}
}

func TestNothingDroppedBeforeStop(t *testing.T) {
	scr := &fakeScreen{}
	s := hub.New(hub.Config{Cols: 80, Rows: 24, NewScreen: func(int, int) screen.Screen { return scr }})
	t.Cleanup(func() { s.Stop("test over"); s.Wait() })
	var want []byte
	for i := range 500 {
		p := []byte(strings.Repeat(string(rune('a'+i%26)), 1+i%97))
		want = append(want, p...)
		if err := s.Write(p); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, 2*time.Second, func() bool { return len(scr.written()) == len(want) })
	if string(scr.written()) != string(want) {
		t.Fatal("screen input differs from published bytes")
	}
}

func TestFramesStayInsideAllowlist(t *testing.T) {
	s := realShare(t)
	v := join(t, s)
	evil := "\x1b]52;c;c2VjcmV0\x07\x1b]8;;http://x\x07link\x1b]8;;\x07\x1b]0;title\x07\x1bPq#0;2;0;0;0\x1b\\" +
		"\x1b_Gf=100;AAAA\x1b\\\x1b[?1000h\x1b[6n\x07\x1b[1;31mred\x1b[0m \x1b[38;2;1;2;3mrgb\x1b[0m e\u0301 \u202e\r\n"
	for i := range 10 {
		if err := s.Write([]byte(evil)); err != nil {
			t.Fatal(err)
		}
		if i == 5 {
			if err := s.Resize(120, 30); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	n := 0
	for len(v.Messages()) > 0 {
		m := <-v.Messages()
		if m.Kind != hub.KindFrame {
			continue
		}
		n++
		if err := m.Frame.Validate(); err != nil {
			t.Fatalf("frame %d: %v", n, err)
		}
		txt := m.Frame.Text()
		for _, bad := range []string{"c2VjcmV0", "http://x", "title", "\x1b"} {
			if strings.Contains(txt, bad) {
				t.Fatalf("frame leaks %q", bad)
			}
		}
	}
	if n < 3 {
		t.Fatalf("only %d frames", n)
	}
}

func TestNoGoroutineLeakAfterStop(t *testing.T) {
	time.Sleep(50 * time.Millisecond)
	before := runtime.NumGoroutine()
	for range 3 {
		s := hub.New(hub.Config{Cols: 80, Rows: 24})
		var vs []*hub.Viewer
		for range 5 {
			vs = append(vs, join(t, s))
		}
		_ = s.Write([]byte("some output\r\n"))
		time.Sleep(60 * time.Millisecond)
		s.Stop("done")
		s.Wait()
		vs[0].Leave()
	}
	waitFor(t, 2*time.Second, func() bool { return runtime.NumGoroutine() <= before })
}
