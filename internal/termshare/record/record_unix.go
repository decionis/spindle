//go:build unix

package record

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"

	"spindle.local/spindle/internal/termshare/cast"
)

const (
	tick         = time.Second
	readSize     = 32 << 10
	drainTimeout = 500 * time.Millisecond // after exit, for output still in the PTY
	defaultGrace = 2 * time.Second
	reapTimeout  = 5 * time.Second

	coalesceWindow = 0.05 // seconds
	maxEvent       = 32 << 10
)

// sink copies PTY output to the user's terminal and the recording.
type sink struct {
	display io.Writer
	cw      *cast.Writer
	clock   Clock
	start   time.Time
	frozen  atomic.Bool // set when the recording is stopping: write nothing more

	mu       sync.Mutex
	split    utf8Splitter
	bytes    int // written to the recording
	pending  []byte
	pendingT float64
	limited  bool
	err      error
}

func (s *sink) stats() (n int, limited bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bytes, s.limited, s.err
}

// write handles one chunk read from the PTY and reports whether to go on.
func (s *sink) write(p []byte) bool {
	if s.frozen.Load() {
		return false
	}
	if s.display != nil {
		_, _ = s.display.Write(p) // best effort: a broken display must not end the recording
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.record(s.split.split(p))
}

func (s *sink) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.frozen.Load() {
		s.record(s.split.flush())
	}
}

// record queues text for the recording, truncating at the output limit. It
// reports whether more output may be recorded. Callers hold s.mu.
//
// Chunks that arrive within coalesceWindow of each other become one event,
// because every event costs about 20 bytes of file and the file is bounded.
func (s *sink) record(text string) bool {
	if s.cw == nil || text == "" {
		return true
	}
	if room := cast.MaxOutputBytes - s.bytes - len(s.pending); len(text) > room {
		text = cutUTF8(text, room)
		s.limited = true
	}
	t := s.clock.Now().Sub(s.start).Seconds()
	t = min(max(t, 0), cast.MaxDurationSec)
	if len(s.pending) > 0 && (t-s.pendingT >= coalesceWindow || len(s.pending)+len(text) > maxEvent) {
		s.flushPending()
	}
	if len(s.pending) == 0 {
		s.pendingT = t
	}
	s.pending = append(s.pending, text...)
	if s.bytes+len(s.pending) >= cast.MaxOutputBytes {
		s.limited = true
	}
	if s.limited {
		s.flushPending()
	}
	return !s.limited && s.err == nil
}

// flushPending writes the queued text as one event. Callers hold s.mu.
func (s *sink) flushPending() {
	text := string(s.pending)
	s.pending = s.pending[:0]
	for text != "" {
		err := s.cw.WriteOutput(s.pendingT, text)
		if err == nil {
			s.bytes += len(text)
			return
		}
		var le *cast.LimitError
		if !errors.As(err, &le) {
			s.err = err
			return
		}
		// The file (with JSON escaping and event overhead) is full before the
		// output limit: write what still fits, then stop.
		s.limited = true
		text = cutUTF8(text, len(text)/2)
	}
}

// resize records a window size change after the output that came before it.
// It reports whether the size was valid and recorded.
func (s *sink) resize(cols, rows int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frozen.Load() || s.limited || s.err != nil {
		return false
	}
	if s.cw == nil { // no recording: only the size limits apply
		return cols >= 1 && cols <= cast.MaxCols && rows >= 1 && rows <= cast.MaxRows
	}
	t := s.clock.Now().Sub(s.start).Seconds()
	t = min(max(t, s.pendingT), cast.MaxDurationSec)
	s.flushPending()
	if err := s.cw.WriteResize(t, cols, rows); err != nil {
		var le *cast.LimitError
		if errors.As(err, &le) && le.Limit == cast.LimitBytes {
			s.limited = true
		}
		return false
	}
	return true
}

// close writes any queued text. Call it once the copier has stopped.
func (s *sink) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushPending()
}

