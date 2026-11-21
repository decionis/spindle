package scan

import "unicode/utf8"

// repKey identifies a raw match already reported: where it starts in the
// current line buffer, and the rule.
type repKey struct{ start, rule int }

type escState uint8

const (
	stText     escState = iota
	stEsc               // after ESC
	stEscInter          // ESC plus intermediate bytes, waiting for the final byte
	stCSI
	stStr    // OSC, DCS, SOS, PM or APC string
	stStrEsc // ESC inside a string
)

// rawText strips escape sequences from the output as it arrives and scans
// the current line. It keeps at most rawLineMax bytes.
type rawText struct {
	state   escState
	buf     []byte
	ts      []int64 // recording time of each byte in buf
	scanned int     // bytes of buf already covered by a scan
	rep     map[repKey]struct{}
}

func (r *rawText) feed(data string, ms int64, s *scanner) {
	for i := 0; i < len(data); {
		c, n := utf8.DecodeRuneInString(data[i:])
		i += n
		r.rune(c, ms, s)
	}
	if len(r.buf)-r.scanned >= rawScanEvery {
		r.scan(s)
	}
}

func (r *rawText) rune(c rune, ms int64, s *scanner) {
	switch r.state {
	case stEsc:
		switch {
		case c == '[':
			r.state = stCSI
		case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
			r.state = stStr
		case c >= 0x20 && c <= 0x2f:
			r.state = stEscInter
		case c == 0x1b:
		default:
			r.state = stText
		}
		return
	case stEscInter:
		if c < 0x20 || c > 0x2f {
			r.state = stText
		}
		return
	case stCSI:
		switch {
		case c >= 0x40 && c <= 0x7e:
			r.state = stText
		case c == 0x1b:
			r.state = stEsc
		}
		return
	case stStr:
		switch c {
		case 0x07, 0x9c, 0x18, 0x1a:
			r.state = stText
		case 0x1b:
			r.state = stStrEsc
		}
		return
	case stStrEsc:
		if c == '\\' {
			r.state = stText
		} else {
			r.state = stEsc
			r.rune(c, ms, s)
		}
		return
	}
	switch {
	case c == 0x1b:
		r.state = stEsc
	case c == 0x9b: // 8-bit CSI
		r.state = stCSI
	case c == 0x9d || c == 0x90 || c == 0x98 || c == 0x9e || c == 0x9f:
		r.state = stStr
	case c == '\n' || c == '\r':
		r.scan(s)
		r.buf, r.ts, r.scanned = r.buf[:0], r.ts[:0], 0
		clear(r.rep)
	case c == '\t':
		r.put(' ', ms, s)
	case c < 0x20 || c == 0x7f || (c >= 0x80 && c <= 0x9f):
		// other controls: dropped
	default:
		r.put(c, ms, s)
	}
}

func (r *rawText) put(c rune, ms int64, s *scanner) {
	if len(r.buf)+utf8.UTFMax > rawLineMax {
		r.scan(s)
		half := len(r.buf) / 2
		r.buf = append(r.buf[:0], r.buf[half:]...)
		r.ts = append(r.ts[:0], r.ts[half:]...)
		r.scanned = max(r.scanned-half, 0)
		old := r.rep
		r.rep = make(map[repKey]struct{}, len(old))
		for k := range old {
			if k.start >= half {
				r.rep[repKey{k.start - half, k.rule}] = struct{}{}
			}
		}
	}
	var enc [utf8.UTFMax]byte
	n := utf8.EncodeRune(enc[:], c)
	for _, b := range enc[:n] {
		r.buf = append(r.buf, b)
		r.ts = append(r.ts, ms)
	}
}

func (r *rawText) flush(s *scanner) { r.scan(s) }

// scan checks the whole line buffer and reports matches not reported before.
// The hit time is the time of the last byte of the match.
func (r *rawText) scan(s *scanner) {
	if r.scanned == len(r.buf) {
		return
	}
	// Only the new bytes and rawOverlap bytes before them are searched, so a
	// line is not rescanned in full each time.
	from := max(r.scanned-rawOverlap, 0)
	for _, m := range matchLine(r.buf[from:]) {
		m.start, m.end = m.start+from, m.end+from
		k := repKey{m.start, m.rule}
		if _, done := r.rep[k]; done {
			continue
		}
		r.rep[k] = struct{}{}
		s.add(&s.rawHs, r.ts[m.end-1], 0, ruleList[m.rule].name)
	}
	r.scanned = len(r.buf)
}
