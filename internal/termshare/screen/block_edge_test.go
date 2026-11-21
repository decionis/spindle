package screen

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"
)

// edgeInput puts "e" at byte flushBlock-1 and U+0301 at byte flushBlock, then
// pads past two blocks so Write has to cut. "\r" padding keeps the cursor in
// place, so the text stays on screen.
func edgeInput() []byte {
	var b bytes.Buffer
	b.WriteString(strings.Repeat("\r", flushBlock-1))
	b.WriteString("e\u0301")
	b.WriteString(strings.Repeat("\r", 2*flushBlock))
	return b.Bytes()
}

func TestAccentOnBlockEdge(t *testing.T) {
	in := edgeInput()
	if in[flushBlock-1] != 'e' || !bytes.HasPrefix(in[flushBlock:], []byte("\u0301")) {
		t.Fatal("test input does not place the accent on the block edge")
	}
	whole := newCharm(20, 3)
	defer whole.(io.Closer).Close()
	whole.Write(in)
	bytewise := newCharm(20, 3)
	defer bytewise.(io.Closer).Close()
	for i := range in {
		bytewise.Write(in[i : i+1])
	}
	a, b := whole.Frame(), bytewise.Frame()
	// A dropped mark is not lost from the text: the emulator puts it in the
	// next cell, where Text() joins it back to the base letter. Check the
	// cells, which is what a viewer lays out.
	for name, s := range map[string]Screen{"one call": whole, "1-byte calls": bytewise} {
		em := s.(*charmScreen).em
		if c := em.CellAt(0, 0); c == nil || c.Content != "e\u0301" {
			t.Errorf("%s: cell 0 is %+q, want \"é\" (e + U+0301)", name, c)
		}
		if c := em.CellAt(1, 0); c != nil && c.Content != "" && c.Content != " " {
			t.Errorf("%s: cell 1 is %+q, the accent landed in its own cell", name, c.Content)
		}
	}
	if !strings.HasPrefix(a.Lines[0].Text(), "e\u0301") {
		t.Errorf("one call: first line %q, want it to start with \"é\"", a.Lines[0].Text())
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("renders differ: one call %q, 1-byte calls %q", a.Text(), b.Text())
	}
}

// TestCloseNeedsPipeWriter fails if Emulator.InputPipe stops returning an
// *io.PipeWriter. Close relies on it to avoid a data race inside
// Emulator.Close; without it Close falls back to Emulator.Close and the race
// returns.
func TestCloseNeedsPipeWriter(t *testing.T) {
	s := newCharm(10, 2).(*charmScreen)
	defer s.Close()
	if _, ok := s.em.InputPipe().(*io.PipeWriter); !ok {
		t.Fatalf("Emulator.InputPipe() is %T, not *io.PipeWriter: charmScreen.Close would call Emulator.Close and reintroduce the data race; update Close for the new library version", s.em.InputPipe())
	}
}

func TestCutPointAvoidsEscapeAndStaysBounded(t *testing.T) {
	// An escape sequence that spans the edge: no cut inside it.
	in := []byte(strings.Repeat("a", flushBlock-3) + "\x1b[31;1;4m" + strings.Repeat("b", flushBlock+10))
	if n := cutPoint(in); n != flushBlock-3 {
		t.Errorf("cut inside or after a CSI at the edge: got %d, want %d", n, flushBlock-3)
	}
	// An unterminated OSC from the start leaves no safe cut.
	osc := []byte("\x1b]0;" + strings.Repeat("t", 3*flushBlock))
	if n := cutPoint(osc); n != 0 {
		t.Errorf("cut inside an open OSC at %d", n)
	}
	// A multi-byte rune on the edge is not split.
	u := []byte(strings.Repeat("a", flushBlock-1) + "世" + strings.Repeat("a", flushBlock))
	if n := cutPoint(u); n != flushBlock-1 {
		t.Errorf("cut inside a UTF-8 sequence: got %d, want %d", n, flushBlock-1)
	}
	// Pending stays bounded when no boundary exists: output the emulator
	// would otherwise wait on forever.
	s := newCharm(20, 3).(*charmScreen)
	defer s.Close()
	s.Write([]byte("\x1b]0;"))
	chunk := bytes.Repeat([]byte("t"), 1000)
	for i := 0; i < 5*maxPending/len(chunk); i++ {
		s.Write(chunk)
		s.mu.Lock()
		n := len(s.pending)
		s.mu.Unlock()
		if n > maxPending+len(chunk) {
			t.Fatalf("pending grew to %d, bound is %d", n, maxPending)
		}
	}
}

