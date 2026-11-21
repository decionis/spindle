package screen

import (
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// costLimit is how long Write plus Frame may take for one hostile input.
const costLimit = 200 * time.Millisecond

// timed runs Write and Frame on a fresh screen and reports how long they took.
// It gives up after a second so that a slow emulator fails the test quickly
// instead of holding it for the whole cost of the input.
// giveUp is how long timed waits before failing the test.
var giveUp = time.Second

func timed(t *testing.T, cols, rows int, chunks ...[]byte) (time.Duration, Frame) {
	t.Helper()
	d, f, ok := timedRaw(cols, rows, chunks...)
	if !ok {
		t.Fatalf("Write and Frame still running after %v (limit %v)", giveUp, costLimit)
	}
	return d, f
}

// timedRaw is timed without the failure: ok is false if giveUp passed first.
func timedRaw(cols, rows int, chunks ...[]byte) (time.Duration, Frame, bool) {
	type result struct {
		d time.Duration
		f Frame
	}
	ch := make(chan result, 1)
	go func() {
		s := newCharm(cols, rows)
		defer s.(io.Closer).Close()
		start := time.Now()
		for _, c := range chunks {
			s.Write(c)
		}
		f := s.Frame()
		ch <- result{time.Since(start), f}
	}()
	select {
	case r := <-ch:
		return r.d, r.f, true
	case <-time.After(giveUp):
		return giveUp, Frame{}, false
	}
}

// TestExpensiveRepeatCount is the regression for the input the fuzz target
// found in T3a: CSI 33333333 b (repeat the previous character) took the
// emulator about 7 s. The same bytes are in testdata/fuzz/FuzzScreenWrite.
func TestExpensiveRepeatCount(t *testing.T) {
	for name, in := range map[string]string{
		"8-bit CSI": "0\x9b33333333b",
		"7-bit CSI": "0\x1b[33333333b",
	} {
		t.Run(name, func(t *testing.T) {
			d, f := timed(t, MaxCols, MaxRows, []byte(in))
			if d > costLimit {
				t.Errorf("Write+Frame took %v, limit %v", d, costLimit)
			}
			if err := f.Validate(); err != nil {
				t.Error(err)
			}
		})
	}
}

func runFilter(in string, chunk int) string {
	var f csiFilter
	var out []byte
	b := []byte(in)
	for len(b) > 0 {
		n := len(b)
		if chunk > 0 && n > chunk {
			n = chunk
		}
		out = f.filter(out, b[:n])
		b = b[n:]
	}
	return string(out)
}

func TestFilterClampsParameters(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"\x1b[33333333b", "\x1b[30000b"},
		{"\x9b33333333b", "\x9b30000b"},
		{"\x1b[30000b", "\x1b[30000b"},
		{"\x1b[30001b", "\x1b[30000b"},
		{"\x1b[5;99999999H", "\x1b[5;30000H"},
		{"\x1b[;7m", "\x1b[;7m"},                         // empty parameters stay empty
		{"\x1b[0m\x1b[m", "\x1b[0m\x1b[m"},               // zero stays
		{"\x1b[38:2:1:99999:3m", "\x1b[38:2:1:30000:3m"}, // sub-parameters
		{"\x1b[?1049h", "\x1b[?1049h"},
		{"\x1b[" + strings.Repeat("9", 5000) + "b", "\x1b[30000b"},
		{"\x1b[0005b", "\x1b[5b"},
		{"\x1b[99999\r99999b", "\x1b[\r30000b"}, // a C0 control is executed at once; the number goes on
	} {
		for _, chunk := range []int{0, 1, 2, 3, 7} {
			if got := runFilter(tc.in, chunk); got != tc.want {
				t.Errorf("filter(%q) chunk=%d = %q, want %q", tc.in, chunk, got, tc.want)
			}
		}
	}
}

