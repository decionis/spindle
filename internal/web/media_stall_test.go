package web_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

// R14: stalled image uploads must not block chat or saving a decision, and
// each stalled upload must end on its own after the read deadline.
func TestStalledImageUploadsDoNotBlockChatOrDecisions(t *testing.T) {
	srv, w := openTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	source, err := w.Send(ctx, "source for the stalled upload test", domain.NewID())
	cancel()
	if err != nil {
		t.Fatal("send source:", err)
	}

	// Three uploads send headers, then never send a body. That is more than the
	// two render workers, so any shared lock or worker would show as a stall.
	const stalled = 3
	type outcome struct {
		status  int
		elapsed time.Duration
		err     error
	}
	results := make(chan outcome, stalled)
	pipes := make([]*io.PipeWriter, stalled)
	var wg sync.WaitGroup
	for i := range stalled {
		pr, pw := io.Pipe()
		pipes[i] = pw
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/media?filename=stall.png&alt=stalled", pr)
			if err != nil {
				results <- outcome{err: err}
				return
			}
			req.Header.Set("Content-Type", "image/png")
			req.Header.Set("X-Spindle-Client", "1")
			start := time.Now()
			resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
			if err != nil {
				results <- outcome{err: err, elapsed: time.Since(start)}
				return
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			results <- outcome{status: resp.StatusCode, elapsed: time.Since(start)}
		}()
	}
	t.Cleanup(func() {
		for _, pw := range pipes {
			pw.Close()
		}
		wg.Wait()
	})
	time.Sleep(300 * time.Millisecond) // let the uploads reach the server

	// Chat and decision saving must answer quickly while the uploads hang.
	timed := func(label, path, body string, want int) {
		t.Helper()
		start := time.Now()
		resp := do(t, "POST", srv.URL+path, body)
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("%s took %v while uploads were stalled", label, elapsed)
		}
		if resp.StatusCode != want {
			t.Errorf("%s: want %d, got %d", label, want, resp.StatusCode)
		}
	}
	timed("chat message", "/api/messages", `{"text":"chat during stalled upload","request_id":"0a0b0c0d0e0f1011"}`, 200)
	raw, _ := json.Marshal(map[string]any{
		"operation_id": domain.NewID(),
		"message_ids":  []string{source.ID},
		"title":        "Saved during a stalled upload",
		"summary":      "The decision text stays available.",
	})
	timed("save decision", "/api/resurrect", string(raw), 200)
	start := time.Now()
	resp := do(t, "GET", srv.URL+"/api/state", "")
	var state map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		t.Fatal("state:", err)
	}
	resp.Body.Close()
	if time.Since(start) > time.Second {
		t.Errorf("state took %v while uploads were stalled", time.Since(start))
	}

	// Each stalled upload must end by itself, with an error status, near the
	// two-second read deadline. Closing the pipe is not what ends them.
	for range stalled {
		select {
		case r := <-results:
			if r.err != nil {
				// A server-side close after the deadline is also an end.
				if !strings.Contains(r.err.Error(), "EOF") && !strings.Contains(r.err.Error(), "reset") {
					t.Errorf("stalled upload ended with unexpected error: %v", r.err)
				}
			} else if r.status < 400 {
				t.Errorf("stalled upload reported success: %d", r.status)
			}
			if r.elapsed > 6*time.Second {
				t.Errorf("stalled upload lasted %v; the read deadline is 2 s", r.elapsed)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("a stalled upload never ended")
		}
	}
}
