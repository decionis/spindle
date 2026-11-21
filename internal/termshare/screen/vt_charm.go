package screen

import (
	"image/color"
	"io"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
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
// accumulates. Blocks are cut at fixed offsets, never at chunk boundaries.
const flushBlock = 32 << 10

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
		_, _ = s.em.Write(s.pending[:flushBlock])
		s.pending = append(s.pending[:0], s.pending[flushBlock:]...)
	}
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
