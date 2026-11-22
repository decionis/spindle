// Package hub fans one live terminal share out to a few viewers (S13-S17).
//
// One publisher feeds terminal output bytes and resize events into a Share.
// A single goroutine owned by the share is the only code that touches the
// screen. Viewers receive rendered Frames from screen.Frame, never raw bytes,
// and the Viewer type has no method that reaches the publisher.
//
// The share protects itself in three ways:
//
//   - Each viewer has a queue of ViewerQueue messages. A viewer that is full
//     loses its queue and gets one "skipped" notice and the newest frame. It
//     never blocks the publisher or other viewers (S16).
//   - Input is queued by bytes (MaxInputBytes). If the screen falls more than
//     RenderDeadline behind the oldest unrendered input, or the queue would
//     overflow, the share stops with a reason. Input is never dropped silently.
//   - A share stops itself after TimeLimit (S14).
package hub

import (
	"fmt"
	"sync"
	"time"

	"spindle.local/spindle/internal/termshare/reason"
	"spindle.local/spindle/internal/termshare/screen"
)

// Limits (design.md, Limits).
const (
	MaxViewers     = 5
	ViewerQueue    = 32
	TimeLimit      = 5 * time.Minute
	FrameInterval  = 50 * time.Millisecond // 20 frames per second at most
	RenderDeadline = 2 * time.Second
	// MaxInputBytes bounds the output that is accepted but not yet rendered,
	// including the batch being rendered. 1 MiB is about 40 s of a 200 KB/s
	// terminal and covers a 300x100 screen redraw many times over.
	MaxInputBytes = 1 << 20

	renderBatch = 32 << 10 // bytes taken from the queue per render step
	renderChunk = 1 << 10  // bytes per screen.Write, so Stop is noticed quickly
)

// Stop reasons produced by the share itself. The wording is the viewer text
// shared with the web routes and the CLI (package reason).
const (
	ReasonTimeLimit = reason.TextTimeLimit
	ReasonBehind    = reason.TextBehind // render fell behind, or the input queue overflowed
)

// StoppedError is returned by publisher calls and Join once the share ended.
type StoppedError struct{ Reason string }

func (e *StoppedError) Error() string { return "share stopped: " + e.Reason }

// FullError is returned by Join when the share has MaxViewers viewers.
type FullError struct{ Max int }

func (e *FullError) Error() string { return fmt.Sprintf("share is full: %d viewers at most", e.Max) }

// Ticker mirrors time.Ticker so tests can drive it.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Clock is the time source for elapsed time, limits and frame pacing.
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) Ticker
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) NewTicker(d time.Duration) Ticker {
	return realTicker{time.NewTicker(d)}
}

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

// Config starts a share.
type Config struct {
	Cols, Rows int
	// Clock defaults to the real clock.
	Clock Clock
	// NewScreen defaults to screen.New. Tests replace it.
	NewScreen func(cols, rows int) screen.Screen
}

// Kind tells what a Message carries.
type Kind uint8

const (
	// KindFrame carries a full screen in Frame.
	KindFrame Kind = iota + 1
	// KindSkipped says the viewer was too slow and queued frames were dropped.
	// The next message is a current full frame.
	KindSkipped
	// KindEnded is the last message; Reason says why. The channel closes after it.
	KindEnded
)

// Message is what a viewer receives. Frames are shared between viewers and
// must be treated as read-only.
type Message struct {
	Kind    Kind
	Frame   screen.Frame  // KindFrame only
	Elapsed time.Duration // time since the share started, for "joined at mm:ss"
	Reason  string        // KindEnded only
}

// Viewer is one audience member's handle. It has no way to reach the
// publisher: it holds a channel and a leave function, nothing else.
type Viewer struct {
	ch    chan Message
	leave func()
}

// Messages returns the viewer's channel. It is closed after KindEnded or Leave.
func (v *Viewer) Messages() <-chan Message { return v.ch }

// Leave removes the viewer. It is safe to call more than once.
func (v *Viewer) Leave() { v.leave() }

type item struct {
	data       []byte // nil for a resize
	cols, rows int
	at         time.Time
}

func (it item) cost() int { return max(len(it.data), 16) }

