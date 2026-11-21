package play

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/screen"
)

func TestKeysChangeTheStateAsDocumented(t *testing.T) {
	s := NewState(60*time.Second, 1)
	if !s.Playing || s.Speed != 1 || s.Pos != 0 {
		t.Fatalf("start state = %+v", s)
	}
	s.Advance(10 * time.Second)
	if s.Pos != 10*time.Second {
		t.Fatalf("pos after 10 s = %v", s.Pos)
	}
	s.Press(KeySpace)
	if s.Playing {
		t.Fatal("Space did not pause")
	}
	s.Advance(10 * time.Second)
	if s.Pos != 10*time.Second {
		t.Fatalf("a paused player moved to %v", s.Pos)
	}
	s.Press(KeySpace)
	if !s.Playing {
		t.Fatal("Space did not resume")
	}
	s.Press(KeyRight)
	if s.Pos != 15*time.Second {
		t.Fatalf("Right: pos = %v, want 15s", s.Pos)
	}
	s.Press(KeyLeft)
	s.Press(KeyLeft)
	s.Press(KeyLeft)
	if s.Pos != 0 {
		t.Fatalf("Left past the start: pos = %v, want 0", s.Pos)
	}
	s.Press(KeyRight)
	s.Press(KeySpeed2)
	if s.Speed != 2 {
		t.Fatalf("speed = %d", s.Speed)
	}
	s.Advance(time.Second)
	if s.Pos != 7*time.Second {
		t.Fatalf("1 s at 2x from 5 s: pos = %v, want 7s", s.Pos)
	}
	s.Press(KeySpeed1)
	if s.Speed != 1 {
		t.Fatalf("speed = %d", s.Speed)
	}
	if s.Quit {
		t.Fatal("quit before q")
	}
	s.Press(KeyQuit)
	if !s.Quit {
		t.Fatal("q did not quit")
	}
}

func TestSeekAndEndStayInsideTheRecording(t *testing.T) {
	s := NewState(12*time.Second, 1)
	s.Press(KeyRight)
	s.Press(KeyRight)
	s.Press(KeyRight)
	if s.Pos != 12*time.Second {
		t.Fatalf("Right past the end: pos = %v", s.Pos)
	}
	s = NewState(12*time.Second, 2)
	s.Advance(30 * time.Second)
	if s.Pos != 12*time.Second || s.Playing {
		t.Fatalf("at the end: pos = %v playing = %v", s.Pos, s.Playing)
	}
	s.Press(KeySpace) // Space at the end plays again from the start
	if !s.Playing || s.Pos != 0 {
		t.Fatalf("Space at the end: pos = %v playing = %v", s.Pos, s.Playing)
	}
}

func TestParseKeys(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []Key
	}{
		{" ", []Key{KeySpace}},
		{"\x1b[D", []Key{KeyLeft}},
		{"\x1b[C", []Key{KeyRight}},
		{"\x1bOD\x1bOC", []Key{KeyLeft, KeyRight}},
		{"1", []Key{KeySpeed1}},
		{"2", []Key{KeySpeed2}},
		{"q", []Key{KeyQuit}},
		{"\x1b", []Key{KeyQuit}},
		{"\x1b[A\x1b[1;5C x", []Key{KeyRight, KeySpace}}, // Up is ignored; Ctrl+Right is Right
		{"zz\x03", nil},
	} {
		got := ParseKeys([]byte(tc.in))
		if len(got) != len(tc.want) {
			t.Errorf("ParseKeys(%q) = %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("ParseKeys(%q) = %v, want %v", tc.in, got, tc.want)
			}
		}
	}
}

func castOf(t *testing.T, events ...cast.Event) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := cast.NewWriter(&b, cast.Header{Version: 2, Width: 40, Height: 5, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if err := w.WriteEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

func TestFromFileSamplesTheScreenOverTime(t *testing.T) {
	data := castOf(t,
		cast.Event{Time: 0.1, Code: "o", Data: "one\r\n"},
		cast.Event{Time: 2.0, Code: "o", Data: "two\r\n"})
	rec, err := FromFile(context.Background(), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if rec.Duration != 2*time.Second {
		t.Fatalf("duration = %v", rec.Duration)
	}
	if got := rec.At(500 * time.Millisecond).Text(); got != "one\n" {
		t.Fatalf("at 0.5 s: %q", got)
	}
	if got := rec.At(rec.Duration).Text(); got != "one\ntwo\n" {
		t.Fatalf("at the end: %q", got)
	}
	if got := rec.At(0).Text(); got != "" {
		t.Fatalf("at 0: %q", got)
	}
}

func TestRenderTextHasNoEscapeAndColorUsesOnlyAllowlistedSGR(t *testing.T) {
	f := screen.Frame{Cols: 10, Rows: 2, Lines: []screen.Line{
		{{Text: "plain "}, {Text: "bold", Attr: screen.Bold | screen.Underline, FG: screen.Color{Kind: screen.Color16, Index: 1}}},
		{{Text: "rgb", FG: screen.Color{Kind: screen.ColorRGB, R: 1, G: 2, B: 3}, BG: screen.Color{Kind: screen.Color256, Index: 200}}},
	}}
	plain, err := Render(f, true)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "plain bold\nrgb" || strings.ContainsRune(plain, 0x1b) {
		t.Fatalf("plain = %q", plain)
	}
	color, err := Render(f, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\x1b[0;1;4;31mbold\x1b[0m", "\x1b[0;38;2;1;2;3;48;5;200mrgb\x1b[0m"} {
		if !strings.Contains(color, want) {
			t.Errorf("colored output %q lacks %q", color, want)
		}
	}
}

func TestRenderRefusesAFrameOutsideTheAllowlist(t *testing.T) {
	bad := screen.Frame{Cols: 10, Rows: 1, Lines: []screen.Line{{{Text: "hi\x1b]52;c;AAAA\x07"}}}}
	if out, err := Render(bad, true); err == nil || out != "" {
		t.Fatalf("Render = %q, %v", out, err)
	}
}

func TestDecodeFramesFromGatewayJSON(t *testing.T) {
	body := `{"asset_id":"a","from":0,"to":60000,"frames":[
	 {"ms":0,"cols":20,"rows":2,"lines":[[{"text":"hi","attrs":["bold"],"fg":{"kind":"16","index":2},"bg":{"kind":"default"}}]]},
	 {"ms":250,"cols":20,"rows":2,"lines":[]}]}`
	frames, err := DecodeFrames(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[0].At != 0 || frames[1].At != 250*time.Millisecond {
		t.Fatalf("frames = %+v", frames)
	}
	span := frames[0].Screen.Lines[0][0]
	if span.Text != "hi" || span.Attr != screen.Bold || span.FG.Kind != screen.Color16 || span.FG.Index != 2 {
		t.Fatalf("span = %+v", span)
	}
	// A gateway that sends an escape inside text is refused, not drawn.
	evil := strings.Replace(body, `"text":"hi"`, `"text":"h\u001b[2Ji"`, 1)
	if _, err := DecodeFrames(strings.NewReader(evil)); err == nil {
		t.Fatal("a frame with an ESC in its text was accepted")
	}
	unknown := strings.Replace(body, `"bold"`, `"blink"`, 1)
	if _, err := DecodeFrames(strings.NewReader(unknown)); err == nil {
		t.Fatal("an attribute outside the allowlist was accepted")
	}
}
