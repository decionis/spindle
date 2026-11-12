// Package measure collects performance samples for P6 validation.
//
// Measured properties (brief.implement.md P6):
//   - Install time: not measurable here; documented in README
//   - Cold start: time from workspace.Open() to first IRC+NNTP ready
//   - Local action latency: Send, Resurrect, Reply round-trip
//   - Reconnect recovery: IRC disconnect → reconnect in background ticker
//   - Keyboard completion: not measurable without TTY; excluded
//
// These are reported as observed samples, not guaranteed targets. Run on a
// quiet machine and document the hardware in the submission.
package measure

import (
	"context"
	"fmt"
	"io"
	"time"
)

// Sample is one latency observation.
type Sample struct {
	Label    string
	Duration time.Duration
	Err      error
}

// Report writes tab-separated samples to w. If a sample has an error, it is
// reported as FAIL with the error string; otherwise PASS with the duration.
func Report(w io.Writer, samples []Sample) {
	fmt.Fprintln(w, "label\tresult\tduration_ms\tnote")
	for _, s := range samples {
		if s.Err != nil {
			fmt.Fprintf(w, "%s\tFAIL\t-\t%s\n", s.Label, s.Err)
		} else {
			fmt.Fprintf(w, "%s\tPASS\t%.1f\t-\n", s.Label, float64(s.Duration.Milliseconds()))
		}
	}
}

// Time runs fn and returns a Sample with its elapsed duration.
func Time(label string, fn func() error) Sample {
	start := time.Now()
	err := fn()
	return Sample{Label: label, Duration: time.Since(start), Err: err}
}

// TimeCtx runs fn with a context deadline.
func TimeCtx(label string, ctx context.Context, fn func(context.Context) error) Sample {
	start := time.Now()
	err := fn(ctx)
	return Sample{Label: label, Duration: time.Since(start), Err: err}
}
