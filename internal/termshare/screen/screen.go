// Package screen is the isolation boundary for terminal playback (S8).
//
// Captured terminal bytes go in through Write. Only a Frame comes out: rows of
// text spans that carry an allowlisted set of attributes and nothing else.
// Clipboard (OSC 52), hyperlinks (OSC 8), titles, bells, image protocols,
// mode changes and device queries have no representation in a Frame, so they
// cannot reach a viewer.
package screen

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits match design.md (terminal size 300x100).
const (
	MaxCols = 300
	MaxRows = 100
)

// Screen interprets terminal output and exposes only the rendered result.
type Screen interface {
	// Write feeds captured output bytes. It never fails and never writes
	// anywhere outside the screen.
	Write(p []byte)
	// Resize changes the terminal size, clamped to 1..MaxCols x 1..MaxRows.
	Resize(cols, rows int)
	// Frame returns a snapshot of the visible screen.
	Frame() Frame
	// Close releases the screen's resources. Call it once when done.
	Close() error
}

// New returns a Screen of the given size, backed by the chosen emulator
// adapter. The size is clamped to 1..MaxCols x 1..MaxRows. The caller must
// call Close.
func New(cols, rows int) Screen { return newCharm(cols, rows) }

// Attr is the set of allowed text attributes.
type Attr uint8

const (
	Bold Attr = 1 << iota
	Faint
	Italic
	Underline
	Reverse

	// AllAttrs is the full allowlist. No other bit may be set.
	AllAttrs = Bold | Faint | Italic | Underline | Reverse
)

// ColorKind says how a Color is expressed.
type ColorKind uint8

const (
	// ColorDefault is the terminal's default color.
	ColorDefault ColorKind = iota
	// Color16 uses Index 0..15.
	Color16
	// Color256 uses Index 0..255.
	Color256
	// ColorRGB uses R, G and B.
	ColorRGB
)

// Color is a 16, 256 or 24-bit color.
type Color struct {
	Kind    ColorKind
	Index   uint8
	R, G, B uint8
}

// Span is a run of cells that share attributes. Text holds printable
// characters only (no control characters, no ESC).
type Span struct {
	Text string
	Attr Attr
	FG   Color
	BG   Color
}

// Line is one row of the screen.
type Line []Span

// Text returns the plain text of the line with trailing spaces removed.
func (l Line) Text() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text)
	}
	return strings.TrimRight(b.String(), " ")
}

// Frame is the whole visible screen. It has no other fields on purpose.
type Frame struct {
	Cols, Rows int
	Lines      []Line
}

// Text returns the screen text, one line per row, trailing spaces removed on
// each line and trailing empty lines removed. Non-empty output ends in "\n".
func (f Frame) Text() string {
	lines := make([]string, len(f.Lines))
	for i, l := range f.Lines {
		lines[i] = l.Text()
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// Validate reports the first thing in f that is outside the allowlist.
func (f Frame) Validate() error {
	if f.Cols < 1 || f.Cols > MaxCols || f.Rows < 1 || f.Rows > MaxRows {
		return fmt.Errorf("frame size %dx%d out of range", f.Cols, f.Rows)
	}
	if len(f.Lines) > f.Rows {
		return fmt.Errorf("%d lines for %d rows", len(f.Lines), f.Rows)
	}
	for y, l := range f.Lines {
		for x, s := range l {
			if err := s.validate(); err != nil {
				return fmt.Errorf("line %d span %d: %w", y, x, err)
			}
		}
	}
	return nil
}

func (s Span) validate() error {
	if s.Attr&^AllAttrs != 0 {
		return fmt.Errorf("attribute bits %#x outside allowlist", uint8(s.Attr&^AllAttrs))
	}
	for _, c := range []Color{s.FG, s.BG} {
		switch c.Kind {
		case ColorDefault:
		case Color16:
			if c.Index > 15 {
				return fmt.Errorf("16-color index %d", c.Index)
			}
		case Color256, ColorRGB:
		default:
			return fmt.Errorf("unknown color kind %d", c.Kind)
		}
	}
	if !utf8.ValidString(s.Text) {
		return fmt.Errorf("span text is not valid UTF-8")
	}
	for _, r := range s.Text {
		if !printable(r) {
			return fmt.Errorf("span text contains non-printable %U", r)
		}
	}
	return nil
}

// printable rejects C0 and C1 controls, DEL, and the Unicode characters that
// can reorder or hide text or act as terminal/format controls.
func printable(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
		return false
	case r == 0xfffe, r == 0xffff, r == 0x2028, r == 0x2029:
		return false
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return false // bidi overrides
	}
	return true
}

func clamp(v, lo, hi int) int {
	return min(max(v, lo), hi)
}