// Share is one live share: one publisher, up to MaxViewers viewers.
type Share struct {
	clock Clock
	start time.Time

	mu         sync.Mutex
	viewers    map[*Viewer]struct{}
	last       screen.Frame // newest published frame
	stopped    bool
	reason     string
	queue      []item
	queued     int       // bytes in queue plus the batch being rendered
	dirty      bool      // input has reached the screen but not yet a frame
	dirtySince time.Time // enqueue time of the oldest such input

	wake      chan struct{} // input is waiting
	frameTick chan struct{} // time to publish a frame
	quit      chan struct{} // closed by Stop
	done      chan struct{} // closed by Stop, after viewers are told
	closed    chan struct{} // closed when the render goroutine has exited
}

// New starts a share and its goroutines. Call Stop to end it.
func New(cfg Config) *Share {
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	if cfg.NewScreen == nil {
		cfg.NewScreen = screen.New
	}
	s := &Share{
		clock:     cfg.Clock,
		start:     cfg.Clock.Now(),
		viewers:   map[*Viewer]struct{}{},
		wake:      make(chan struct{}, 1),
		frameTick: make(chan struct{}, 1),
		quit:      make(chan struct{}),
		done:      make(chan struct{}),
		closed:    make(chan struct{}),
	}
	scr := cfg.NewScreen(cfg.Cols, cfg.Rows)
	s.last = scr.Frame() // before the goroutine starts: still one owner
	ticker := cfg.Clock.NewTicker(FrameInterval)
	go s.supervise(ticker)
	go s.render(scr)
	return s
}

// Write queues terminal output. It never blocks and copies p. It fails with
// *StoppedError once the share has ended, which includes the case where this
// write would overflow the input queue.
func (s *Share) Write(p []byte) error {
	if len(p) == 0 {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.stoppedErr()
	}
	return s.enqueue(item{data: append([]byte(nil), p...)})
}

// Resize queues a terminal size change.
func (s *Share) Resize(cols, rows int) error {
	return s.enqueue(item{cols: cols, rows: rows})
}

func (s *Share) enqueue(it item) error {
	s.mu.Lock()
	if err := s.stoppedErr(); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.queued+it.cost() > MaxInputBytes {
		s.mu.Unlock()
		s.Stop(ReasonBehind)
		return &StoppedError{Reason: s.Reason()}
	}
	it.at = s.clock.Now()
	s.queue = append(s.queue, it)
	s.queued += it.cost()
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

func (s *Share) stoppedErr() error {
	if s.stopped {
		return &StoppedError{Reason: s.reason}
	}
	return nil
}

// Join adds a viewer. The first message is the current full frame. It fails
// with *FullError at MaxViewers and with *StoppedError after Stop.
func (s *Share) Join() (*Viewer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.stoppedErr(); err != nil {
		return nil, err
	}
	if len(s.viewers) >= MaxViewers {
		return nil, &FullError{Max: MaxViewers}
	}
	v := &Viewer{ch: make(chan Message, ViewerQueue)}
	v.leave = func() { s.remove(v) }
	s.viewers[v] = struct{}{}
	v.ch <- Message{Kind: KindFrame, Frame: s.last, Elapsed: s.clock.Now().Sub(s.start)}
	return v, nil
}

func (s *Share) remove(v *Viewer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.viewers[v]; ok {
		delete(s.viewers, v)
		close(v.ch)
	}
}

// Audience is the number of viewers now.
func (s *Share) Audience() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.viewers)
}

// Stop ends the share: every viewer gets KindEnded with reason and its
// channel closes, and the screen is closed by the render goroutine. The first
// reason wins. Stop does not wait for the render goroutine; use Wait.
func (s *Share) Stop(reason string) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped, s.reason = true, reason
	s.queue, s.queued = nil, 0
	msg := Message{Kind: KindEnded, Reason: reason, Elapsed: s.clock.Now().Sub(s.start)}
	for v := range s.viewers {
		// The queue may be full; make room for the notice. Only this code
		// sends under s.mu, so the send cannot block.
		if len(v.ch) == cap(v.ch) {
			drain(v.ch)
		}
		v.ch <- msg
		close(v.ch)
	}
	s.viewers = map[*Viewer]struct{}{}
	s.mu.Unlock()
	close(s.quit)
	close(s.done)
}

