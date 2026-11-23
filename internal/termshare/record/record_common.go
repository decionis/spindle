package record

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"spindle.local/spindle/internal/termshare/cast"
)

// Shared by the Unix (pty) and Windows (ConPTY) recorders.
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

// prepare checks cfg, fills in its defaults and starts the recording file.
// cw is nil when there is no recording.
func prepare(cfg Config) (Config, time.Time, *cast.Writer, error) {
	if cfg.NoRecording {
		if cfg.Output != nil {
			return cfg, time.Time{}, nil, errors.New("record: NoRecording and an Output writer are both set")
		}
		if cfg.Cols < 1 || cfg.Cols > cast.MaxCols || cfg.Rows < 1 || cfg.Rows > cast.MaxRows {
			return cfg, time.Time{}, nil, fmt.Errorf("record: terminal size %dx%d is outside 1..%dx1..%d", cfg.Cols, cfg.Rows, cast.MaxCols, cast.MaxRows)
		}
	} else if cfg.Output == nil {
		return cfg, time.Time{}, nil, errors.New("record: no recording writer")
	}
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	if cfg.KillGrace <= 0 {
		cfg.KillGrace = defaultGrace
	}
	start := cfg.Clock.Now()
	var cw *cast.Writer
	if !cfg.NoRecording {
		var err error
		cw, err = cast.NewWriter(cfg.Output, cast.Header{Version: 2, Width: cfg.Cols, Height: cfg.Rows, Timestamp: start.Unix()})
		if err != nil {
			return cfg, start, nil, fmt.Errorf("record: %w", err)
		}
	}
	return cfg, start, cw, nil
}