// cutUTF8 returns at most n bytes of s, ending on a rune boundary.
func cutUTF8(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Record runs the command in a new PTY until it exits, ctx is cancelled, 5
// minutes elapse or 2 MiB of output is recorded. When it returns, the child
// has exited (S1-S4).
func Record(ctx context.Context, cfg Config) (Result, error) {
	if cfg.NoRecording {
		if cfg.Output != nil {
			return Result{}, errors.New("record: NoRecording and an Output writer are both set")
		}
		if cfg.Cols < 1 || cfg.Cols > cast.MaxCols || cfg.Rows < 1 || cfg.Rows > cast.MaxRows {
			return Result{}, fmt.Errorf("record: terminal size %dx%d is outside 1..%dx1..%d", cfg.Cols, cfg.Rows, cast.MaxCols, cast.MaxRows)
		}
	} else if cfg.Output == nil {
		return Result{}, errors.New("record: no recording writer")
	}
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	if cfg.KillGrace <= 0 {
		cfg.KillGrace = defaultGrace
	}
	name, args := cfg.Command, cfg.Args
	if name == "" {
		name, args = defaultCommand(), nil
	}

	start := cfg.Clock.Now()
	var cw *cast.Writer // nil when there is no recording
	if !cfg.NoRecording {
		var err error
		cw, err = cast.NewWriter(cfg.Output, cast.Header{Version: 2, Width: cfg.Cols, Height: cfg.Rows, Timestamp: start.Unix()})
		if err != nil {
			return Result{}, fmt.Errorf("record: %w", err)
		}
	}

	cmd := exec.Command(name, args...)
	if cfg.Env != nil {
		cmd.Env = cfg.Env
	} else {
		cmd.Env = os.Environ()
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cfg.Cols), Rows: uint16(cfg.Rows)})
	if err != nil {
		return Result{}, fmt.Errorf("record: start %q: %w", name, err)
	}
	defer ptmx.Close()

	sk := &sink{display: cfg.Display, cw: cw, clock: cfg.Clock, start: start}
	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		buf := make([]byte, readSize)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 && !sk.write(buf[:n]) {
				return
			}
			if err != nil {
				sk.finish()
				return
			}
		}
	}()
	if cfg.Input != nil {
		go func() { _, _ = io.Copy(ptmx, cfg.Input) }()
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	resize := cfg.Resize
	tk := cfg.Clock.NewTicker(tick)
	defer tk.Stop()
	report := func() time.Duration {
		el := cfg.Clock.Now().Sub(start)
		if cfg.Status != nil {
			cfg.Status(Status{Elapsed: el, Remaining: max(MaxDuration-el, 0)})
		}
		return el
	}
	report()

	var reason StopReason
	var runErr error
	reaped := false
	ticks, out := tk.C(), outDone
	for reason == StopNone {
		select {
		case <-ctx.Done():
			reason = StopCancelled
		case <-ticks:
			if report() >= MaxDuration {
				reason = StopTimeLimit
			}
		case sz, ok := <-resize:
			if !ok {
				resize = nil
				break
			}
			// Record first: a size outside the cast limits is refused there and
			// must not be applied to the terminal either.
			if sk.resize(sz.Cols, sz.Rows) {
				_ = pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(sz.Cols), Rows: uint16(sz.Rows)})
			}
		case <-out:
			if _, limited, err := sk.stats(); limited {
				reason = StopOutputLimit
			} else if err != nil {
				reason, runErr = StopCancelled, fmt.Errorf("record: write recording: %w", err)
			}
			out = nil // end of output: keep waiting for the exit
		case <-exited:
			reason, reaped = StopExited, true
		}
	}
	end := cfg.Clock.Now()

	if reason == StopExited {
		// Let output still sitting in the PTY reach the recording.
		select {
		case <-outDone:
		case <-time.After(drainTimeout):
		}
	}
	sk.frozen.Store(true)
	if !reaped {
		if err := terminate(cmd, exited, cfg.KillGrace, ptmx); err != nil && runErr == nil {
			runErr = err
		}
	}
	_ = ptmx.Close()
	select {
	case <-outDone:
	case <-time.After(drainTimeout):
	}

	sk.close()
	n, _, werr := sk.stats()
	if werr != nil && runErr == nil {
		runErr = fmt.Errorf("record: write recording: %w", werr)
	}
	return Result{Duration: end.Sub(start), OutputBytes: n, Reason: reason}, runErr
}

// terminate hangs up the child's process group, then kills it after grace.
// It returns once the child has been reaped.
//
// The PTY master is closed right after the hangup, as a closing terminal
// would: a child blocked writing to a full PTY that nobody reads can only be
// reaped once the master is gone.
func terminate(cmd *exec.Cmd, exited <-chan error, grace time.Duration, master io.Closer) error {
	signal := func(sig syscall.Signal) {
		if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil {
			_ = cmd.Process.Signal(sig)
		}
	}
	signal(syscall.SIGHUP)
	_ = master.Close()
	select {
	case <-exited:
		return nil
	case <-time.After(grace):
	}
	signal(syscall.SIGKILL)
	select {
	case <-exited:
		return nil
	case <-time.After(reapTimeout):
		return errors.New("record: the command did not exit after SIGKILL")
	}
}
