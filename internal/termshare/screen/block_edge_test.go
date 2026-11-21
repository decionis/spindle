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
