package screen

import "strconv"

// maxParam is the largest numeric CSI parameter the emulator ever sees. No
// count on a MaxCols x MaxRows screen needs to be larger (repeat, cursor
// move, insert, delete, erase, scroll), so clamping keeps the result the same
// while bounding the work the emulator does per sequence.
const maxParam = MaxCols * MaxRows

// csiFilter rewrites a byte stream so that every numeric CSI parameter is at
// most maxParam. It runs before the emulator and keeps its state across calls,
// so a sequence split between two Write calls is treated like a whole one.
//
// It follows the same state machine as the emulator's parser
// (x/ansi parser transition table), including 8-bit C1 controls and UTF-8
// sequences, so it clamps exactly what the emulator would read as CSI
// parameters and leaves string payloads (OSC, DCS, SOS, PM, APC) alone. A
// digit run is held back until it ends, so at most one number is pending.
type csiFilter struct {
	st   fState
	utf8 int // continuation bytes still owed in fUTF8

	// The number being read in a CSI parameter.
	val    int  // saturates at maxParam+1
	hasNum bool // at least one digit seen
}

func (f *csiFilter) enterCSI() {
	f.st = fCSI
	f.val, f.hasNum = 0, false
}

type fState uint8

const (
	fGround fState = iota
	fUTF8
	fEsc
	fEscInt
	fCSI    // CSI entry and parameter states: digits are parameters
	fCSIInt // CSI intermediate: a digit ends the sequence
	fOSC
	fDCSEntry
	fDCSParam
	fDCSInt
	fDCSStr
	fSPA // SOS, PM, APC string
)

// c1 applies the transitions that the parser allows "anywhere" for bytes at
// or above 0x80, and reports whether it handled c.
func (f *csiFilter) c1(c byte) bool {
	switch {
	case c < 0x80:
		return false
	case c == 0x9b:
		f.enterCSI()
	case c == 0x9d:
		f.st = fOSC
	case c == 0x90:
		f.st = fDCSEntry
	case c == 0x98, c == 0x9e, c == 0x9f:
		f.st = fSPA
	case c >= 0xc2 && c <= 0xdf:
		f.st, f.utf8 = fUTF8, 1
	case c >= 0xe0 && c <= 0xef:
		f.st, f.utf8 = fUTF8, 2
	case c >= 0xf0 && c <= 0xf4:
		f.st, f.utf8 = fUTF8, 3
	default:
		// Other C1 controls, and bytes that cannot start UTF-8, end any
		// sequence in progress.
		f.st = fGround
	}
	return true
}

func isC0Exec(c byte) bool { return c <= 0x17 || c == 0x19 || (c >= 0x1c && c <= 0x1f) }

// flushNum appends the pending parameter, clamped.
func (f *csiFilter) flushNum(dst []byte) []byte {
	if f.hasNum {
		v := min(f.val, maxParam)
		dst = strconv.AppendInt(dst, int64(v), 10)
	}
	f.val, f.hasNum = 0, false
	return dst
}

// filter appends the rewritten form of src to dst and returns it. Every byte
// is kept; only the digits of a numeric CSI parameter above maxParam change.
func (f *csiFilter) filter(dst, src []byte) []byte {
	for _, c := range src {
		// A digit in a CSI parameter is held back, everything else goes out
		// after the held number.
		if f.st == fCSI && c >= '0' && c <= '9' {
			f.val = min(f.val*10+int(c-'0'), maxParam+1)
			f.hasNum = true
			continue
		}
		// Bytes the CSI parser ignores or executes without ending the
		// parameter: pass them through at once, and keep the number.
		if f.st == fCSI && (isC0Exec(c) || c == 0x7f || (c >= 0x3c && c <= 0x3f)) {
			dst = append(dst, c)
			continue
		}
		if f.st == fCSI {
			dst = f.flushNum(dst)
		}
		dst = append(dst, c)
		f.advance(c)
	}
	return dst
}

// advance moves the state machine over one byte. It never sees a digit in fCSI.
func (f *csiFilter) advance(c byte) {
	if f.st == fUTF8 {
		// The parser takes the rest of the rune whatever the bytes are.
		if f.utf8--; f.utf8 == 0 {
			f.st = fGround
		}
		return
	}
	// Strings that take every byte up to the terminator, including 0x80+.
	switch f.st {
	case fOSC:
		switch {
		case c == 0x1b:
			f.st = fEsc
		case c == 0x07, c == 0x18, c == 0x1a, c == 0x9c:
			f.st = fGround
		}
		return
	case fDCSStr:
		switch {
		case c == 0x1b:
			f.st = fEsc
		case c == 0x18, c == 0x1a, c == 0x9c:
			f.st = fGround
		}
		return
	case fDCSEntry:
		if c == 0x1b || (c >= 0x08 && c <= 0x0d) {
			f.st = fDCSStr // the parser passes ESC through in a DCS
			return
		}
	}
	// Anywhere transitions.
	switch c {
	case 0x18, 0x1a:
		f.st = fGround
		return
	case 0x1b:
		f.st = fEsc
		return
	}
	if f.c1(c) {
		return
	}
	switch f.st {
	case fEsc:
		switch {
		case c == '[':
			f.enterCSI()
		case c == ']':
			f.st = fOSC
		case c == 'P':
			f.st = fDCSEntry
		case c == 'X', c == '^', c == '_':
			f.st = fSPA
		case c >= 0x20 && c <= 0x2f:
			f.st = fEscInt
		case c >= 0x30 && c <= 0x7e:
			f.st = fGround
		}
	case fEscInt:
		if c >= 0x30 && c <= 0x7e {
			f.st = fGround
		}
	case fCSI:
		switch {
		case c >= 0x40 && c <= 0x7e:
			f.st = fGround
		case c >= 0x20 && c <= 0x2f:
			f.st = fCSIInt
		}
	case fCSIInt:
		if c >= 0x30 && c <= 0x7e {
			f.st = fGround
		}
	case fDCSEntry, fDCSParam:
		switch {
		case c >= 0x40 && c <= 0x7e:
			f.st = fDCSStr
		case c >= 0x20 && c <= 0x2f:
			f.st = fDCSInt
		case c >= 0x30 && c <= 0x3f:
			f.st = fDCSParam
		}
	case fDCSInt:
		if c >= 0x30 && c <= 0x7e {
			f.st = fDCSStr
		}
	}
}