// Anything that is not a CSI parameter passes through byte for byte.
func TestFilterLeavesOtherBytesAlone(t *testing.T) {
	for _, in := range []string{
		"plain 99999999 text b",
		"\x1b]0;title 99999999\x07",
		"\x1b]8;;http://x/99999999\x1b\\link\x1b]8;;\x1b\\",
		"\x9d0;99999999\x9c",
		"\x1bP1;99999999|99999999b\x1b\\",
		"\x90q99999999\x9c",
		"\x1b_Ga=T;99999999\x1b\\",
		"\x1bX99999999\x9c",
		"\u201b99999999b",        // U+201B is E2 80 9B: 0x9b inside UTF-8 is not CSI
		"\xe2\x80\x9b[99999999b", // same, then literal text
		"\x1b[?1049h\x1b[?1049l", // private mode numbers are below the clamp
		"\x1b(B\x1b[31mred\x1b[0m",
		"\x1b#899999999b", // ESC # 8, then text
	} {
		for _, chunk := range []int{0, 1, 5} {
			if got := runFilter(in, chunk); got != in {
				t.Errorf("filter(%q) chunk=%d = %q, want it unchanged", in, chunk, got)
			}
		}
	}
	// 0x9b after a UTF-8 lead byte is still a continuation byte.
	if got := runFilter("\xc3\x9b\x1b[99999999b", 0); got != "\xc3\x9b\x1b[30000b" {
		t.Errorf("got %q", got)
	}
}

// A CSI split between Write calls is clamped the same as a whole one, down to
// byte-sized calls, and the screen sees the same result.
func TestClampAcrossWrites(t *testing.T) {
	in := "ab\x1b[1;1H\x1b[99999999C\x9b99999999D\x1b[3;99999999Hx0\x1b[40000b"
	whole := newCharm(20, 5)
	defer whole.(io.Closer).Close()
	whole.Write([]byte(in))
	split := newCharm(20, 5)
	defer split.(io.Closer).Close()
	for i := range in {
		split.Write([]byte(in[i : i+1]))
	}
	if a, b := whole.Frame(), split.Frame(); !reflect.DeepEqual(a, b) {
		t.Errorf("whole %q, byte by byte %q", a.Text(), b.Text())
	}
}

// Clamping must not change the picture: a count above the clamp gives the
// same frame as the clamp itself, on the largest screen, for the operations
// that take a count.
func TestClampKeepsScreen(t *testing.T) {
	setup := "\x1b[1;1H" + strings.Repeat("abcdefghij", 40) + "\x1b[50;100H"
	for _, final := range []string{"@", "A", "B", "C", "D", "E", "F", "G", "I", "L", "M", "P", "S", "T", "X", "Z", "b", "d", "H"} {
		big := newCharm(MaxCols, MaxRows)
		small := newCharm(MaxCols, MaxRows)
		big.Write([]byte(setup + "Q\x1b[99999999" + final + "Z"))
		small.Write([]byte(setup + "Q\x1b[30000" + final + "Z"))
		if a, b := big.Frame(), small.Frame(); !reflect.DeepEqual(a, b) {
			t.Errorf("CSI n %s: frames differ between n=99999999 and n=30000", final)
		}
		big.(io.Closer).Close()
		small.(io.Closer).Close()
	}
}

// The filter changes no byte except the digits of an oversized parameter, and
// never drops one, whatever the chunking.
func TestFilterDropsNothing(t *testing.T) {
	flood := strings.Repeat("x\n", 5000) + strings.Repeat("\x1bc", 5000) + "\x1b[30000b" + strings.Repeat("\x1b[2J", 5000)
	for _, chunk := range []int{0, 1, 3, 64} {
		if got := runFilter(flood, chunk); got != flood {
			t.Errorf("chunk=%d: output differs from the input (%d bytes in, %d out)", chunk, len(flood), len(got))
		}
	}
}

// Ordinary output must reach the screen whole. This is `seq 1 100000` as a
// terminal shows it (each line ends in CR LF), written in one call.
//
// Under the race detector the emulator is about 10 times slower, so the run
// is 10,000 lines there to keep the package under 20 s; that is still far
// beyond any burst a budget would allow.
func TestSeqOutputIsNotDropped(t *testing.T) {
	last := 100000 / raceSlowdown
	var b strings.Builder
	for i := 1; i <= last; i++ {
		b.WriteString(strconv.Itoa(i))
		b.WriteString("\r\n")
	}
	s := newCharm(80, 24)
	defer s.(io.Closer).Close()
	s.Write([]byte(b.String()))
	f := s.Frame()
	var got []string
	for _, l := range f.Lines {
		got = append(got, strings.TrimRight(l.Text(), " "))
	}
	t.Logf("rows: %q", got)
	// The cursor sits on the row below the last number, so that row is empty
	// and the 23 rows above it hold the last 23 numbers.
	var want []string
	for i := last - 22; i <= last; i++ {
		want = append(want, strconv.Itoa(i))
	}
	want = append(want, "")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("final frame is not the last numbers, one per row:\n got %q\nwant %q", got, want)
	}
}
