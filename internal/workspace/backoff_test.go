package workspace

import (
	"context"
	"testing"
	"time"
)

func TestReconnectDelayGrowsAndCaps(t *testing.T) {
	mid := func() float64 { return 0.5 } // factor 1.0: no jitter
	want := []time.Duration{0, 3 * time.Second, 6 * time.Second, 12 * time.Second, 24 * time.Second, 48 * time.Second, time.Minute, time.Minute}
	for failures, expected := range want {
		if got := reconnectDelay(failures, mid); got != expected {
			t.Errorf("failures=%d: got %v, want %v", failures, got, expected)
		}
	}
	if got := reconnectDelay(1000, mid); got != time.Minute {
		t.Errorf("large failure count must stay capped, got %v", got)
	}
}

func TestReconnectDelayJitterStaysInBounds(t *testing.T) {
	low, high := reconnectDelay(3, func() float64 { return 0 }), reconnectDelay(3, func() float64 { return 0.999999 })
	if low != time.Duration(float64(12*time.Second)*0.8) {
		t.Errorf("low jitter bound wrong: %v", low)
	}
	if high <= 12*time.Second || high > time.Duration(float64(12*time.Second)*1.2) {
		t.Errorf("high jitter bound wrong: %v", high)
	}
}

func TestConnectBacksOffAfterFailureAndSkipsWhileWaiting(t *testing.T) {
	w := &Workspace{config: Config{IRC: "http://invalid.example", Nick: "tester"}, listeners: map[chan struct{}]bool{}}
	ctx := context.Background()

	w.connect(ctx) // fails fast: unsupported scheme
	if w.ircFailures != 1 || !w.retryAfter.After(time.Now()) {
		t.Fatalf("first failure must schedule a delayed retry: failures=%d retryAfter=%v", w.ircFailures, w.retryAfter)
	}
	deadline := w.retryAfter
	w.connect(ctx) // inside the backoff window: must not attempt again
	if w.ircFailures != 1 || !w.retryAfter.Equal(deadline) {
		t.Fatalf("connect attempted during backoff: failures=%d", w.ircFailures)
	}

	w.retryAfter = time.Now().Add(-time.Second) // window over
	w.connect(ctx)
	if w.ircFailures != 2 {
		t.Fatalf("second failure not counted: %d", w.ircFailures)
	}
	if w.retryAfter.Sub(time.Now()) < 4*time.Second { // 6 s +/-20% => at least 4.8 s
		t.Fatalf("second delay must be longer than the first: %v", time.Until(w.retryAfter))
	}
}