// Done is closed when the share has stopped and viewers were told.
func (s *Share) Done() <-chan struct{} { return s.done }

// Reason is the stop reason, or "" while the share runs.
func (s *Share) Reason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

// Wait blocks until the render goroutine has exited and the screen is closed.
// After Stop that takes at most the screen write in progress (one chunk of
// renderChunk bytes).
func (s *Share) Wait() {
	<-s.done
	<-s.closed
}

func drain(ch chan Message) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// supervise paces frames and enforces the time limit and the render
// deadline. It never touches the screen, so a render stuck in the emulator
// cannot stop it from stopping the share.
func (s *Share) supervise(t Ticker) {
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-t.C():
		}
		now := s.clock.Now()
		if now.Sub(s.start) >= TimeLimit {
			s.Stop(ReasonTimeLimit)
			return
		}
		s.mu.Lock()
		behind := false
		if oldest, ok := s.oldestUnrendered(); ok && now.Sub(oldest) > RenderDeadline {
			behind = true
		}
		s.mu.Unlock()
		if behind {
			s.Stop(ReasonBehind)
			return
		}
		select {
		case s.frameTick <- struct{}{}:
		default:
		}
	}
}

// oldestUnrendered is the enqueue time of the oldest input that no published
// frame shows yet. The emulator adapter does part of its work inside Frame, so
// input counts as unrendered until Frame has returned. s.mu must be held.
func (s *Share) oldestUnrendered() (time.Time, bool) {
	if s.dirty {
		return s.dirtySince, true
	}
	if len(s.queue) > 0 {
		return s.queue[0].at, true
	}
	return time.Time{}, false
}

// render is the only goroutine that touches the screen.
func (s *Share) render(scr screen.Screen) {
	defer close(s.closed)
	defer scr.Close()
	for {
		select {
		case <-s.quit:
			return
		case <-s.wake:
			ok, more := s.step(scr)
			if !ok {
				return
			}
			if more {
				select {
				case s.wake <- struct{}{}:
				default:
				}
			}
		case <-s.frameTick:
			s.mu.Lock()
			dirty := s.dirty
			s.mu.Unlock()
			if dirty {
				f := scr.Frame()
				s.mu.Lock()
				s.dirty = false
				s.mu.Unlock()
				s.publish(f)
			}
		}
	}
}

// step renders one batch from the queue. ok is false when the share stopped
// during the batch; more says input is still waiting.
func (s *Share) step(scr screen.Screen) (ok, more bool) {
	s.mu.Lock()
	var batch []item
	size := 0
	for len(s.queue) > 0 && (len(batch) == 0 || size+s.queue[0].cost() <= renderBatch) {
		batch = append(batch, s.queue[0])
		size += s.queue[0].cost()
		s.queue = s.queue[1:]
	}
	if len(batch) == 0 {
		s.mu.Unlock()
		return true, false
	}
	if !s.dirty {
		s.dirty, s.dirtySince = true, batch[0].at
	}
	s.mu.Unlock()

	for _, it := range batch {
		if it.data == nil {
			scr.Resize(it.cols, it.rows)
			continue
		}
		for p := it.data; len(p) > 0; {
			select {
			case <-s.quit:
				return false, false
			default:
			}
			n := min(len(p), renderChunk)
			scr.Write(p[:n])
			p = p[n:]
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false, false
	}
	s.queued -= size
	return true, len(s.queue) > 0
}

// publish sends a frame to every viewer and remembers it for late joiners.
func (s *Share) publish(f screen.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	s.last = f
	elapsed := s.clock.Now().Sub(s.start)
	m := Message{Kind: KindFrame, Frame: f, Elapsed: elapsed}
	for v := range s.viewers {
		select {
		case v.ch <- m:
		default:
			// Full: drop the queue, then tell the viewer and give it the
			// newest frame. Only this code and Stop send, both under s.mu,
			// and the reader only removes, so neither send can block.
			drain(v.ch)
			v.ch <- Message{Kind: KindSkipped, Elapsed: elapsed}
			v.ch <- m
		}
	}
}

var _ error = (*StoppedError)(nil)