// TestCutPointEightBitIntroducers: an 8-bit CSI (and the other C1 introducers)
// that spans the block edge keeps the cut before it, as the 7-bit form does.
func TestCutPointEightBitIntroducers(t *testing.T) {
	for name, intro := range map[string]string{
		"CSI 0x9b": "\x9b31m", "OSC 0x9d": "\x9d0;title\x07", "DCS 0x90": "\x90q#0\x9c",
		"SOS 0x98": "\x98x\x9c", "PM 0x9e": "\x9ex\x9c", "APC 0x9f": "\x9fx\x9c",
	} {
		in := []byte(strings.Repeat("a", flushBlock-2) + intro + strings.Repeat("b", flushBlock+10))
		if n := cutPoint(in); n != flushBlock-2 {
			t.Errorf("%s at the edge: cut at %d, want %d (before the introducer)", name, n, flushBlock-2)
		}
		// The 7-bit form behaves the same.
		in7 := []byte(strings.Repeat("a", flushBlock-2) + "\x1b[31m" + strings.Repeat("b", flushBlock+10))
		if n := cutPoint(in7); n != flushBlock-2 {
			t.Errorf("7-bit CSI at the edge: cut at %d, want %d", n, flushBlock-2)
		}
	}
	// An 8-bit CSI ends at its final byte: a cut after it is allowed.
	in := []byte(strings.Repeat("a", flushBlock-4) + "\x9b31m" + strings.Repeat("b", flushBlock+10))
	if n := cutPoint(in); n != flushBlock {
		t.Errorf("cut after a complete 8-bit CSI: got %d, want %d", n, flushBlock)
	}
	// 0x9b inside a UTF-8 sequence (U+201B is E2 80 9B) is not a CSI.
	in = []byte(strings.Repeat("a", flushBlock-3) + "\u201b" + strings.Repeat("b", flushBlock+10))
	if n := cutPoint(in); n != flushBlock {
		t.Errorf("U+201B at the edge: cut at %d, want %d (0x9b is a continuation byte, not CSI)", n, flushBlock)
	}
	// The same bytes after a lone lead byte are still consumed as the rune.
	for _, s := range []string{"\xe2\x80\x9b", "\xc3\x9b", "\xf0\x9f\x9b\x9b"} {
		var e escState
		for i := 0; i < len(s); i++ {
			e = e.next(s[i])
		}
		if e != escGround {
			t.Errorf("%+q leaves the tracker in state %d, want ground", s, e)
		}
	}
	// A stray 0x9b is CSI, and a stray 0x9c ends a string.
	var e escState
	for _, c := range []byte("x\x9b3") {
		e = e.next(c)
	}
	if e != escCSI {
		t.Errorf("stray 0x9b: state %d, want escCSI", e)
	}
	e = escGround
	for _, c := range []byte("\x9dabc\x9c") {
		e = e.next(c)
	}
	if e != escGround {
		t.Errorf("OSC closed by 0x9c: state %d, want ground", e)
	}
}

// An 8-bit CSI split across the block edge renders the same as one call and
// as 1-byte calls.
func TestEightBitCSIOnBlockEdge(t *testing.T) {
	in := []byte(strings.Repeat("\r", flushBlock-2) + "\x9b31mR" + strings.Repeat("\r", 2*flushBlock))
	whole := newCharm(20, 3)
	defer whole.(io.Closer).Close()
	whole.Write(in)
	bytewise := newCharm(20, 3)
	defer bytewise.(io.Closer).Close()
	for i := range in {
		bytewise.Write(in[i : i+1])
	}
	a, b := whole.Frame(), bytewise.Frame()
	if !reflect.DeepEqual(a, b) {
		t.Errorf("renders differ: %q vs %q", a.Text(), b.Text())
	}
	if c := a.Lines[0].Text(); !strings.HasPrefix(c, "R") {
		t.Errorf("first line %q, want it to start with R", c)
	}
	if len(a.Lines[0]) == 0 || a.Lines[0][0].FG.Kind != Color16 {
		t.Errorf("8-bit CSI 31m was not applied: %+v", a.Lines[0])
	}
}
