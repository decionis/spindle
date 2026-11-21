package screen

import "strings"

// lineBuilder joins cells that share attributes into spans and replaces any
// rune that is not printable with a space. Adapters use it so that nothing an
// emulator hands over can put a control character into a Frame.
type lineBuilder struct {
	line Line
	cur  strings.Builder
	span Span
	open bool
}

func (b *lineBuilder) add(text string, attr Attr, fg, bg Color) {
	if b.open && (b.span.Attr != attr || b.span.FG != fg || b.span.BG != bg) {
		b.flush()
	}
	if !b.open {
		b.span = Span{Attr: attr & AllAttrs, FG: fg, BG: bg}
		b.open = true
	}
	for _, r := range text {
		if printable(r) {
			b.cur.WriteRune(r)
		} else {
			b.cur.WriteByte(' ')
		}
	}
}

func (b *lineBuilder) flush() {
	if b.open {
		b.span.Text = b.cur.String()
		b.line = append(b.line, b.span)
		b.cur.Reset()
		b.open = false
	}
}

func (b *lineBuilder) finish() Line {
	b.flush()
	return b.line
}
