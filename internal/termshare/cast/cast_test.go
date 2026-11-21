package cast

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func validFile(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := NewWriter(&buf, Header{Version: 2, Width: 80, Height: 24, Timestamp: 1790000000, Title: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(w.WriteOutput(0.5, "hello \x1b[1mworld\x1b[0m\r\n <&> \u00e9"))
	must(w.WriteResize(1.25, 100, 30))
	must(w.WriteOutput(1.25, "same time is fine"))
	must(w.WriteOutput(3, "bye"))
	return buf.Bytes()
}

func TestRoundTripExact(t *testing.T) {
	orig := validFile(t)
	f, err := Read(bytes.NewReader(orig))
	if err != nil {
		t.Fatal(err)
	}
	if f.Header.Width != 80 || f.Header.Height != 24 || f.Header.Title != "demo" || len(f.Events) != 4 {
		t.Fatalf("unexpected parse: %+v", f)
	}
	var out bytes.Buffer
	w, err := NewWriter(&out, f.Header)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range f.Events {
		if err := w.WriteEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(orig, out.Bytes()) {
		t.Fatalf("round trip differs:\n%q\n%q", orig, out.Bytes())
	}
}

func TestOptionalTitleOmitted(t *testing.T) {
	var buf bytes.Buffer
	if _, err := NewWriter(&buf, Header{Version: 2, Width: 1, Height: 1}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "title") {
		t.Fatalf("title should be omitted: %s", buf.String())
	}
}

func hdr() string { return `{"version":2,"width":80,"height":24,"timestamp":1}` + "\n" }

func TestWriterRejectsInputAndUnknown(t *testing.T) {
	w, _ := NewWriter(io.Discard, Header{Version: 2, Width: 80, Height: 24})
	if err := w.WriteEvent(Event{Time: 1, Code: "i", Data: "secret"}); !errors.Is(err, ErrInputEvent) {
		t.Fatalf("input: %v", err)
	}
	for _, c := range []string{"m", "x", "", "O", "oo"} {
		if err := w.WriteEvent(Event{Time: 1, Code: c, Data: "x"}); !errors.Is(err, ErrUnknownEvent) {
			t.Fatalf("code %q: %v", c, err)
		}
	}
}

func TestReaderRejectsInputAndUnknown(t *testing.T) {
	if _, err := Read(strings.NewReader(hdr() + `[1,"i","pw"]` + "\n")); !errors.Is(err, ErrInputEvent) {
		t.Fatalf("input: %v", err)
	}
	if _, err := Read(strings.NewReader(hdr() + `[1,"m","x"]` + "\n")); !errors.Is(err, ErrUnknownEvent) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestBackwardsTime(t *testing.T) {
	w, _ := NewWriter(io.Discard, Header{Version: 2, Width: 80, Height: 24})
	if err := w.WriteOutput(2, "a"); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteOutput(1.9, "b"); !errors.Is(err, ErrTimeBackwards) {
		t.Fatalf("writer: %v", err)
	}
	if _, err := Read(strings.NewReader(hdr() + `[2,"o","a"]` + "\n" + `[1.9,"o","b"]` + "\n")); !errors.Is(err, ErrTimeBackwards) {
		t.Fatalf("reader: %v", err)
	}
	if err := w.WriteOutput(-1, "b"); err == nil {
		t.Fatal("negative time accepted")
	}
}

func wantLimit(t *testing.T, err error, l Limit) {
	t.Helper()
	var le *LimitError
	if !errors.As(err, &le) || le.Limit != l {
		t.Fatalf("want limit %q, got %v", l, err)
	}
	if !strings.Contains(err.Error(), string(l)) {
		t.Fatalf("message does not name the limit: %v", err)
	}
}

func TestSizeLimits(t *testing.T) {
	_, err := NewWriter(io.Discard, Header{Version: 2, Width: 301, Height: 24})
	wantLimit(t, err, LimitSize)
	_, err = NewWriter(io.Discard, Header{Version: 2, Width: 80, Height: 101})
	wantLimit(t, err, LimitSize)
	_, err = Read(strings.NewReader(`{"version":2,"width":301,"height":24}` + "\n"))
	wantLimit(t, err, LimitSize)
	_, err = Read(strings.NewReader(`{"version":2,"width":80,"height":101}` + "\n"))
	wantLimit(t, err, LimitSize)

	w, _ := NewWriter(io.Discard, Header{Version: 2, Width: 80, Height: 24})
	wantLimit(t, w.WriteResize(1, 301, 24), LimitSize)
	wantLimit(t, w.WriteResize(1, 80, 101), LimitSize)
	if err := w.WriteResize(1, 300, 100); err != nil {
		t.Fatalf("max size must be allowed: %v", err)
	}
	_, err = Read(strings.NewReader(hdr() + `[1,"r","301x24"]` + "\n"))
	wantLimit(t, err, LimitSize)
	_, err = Read(strings.NewReader(hdr() + `[1,"r","80x101"]` + "\n"))
	wantLimit(t, err, LimitSize)
	for _, bad := range []string{"80", "axb", "0x5", "-1x5", "80x24x1", "80X24"} {
		if _, err := Read(strings.NewReader(hdr() + `[1,"r","` + bad + `"]` + "\n")); err == nil {
			t.Fatalf("resize %q accepted", bad)
		}
	}
}

func TestBadHeader(t *testing.T) {
	for _, h := range []string{
		`{"version":3,"width":80,"height":24}`,
		`{"width":80,"height":24}`,
		`{"version":2,"width":0,"height":24}`,
		`not json`,
		``,
	} {
		if _, err := Read(strings.NewReader(h + "\n")); err == nil {
			t.Fatalf("header %q accepted", h)
		}
	}
}

func TestOutputLimit(t *testing.T) {
	var buf bytes.Buffer
	w, _ := NewWriter(&buf, Header{Version: 2, Width: 80, Height: 24})
	chunk := strings.Repeat("a", 1<<20)
	if err := w.WriteOutput(1, chunk); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteOutput(2, chunk); err != nil {
		t.Fatalf("exactly 2 MiB must be allowed: %v", err)
	}
	before := buf.Len()
	wantLimit(t, w.WriteOutput(3, "b"), LimitOutput)
	if buf.Len() != before {
		t.Fatal("rejected event was written")
	}

	// Reader: 2 MiB + 1 byte of data over several lines.
	var in strings.Builder
	in.WriteString(hdr())
	in.WriteString(`[1,"o","` + chunk + `"]` + "\n")
	in.WriteString(`[2,"o","` + chunk + `"]` + "\n")
	in.WriteString(`[3,"o","b"]` + "\n")
	_, err := Read(strings.NewReader(in.String()))
	wantLimit(t, err, LimitOutput)
}

func TestDurationLimit(t *testing.T) {
	w, _ := NewWriter(io.Discard, Header{Version: 2, Width: 80, Height: 24})
	if err := w.WriteOutput(300, "a"); err != nil {
		t.Fatalf("exactly 5 minutes must be allowed: %v", err)
	}
	wantLimit(t, w.WriteOutput(300.001, "a"), LimitDuration)
	wantLimit(t, w.WriteResize(301, 80, 24), LimitDuration)

	_, err := Read(strings.NewReader(hdr() + `[300.5,"o","a"]` + "\n"))
	wantLimit(t, err, LimitDuration)
	if _, err := Read(strings.NewReader(hdr() + `[300,"o","a"]` + "\n")); err != nil {
		t.Fatalf("300 s must be allowed: %v", err)
	}
}

// countingReader serves endless bytes and counts how many were handed out.
type countingReader struct {
	n    int
	line []byte
}

func (c *countingReader) Read(p []byte) (int, error) {
	n := copy(p, c.line)
	c.n += n
	return n, nil
}

func TestReaderBoundedRead(t *testing.T) {
	// Hostile: a valid header, then one endless line with no newline.
	cr := &countingReader{line: bytes.Repeat([]byte("a"), 4096)}
	hostile := io.MultiReader(strings.NewReader(hdr()+`[1,"o","`), cr)
	_, err := Read(hostile)
	if err == nil {
		t.Fatal("hostile file accepted")
	}
	wantLimit(t, err, LimitBytes)
	// 64 KiB header allowance, plus the one byte the reader takes to tell
	// "at the cap" from "over the cap".
	const allowance = 64<<10 + 1
	if cr.n > MaxOutputBytes+allowance {
		t.Fatalf("read %d bytes, more than %d", cr.n, MaxOutputBytes+allowance)
	}

	// Hostile header line with no newline.
	cr2 := &countingReader{line: bytes.Repeat([]byte("{"), 4096)}
	if _, err := Read(cr2); err == nil {
		t.Fatal("hostile header accepted")
	}
	if cr2.n > MaxOutputBytes+allowance {
		t.Fatalf("header: read %d bytes", cr2.n)
	}
}

func TestMalformedEvents(t *testing.T) {
	for _, l := range []string{
		`[1,"o"]`, `[1,"o","a","b"]`, `["1","o","a"]`, `[1,5,"a"]`, `[1,"o",5]`, `{}`, `[1,"o","a"] x`, ``,
	} {
		if _, err := Read(strings.NewReader(hdr() + l + "\n")); err == nil {
			t.Fatalf("event %q accepted", l)
		}
	}
}

func TestMissingFinalNewlineAccepted(t *testing.T) {
	f, err := Read(strings.NewReader(hdr() + `[1,"o","a"]`))
	if err != nil || len(f.Events) != 1 {
		t.Fatalf("%v %+v", err, f)
	}
}
