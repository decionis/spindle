//go:build unix

package record

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
)

// A live share runs the command with no cast file: the output reaches the
// display, nothing else keeps it, and the 2 MiB recording limit does not apply.
func TestNoRecordingShowsOutputWithoutAFileOrTheOutputLimit(t *testing.T) {
	display := &safeBuffer{}
	cfg := Config{Command: "sh", Args: []string{"-c", "head -c 3000000 /dev/zero | tr '\\0' z; printf END"}, Cols: 80, Rows: 24, NoRecording: true, Display: display, KillGrace: 200 * time.Millisecond}
	res, err := Record(context.Background(), cfg)
	if err != nil || res.Reason != StopExited {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if res.OutputBytes != 0 {
		t.Fatalf("OutputBytes = %d, want 0 (nothing is recorded)", res.OutputBytes)
	}
	if got := display.String(); len(got) < cast.MaxOutputBytes || !strings.HasSuffix(got, "END") {
		t.Fatalf("display got %d bytes, want more than the %d-byte recording limit and the final END", len(got), cast.MaxOutputBytes)
	}
}

func TestNoRecordingRefusesAnOutputWriterAndABadSize(t *testing.T) {
	if _, err := Record(context.Background(), Config{Command: "true", Cols: 80, Rows: 24, NoRecording: true, Output: &bytes.Buffer{}}); err == nil {
		t.Error("NoRecording with an Output writer accepted")
	}
	for _, sz := range [][2]int{{0, 24}, {80, 0}, {cast.MaxCols + 1, 24}, {80, cast.MaxRows + 1}} {
		if _, err := Record(context.Background(), Config{Command: "true", Cols: sz[0], Rows: sz[1], NoRecording: true}); err == nil {
			t.Errorf("size %v accepted", sz)
		}
	}
}

func TestNoRecordingStillAppliesValidResizes(t *testing.T) {
	display := &safeBuffer{}
	sizes := make(chan Size, 1)
	sizes <- Size{Cols: 500, Rows: 5} // outside the limits: ignored
	cfg := Config{Command: "sh", Args: []string{"-c", "sleep 0.3; stty size"}, Cols: 80, Rows: 24, NoRecording: true, Display: display, Resize: sizes, KillGrace: 200 * time.Millisecond}
	go func() {
		time.Sleep(100 * time.Millisecond)
		sizes <- Size{Cols: 100, Rows: 30}
	}()
	if _, err := Record(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(display.String(), "30 100") {
		t.Fatalf("stty size = %q, want 30 100", display.String())
	}
}
