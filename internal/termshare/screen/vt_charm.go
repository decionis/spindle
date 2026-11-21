package screen

import (
	"image/color"
	"io"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/rivo/uniseg"
)

type charmScreen struct {
	mu         sync.Mutex
	em         *vt.Emulator
	cols, rows int
	// pending holds output not yet given to the emulator. The emulator drops
	// a combining mark that arrives in a different Write call from its base
	// character, so the text would depend on how the bytes were chunked.
	// Coalescing makes the emulator see the same calls whatever the chunking.
	pending []byte

	done chan struct{}
}

// flushBlock is the size of the blocks handed to the emulator while output
// accumulates. A block is cut at the last safe boundary at or before this
// size (see cutPoint), never at chunk boundaries, so the emulator sees the
// same calls whatever the chunking.
const flushBlock = 32 << 10

// maxPending bounds the pending buffer when no safe boundary exists.
const maxPending = 4 * flushBlock

func newCharm(cols, rows int) Screen {
	cols, rows = clamp(cols, 1, MaxCols), clamp(rows, 1, MaxRows)
	em := vt.NewEmulator(cols, rows)
	s := &charmScreen{em: em, cols: cols, rows: rows, done: make(chan struct{})}
	// The emulator answers device queries through an io.Pipe. Without a
	// reader, Write blocks forever on the first query. Read and discard.
	go func() {
		defer close(s.done)
		_, _ = io.Copy(io.Discard, em)
	}()
	return s
}

// Close stops the goroutine that discards query replies and waits for it to
// exit. It closes the emulator's reply pipe rather than calling
// Emulator.Close, which sets a flag that Emulator.Read reads without a lock
// (a data race with the discarding goroutine). Once the pipe is closed, a
// reply to a later query fails at once instead of blocking. Close is safe to
// call more than once.
func (s *charmScreen) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pw, ok := s.em.InputPipe().(*io.PipeWriter); ok {
		_ = pw.CloseWithError(io.EOF)
	} else {
		_ = s.em.Close()
	}
	<-s.done
	return nil
}

func (s *charmScreen) Write(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, p...)
	for len(s.pending) >= 2*flushBlock {
		n := cutPoint(s.pending)
		if n == 0 {
			// No safe boundary within the block (one huge grapheme cluster
			// or an unterminated escape sequence). Keep the bytes pending
			// so nothing is cut apart. To keep memory bounded, once the
			// buffer would pass maxPending, flush it all anyway: this may
			// split a cluster or sequence, and the emulator then sees the
			// pieces as separate writes. Chunking cannot change the result,
			// because cutPoint only looks at the bytes, not at Write calls.
			if len(s.pending) > maxPending {
				n = len(s.pending)
			} else {
				return
			}
		}
		_, _ = s.em.Write(s.pending[:n])
		s.pending = append(s.pending[:0], s.pending[n:]...)
	}
}

// cutPoint returns the largest offset n, 0 < n <= flushBlock, where b can be
// cut: n is a grapheme cluster boundary (so a combining mark stays with its
// base), which also makes it a UTF-8 rune boundary, and no escape sequence is
// open at n. It returns 0 if there is none. b must hold more than flushBlock
// bytes so that the cluster that ends at or before flushBlock is complete.
func cutPoint(b []byte) int {
	var (
		best int
		pos  int
		esc  escState
		st   = -1
	)
	for pos < flushBlock {
		var cl []byte
		cl, _, _, st = uniseg.FirstGraphemeCluster(b[pos:], st)
		for _, c := range cl {
			esc = esc.next(c)
		}
		pos += len(cl)
		if pos <= flushBlock && esc == escGround {
			best = pos
		}
	}
	return best
}

// escState is a minimal tracker of whether a byte stream is inside an escape
// sequence. It only needs to find sequence ends conservatively: staying in a
// state too long delays a cut, it never causes a wrong cut.
type escState uint8

const (
	escGround escState = iota
	escEsc             // after ESC
	escCSI             // ESC [ ...
	escStr             // OSC, DCS, SOS, PM, APC string body
	escStrEsc          // ESC inside a string body
)

func (e escState) next(c byte) escState {
	switch e {
	case escGround:
		if c == 0x1b {
			return escEsc
		}
	case escEsc:
		switch {
		case c == '[':
			return escCSI
		case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
			return escStr
		case c == 0x1b:
			return escEsc
		case c >= 0x20 && c <= 0x2f:
			return escEsc // intermediate byte, sequence continues
		}
		return escGround
	case escCSI:
		switch {
		case c == 0x1b:
			return escEsc
		case c >= 0x40 && c <= 0x7e, c == 0x18, c == 0x1a:
			return escGround
		}
	case escStr:
		switch c {
		case 0x07, 0x18, 0x1a:
			return escGround
		case 0x1b:
			return escStrEsc
		}
	case escStrEsc:
		if c == '\\' {
			return escGround
		}
		return escStr
	}
	return e
}

// flush gives all pending output to the emulator. Callers hold s.mu.
func (s *charmScreen) flush() {
	if len(s.pending) > 0 {
		_, _ = s.em.Write(s.pending)
		s.pending = s.pending[:0]
	}
}

func (s *charmScreen) Resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flush()
	s.cols, s.rows = clamp(cols, 1, MaxCols), clamp(rows, 1, MaxRows)
	s.em.Resize(s.cols, s.rows)
}

func (s *charmScreen) Frame() Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flush()
	f := Frame{Cols: s.cols, Rows: s.rows, Lines: make([]Line, s.rows)}
	for y := 0; y < s.rows; y++ {
		var b lineBuilder
		for x := 0; x < s.cols; x++ {
			c := s.em.CellAt(x, y)
			if c == nil {
				b.add(" ", 0, Color{}, Color{})
				continue
			}
			if c.Width == 0 && c.Content == "" {
				continue // right half of a wide cell
			}
			text := c.Content
			if text == "" {
				text = " "
			}
			b.add(text, charmAttr(c.Style), charmColor(c.Style.Fg), charmColor(c.Style.Bg))
		}
		f.Lines[y] = b.finish()
	}
	return f
}

func charmAttr(st uv.Style) Attr {
	var a Attr
	if st.Attrs&uv.AttrBold != 0 {
		a |= Bold
	}
	if st.Attrs&uv.AttrFaint != 0 {
		a |= Faint
	}
	if st.Attrs&uv.AttrItalic != 0 {
		a |= Italic
	}
	if st.Underline != uv.UnderlineNone {
		a |= Underline
	}
	if st.Attrs&uv.AttrReverse != 0 {
		a |= Reverse
	}
	return a
}

func charmColor(c color.Color) Color {
	switch v := c.(type) {
	case nil:
		return Color{}
	case ansi.BasicColor:
		return Color{Kind: Color16, Index: uint8(v) & 15}
	case ansi.IndexedColor:
		return Color{Kind: Color256, Index: uint8(v)}
	default:
		r, g, b, _ := c.RGBA()
		return Color{Kind: ColorRGB, R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8)}
	}
}
