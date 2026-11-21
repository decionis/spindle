//go:build unix

package record

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A size sent on Config.Resize reaches the command's terminal and becomes an
// "r" event in the recording (S3 allows output and resize only).
func TestResizeIsRecordedAndAppliedToTheTerminal(t *testing.T) {
	var r run
	resize := make(chan Size)
	cfg := baseConfig(&r, newFakeClock(), "/bin/sh", "-c", "trap 'stty size; exit 0' WINCH; echo ready; while :; do sleep 0.05; done")
	cfg.Resize = resize
	wait := start(context.Background(), &r, cfg)
	eventually(t, "ready on the terminal", func() bool { return strings.Contains(r.display.String(), "ready") })
	select {
	case resize <- Size{Cols: 100, Rows: 30}:
	case <-time.After(5 * time.Second):
		t.Fatal("Record did not take the resize")
	}
	wait()
	if r.err != nil {
		t.Fatal(r.err)
	}
	f := r.cast(t)
	var got []string
	for _, e := range f.Events {
		if e.Code == "r" {
			got = append(got, e.Data)
		}
	}
	if len(got) != 1 || got[0] != "100x30" {
		t.Fatalf("resize events = %v", got)
	}
	if !strings.Contains(r.recordedText(t), "30 100") {
		t.Fatalf("the command did not see the new size: %q", r.recordedText(t))
	}
}

// A size outside the cast limits is ignored, not recorded.
func TestResizeOutsideLimitsIsIgnored(t *testing.T) {
	var r run
	resize := make(chan Size, 2)
	resize <- Size{Cols: 0, Rows: 5}
	resize <- Size{Cols: 301, Rows: 5}
	cfg := baseConfig(&r, newFakeClock(), "/bin/sh", "-c", "sleep 0.3; echo done")
	cfg.Resize = resize
	wait := start(context.Background(), &r, cfg)
	wait()
	if r.err != nil {
		t.Fatal(r.err)
	}
	for _, e := range r.cast(t).Events {
		if e.Code == "r" {
			t.Fatalf("recorded %q", e.Data)
		}
	}
}
