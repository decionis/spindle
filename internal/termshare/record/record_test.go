package record

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestFormatStatus(t *testing.T) {
	got := FormatStatus(Status{Elapsed: 65 * time.Second, Remaining: 235 * time.Second}, "Press Ctrl-D to stop.")
	for _, want := range []string{"Recording", "1:05", "3:55", "stop"} {
		if !strings.Contains(got, want) {
			t.Errorf("status %q lacks %q", got, want)
		}
	}
	if strings.ContainsRune(got, '\x1b') {
		t.Errorf("status %q contains an escape; it must not rely on color", got)
	}
}

func TestFormatStatusEdges(t *testing.T) {
	got := FormatStatus(Status{Elapsed: 0, Remaining: MaxDuration}, "stop")
	if !strings.Contains(got, "0:00") || !strings.Contains(got, "5:00") {
		t.Errorf("start: %q", got)
	}
	got = FormatStatus(Status{Elapsed: MaxDuration + time.Second, Remaining: -time.Second}, "stop")
	if !strings.Contains(got, "0:00") {
		t.Errorf("negative remaining must show 0:00: %q", got)
	}
	got = FormatStatus(Status{Elapsed: 600*time.Second + 5*time.Second, Remaining: 0}, "stop")
	if !strings.Contains(got, "10:05") {
		t.Errorf("minutes above 9: %q", got)
	}
}

func TestStopReasonMessages(t *testing.T) {
	cases := map[StopReason]string{
		StopTimeLimit:   "Recording stopped: 5-minute limit.",
		StopOutputLimit: "Recording stopped: 2 MiB limit.",
	}
	for r, want := range cases {
		if got := r.Message(); got != want {
			t.Errorf("reason %d: %q, want %q", r, got, want)
		}
	}
	seen := map[string]bool{}
	for _, r := range []StopReason{StopExited, StopCancelled, StopTimeLimit, StopOutputLimit} {
		m := r.Message()
		if m == "" || seen[m] {
			t.Errorf("reason %d has empty or duplicate message %q", r, m)
		}
		seen[m] = true
	}
}

func TestUnsupportedMessageMatchesDesign(t *testing.T) {
	var err error = ErrUnsupported{}
	var u ErrUnsupported
	if !errors.As(err, &u) {
		t.Fatal("errors.As failed")
	}
	if err.Error() != "Recording is not available on this platform in this release. Playback works." {
		t.Errorf("message: %q", err.Error())
	}
}

func TestOldWindowsBuildIsRefusedWithAPlainMessage(t *testing.T) {
	if err := checkWindowsBuild(MinWindowsBuild); err != nil {
		t.Fatalf("build %d refused: %v", MinWindowsBuild, err)
	}
	err := checkWindowsBuild(17134)
	var u ErrUnsupported
	if !errors.As(err, &u) || u.Build != 17134 {
		t.Fatalf("err = %v", err)
	}
	want := "Recording on Windows needs Windows 10 version 1809 (build 17763) or later. This is build 17134. Playback works."
	if err.Error() != want {
		t.Errorf("message %q, want %q", err.Error(), want)
	}
}

func TestUTF8SplitterJoinsSplitRunes(t *testing.T) {
	euro := []byte("€") // 3 bytes
	var s utf8Splitter
	var out strings.Builder
	out.WriteString(s.split([]byte("a")))
	out.WriteString(s.split(euro[:1]))
	out.WriteString(s.split(euro[1:2]))
	out.WriteString(s.split(append(append([]byte{}, euro[2:]...), 'b')))
	out.WriteString(s.flush())
	if out.String() != "a€b" {
		t.Errorf("got %q", out.String())
	}
}

func TestUTF8SplitterEveryOutputIsValid(t *testing.T) {
	in := []byte("ok \xff\xfe é \xe2\x82 x \xf0\x9f\x98\x80 \xc0\xaf end \xe2")
	for size := 1; size <= len(in); size++ {
		var s utf8Splitter
		var out strings.Builder
		for i := 0; i < len(in); i += size {
			end := min(i+size, len(in))
			piece := s.split(in[i:end])
			if !utf8.ValidString(piece) {
				t.Fatalf("size %d: invalid piece %q", size, piece)
			}
			out.WriteString(piece)
		}
		tail := s.flush()
		if !utf8.ValidString(tail) {
			t.Fatalf("size %d: invalid flush %q", size, tail)
		}
		out.WriteString(tail)
		if !strings.Contains(out.String(), "é") || !strings.Contains(out.String(), "\U0001F600") {
			t.Errorf("size %d: valid runes lost: %q", size, out.String())
		}
	}
}
