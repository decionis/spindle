package screen

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	testCols = 40
	testRows = 10
	fuzzSeed = 20261121
	fuzzSize = 1 << 20
)

// candidate is an emulator adapter under evaluation.
type candidate struct {
	name string
	new  func(cols, rows int) Screen
}

// randomSeed returns the 1 MiB fuzz seed. It is generated, not committed.
func randomSeed() []byte {
	b := make([]byte, fuzzSize)
	rand.New(rand.NewSource(fuzzSeed)).Read(b)
	return b
}

// forbidden lists substrings that must never appear in span text, whatever
// the emulator did. C1 controls are written as runes (U+009B), not bytes: a
// byte 0x9f is part of valid UTF-8 such as the emoji U+1F600.
var forbidden = []string{
	"\x1b", "\x07", "\u009b", "\u009d", "\u0090", "\u009f",
	"SGVsbG8=", "evil.example", "http://x.test", "title-a", "title-b", "icon",
	"QUJDRA==", "AAAA", "$qm", "1$r0m", "#0;2;0;0;0", "f=24,s=1,v=1",
}

func checkAllowlist(t *testing.T, f Frame, strict bool) {
	t.Helper()
	if err := f.Validate(); err != nil {
		t.Fatalf("frame outside allowlist: %v", err)
	}
	if !strict {
		return
	}
	text := f.Text()
	for _, bad := range forbidden {
		if strings.Contains(text, bad) {
			t.Fatalf("frame text contains dropped payload %q:\n%q", bad, text)
		}
	}
}

// TestFrameShape guards the "nothing else is representable" rule: the Frame
// types must keep exactly the allowlisted fields.
func TestFrameShape(t *testing.T) {
	want := map[reflect.Type][]string{
		reflect.TypeOf(Frame{}): {"Cols", "Rows", "Lines"},
		reflect.TypeOf(Span{}):  {"Text", "Attr", "FG", "BG"},
		reflect.TypeOf(Color{}): {"Kind", "Index", "R", "G", "B"},
	}
	for typ, fields := range want {
		var got []string
		for i := 0; i < typ.NumField(); i++ {
			got = append(got, typ.Field(i).Name)
		}
		if !reflect.DeepEqual(got, fields) {
			t.Errorf("%s fields = %v, want %v", typ, got, fields)
		}
	}
	if AllAttrs != Bold|Faint|Italic|Underline|Reverse {
		t.Errorf("AllAttrs widened: %#x", uint8(AllAttrs))
	}
	if err := (Frame{Cols: 1, Rows: 1, Lines: []Line{{{Text: "a\x1b[31m"}}}}).Validate(); err == nil {
		t.Error("Validate accepted raw ESC")
	}
	if err := (Frame{Cols: 1, Rows: 1, Lines: []Line{{{Text: "a", Attr: 1 << 6}}}}).Validate(); err == nil {
		t.Error("Validate accepted an unlisted attribute")
	}
}

func TestCorpus(t *testing.T) {
	inputs, err := filepath.Glob(filepath.Join("testdata", "*.in"))
	if err != nil || len(inputs) == 0 {
		t.Fatalf("no corpus files: %v", err)
	}
	for _, c := range candidates() {
		t.Run(c.name, func(t *testing.T) {
			for _, in := range inputs {
				name := strings.TrimSuffix(filepath.Base(in), ".in")
				t.Run(name, func(t *testing.T) {
					data, err := os.ReadFile(in)
					if err != nil {
						t.Fatal(err)
					}
					want, err := os.ReadFile(strings.TrimSuffix(in, ".in") + ".txt")
					if err != nil {
						t.Fatal(err)
					}
					s := c.new(testCols, testRows)
					s.Write(data)
					f := s.Frame()
					checkAllowlist(t, f, true)
					if got := f.Text(); got != string(want) {
						t.Errorf("frame text mismatch\n got: %q\nwant: %q", got, want)
					}
				})
			}
			t.Run("random_1mib", func(t *testing.T) {
				data := randomSeed()
				s := c.new(testCols, testRows)
				// Feed in uneven chunks so sequences split across writes.
				r := rand.New(rand.NewSource(1))
				for off := 0; off < len(data); {
					n := min(1+r.Intn(4096), len(data)-off)
					s.Write(data[off : off+n])
					off += n
					if off%(64<<10) < n {
						checkAllowlist(t, s.Frame(), false)
					}
				}
				f := s.Frame()
				checkAllowlist(t, f, false)
				if !utf8.ValidString(f.Text()) || bytes.ContainsRune([]byte(f.Text()), 0x1b) {
					t.Error("frame text is not clean UTF-8 without ESC")
				}
				// Resize during and after noise must keep working.
				s.Resize(MaxCols+50, MaxRows+50)
				checkAllowlist(t, s.Frame(), false)
				s.Resize(0, 0)
				checkAllowlist(t, s.Frame(), false)
			})
		})
	}
}

// TestAttributes checks that the allowlisted attributes and colors survive.
func TestAttributes(t *testing.T) {
	for _, c := range candidates() {
		t.Run(c.name, func(t *testing.T) {
			s := c.new(testCols, testRows)
			s.Write([]byte("\x1b[1;34mA\x1b[0m\x1b[2mB\x1b[0m\x1b[3mC\x1b[0m\x1b[4mD\x1b[0m\x1b[7mE\x1b[0m" +
				"\x1b[38;5;196mF\x1b[0m\x1b[48;2;1;2;3mG\x1b[0m\x1b[91mH\x1b[0m"))
			f := s.Frame()
			checkAllowlist(t, f, true)
			cell := map[string]Span{}
			for _, sp := range f.Lines[0] {
				for _, r := range sp.Text {
					if r != ' ' {
						cell[string(r)] = sp
					}
				}
			}
			expect := func(ch string, ok func(Span) bool, what string) {
				sp, found := cell[ch]
				if !found || !ok(sp) {
					t.Errorf("%s: span for %q = %+v", what, ch, sp)
				}
			}
			expect("A", func(s Span) bool {
				return s.Attr == Bold && s.FG.Kind == Color16 && s.FG.Index == 4
			}, "bold blue")
			expect("B", func(s Span) bool { return s.Attr == Faint }, "faint")
			expect("C", func(s Span) bool { return s.Attr == Italic }, "italic")
			expect("D", func(s Span) bool { return s.Attr == Underline }, "underline")
			expect("E", func(s Span) bool { return s.Attr == Reverse }, "reverse")
			expect("F", func(s Span) bool {
				return s.FG.Kind == Color256 && s.FG.Index == 196
			}, "256 color")
			expect("G", func(s Span) bool {
				return s.BG.Kind == ColorRGB && s.BG.R == 1 && s.BG.G == 2 && s.BG.B == 3
			}, "24-bit background")
			expect("H", func(s Span) bool {
				return s.FG.Kind == Color16 && s.FG.Index == 9
			}, "bright red 16-color")
		})
	}
}

func TestResize(t *testing.T) {
	for _, c := range candidates() {
		t.Run(c.name, func(t *testing.T) {
			s := c.new(20, 5)
			s.Write([]byte("one\r\ntwo"))
			s.Resize(30, 8)
			f := s.Frame()
			checkAllowlist(t, f, true)
			if f.Cols != 30 || f.Rows != 8 {
				t.Errorf("size after resize = %dx%d, want 30x8", f.Cols, f.Rows)
			}
			if got := f.Text(); got != "one\ntwo\n" {
				t.Errorf("text after resize = %q", got)
			}
		})
	}
}
