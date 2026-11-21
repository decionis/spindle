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
}

func newCharm(cols, rows int) Screen {
	cols, rows = clamp(cols, 1, MaxCols), clamp(rows, 1, MaxRows)
	em := vt.NewEmulator(cols, rows)
	// The emulator answers device queries through an io.Pipe. Without a
	// reader, Write blocks forever on the first query. Read and discard.
	go func() { _, _ = io.Copy(io.Discard, em) }()
	return &charmScreen{em: em, cols: cols, rows: rows}
}

// Close stops the goroutine that discards query replies.
func (s *charmScreen) Close() error { return s.em.Close() }

func (s *charmScreen) Write(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.em.Write(p)
}

func (s *charmScreen) Resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cols, s.rows = clamp(cols, 1, MaxCols), clamp(rows, 1, MaxRows)
	s.em.Resize(s.cols, s.rows)
}

func (s *charmScreen) Frame() Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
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
