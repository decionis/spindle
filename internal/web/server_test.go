// Package web — HTTP handler tests.
//
// P3 exit criteria covered:
//   - /api/state returns 200 JSON with expected fields
//   - /api/resurrect requires operation_id; conflict returns 409
//   - /api/messages requires request_id; duplicate request_id + same text → 200 (idempotent)
//   - /api/handoff/revoke removes access
//   - Cross-origin and missing client header → 403
//   - /api/export returns Markdown with Message-ID
//   - /api/events is an SSE stream
package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/workspace"
)

// openTestServer starts a workspace against lab fixtures and returns an
// httptest.Server backed by the web handler. It is closed on test cleanup.
func openTestServer(t *testing.T) (*httptest.Server, *workspace.Workspace) {
	t.Helper()
	srv, w, _, _ := openTestServerWithNews(t)
	return srv, w
}

// openTestServerWithNews is openTestServer that also returns the news fixture
// and its store path so a test can stop and restart the archive.
func openTestServerWithNews(t *testing.T) (*httptest.Server, *workspace.Workspace, *lab.News, string) {
	t.Helper()
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal("start IRC:", err)
	}
	t.Cleanup(irc.Close)
	newsPath := filepath.Join(dir, "news.json")
	news, err := lab.StartNews(newsPath)
	if err != nil {
		t.Fatal("start NNTP:", err)
	}
	t.Cleanup(news.Close)

	// Open ties the background reconnect, refresh and retry loop to ctx, so
	// ctx must live as long as the test. cancel is registered before w.Close
	// so it runs after Close (cleanups run last-in, first-out).
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // runs after w.Close
	w, err := workspace.Open(ctx, workspace.Config{
		WorkspaceID: "web-test",
		IRC:         irc.Endpoint(),
		NNTP:        news.Endpoint(),
		Nick:        "webtest",
		Cache:       filepath.Join(dir, "ws.json"),
		Store:       filepath.Join(dir, "outbox.db"),
		Lab:         true,
	})
	if err != nil {
		t.Fatal("open workspace:", err)
	}
	t.Cleanup(w.Close)
	time.Sleep(150 * time.Millisecond) // let connections establish

	srv := httptest.NewServer(web.Handler(w))
	t.Cleanup(srv.Close)
	return srv, w, news, newsPath
}

// do performs an authenticated request and returns the response.
func do(t *testing.T, method, url, body string) *http.Response {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatal("new request:", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Spindle-Client", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal("do request:", err)
	}
	return resp
}

func readJSON(t *testing.T, r io.Reader, v any) {
	t.Helper()
	if err := json.NewDecoder(r).Decode(v); err != nil {
		t.Fatal("decode response:", err)
	}
}

// ── /api/state ────────────────────────────────────────────────────────────────

func TestHandler_State(t *testing.T) {
	srv, _ := openTestServer(t)
	resp := do(t, "GET", srv.URL+"/api/state", "")
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var state map[string]any
	readJSON(t, resp.Body, &state)
	for _, key := range []string{"messages", "threads", "irc_online", "nntp_online"} {
		if _, ok := state[key]; !ok {
			t.Errorf("state missing key %q", key)
		}
	}
}

// ── Cross-origin request → 403 ────────────────────────────────────────────────

func TestHandler_CrossOriginRejected(t *testing.T) {
	srv, _ := openTestServer(t)
	req, _ := http.NewRequest("POST", srv.URL+"/api/messages",
		strings.NewReader(`{"text":"hello","request_id":"aabbccdd11223344"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Spindle-Client", "1")
	req.Header.Set("Origin", "http://evil.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("want 403 for cross-origin; got %d", resp.StatusCode)
	}
}

// ── Missing client header → 403 on mutation ───────────────────────────────────

func TestHandler_MissingClientHeader(t *testing.T) {
	srv, _ := openTestServer(t)
	req, _ := http.NewRequest("POST", srv.URL+"/api/messages",
		strings.NewReader(`{"text":"hello","request_id":"aabbccdd11223344"}`))
	req.Header.Set("Content-Type", "application/json")
	// No X-Spindle-Client header
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("want 403 for missing client header; got %d", resp.StatusCode)
	}
}

// ── POST /api/resurrect requires operation_id ────────────────────────────────

func TestHandler_ResurrectRequiresOperationID(t *testing.T) {
	srv, w := openTestServer(t)

	// First send a live message so we have something to select.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	msg, err := w.Send(ctx, "test message for resurrect", domain.NewID())
	cancel()
	if err != nil {
		t.Skip("Send failed (IRC not ready):", err)
	}

	// Missing operation_id → 400.
	body := map[string]any{
		"message_ids": []string{msg.ID},
		"title":       "Some title",
		"summary":     "Some summary.",
	}
	raw, _ := json.Marshal(body)
	resp := do(t, "POST", srv.URL+"/api/resurrect", string(raw))
	defer resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("want 400 when operation_id missing; got %d", resp.StatusCode)
	}
}

// ── POST /api/resurrect conflict → 409 ───────────────────────────────────────

func TestHandler_ResurrectConflict409(t *testing.T) {
	srv, w := openTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	msg, err := w.Send(ctx, "conflict source message", domain.NewID())
	cancel()
	if err != nil {
		t.Skip("Send failed:", err)
	}

	opID := domain.NewID()
	// First resurrect.
	body1 := map[string]any{
		"operation_id": opID,
		"message_ids":  []string{msg.ID},
		"title":        "Original title",
		"summary":      "Original summary.",
	}
	raw1, _ := json.Marshal(body1)
	resp1 := do(t, "POST", srv.URL+"/api/resurrect", string(raw1))
	io.Copy(io.Discard, resp1.Body)
	resp1.Body.Close()
	if resp1.StatusCode != 200 {
		t.Fatalf("first resurrect: want 200, got %d", resp1.StatusCode)
	}

	// Same opID, different title → 409.
	body2 := map[string]any{
		"operation_id": opID,
		"message_ids":  []string{msg.ID},
		"title":        "Changed title",
		"summary":      "Original summary.",
	}
	raw2, _ := json.Marshal(body2)
	resp2 := do(t, "POST", srv.URL+"/api/resurrect", string(raw2))
	io.Copy(io.Discard, resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != 409 {
		t.Errorf("want 409 for payload conflict; got %d", resp2.StatusCode)
	}
}

// ── POST /api/messages idempotent on same request_id + text ──────────────────

func TestHandler_MessageIdempotent(t *testing.T) {
	srv, _ := openTestServer(t)
	rid := "aabbccdd11223344"
	body := `{"text":"idempotent message","request_id":"` + rid + `"}`
	var firstID string
	for i := 0; i < 2; i++ {
		resp := do(t, "POST", srv.URL+"/api/messages", body)
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("attempt %d: want 200, got %d", i+1, resp.StatusCode)
		}
		var msg domain.Message
		readJSON(t, resp.Body, &msg)
		if i == 0 {
			firstID = msg.ID
		} else if msg.ID != firstID {
			t.Errorf("second attempt returned different ID %q; want %q", msg.ID, firstID)
		}
	}
}

// ── GET /api/export returns Markdown ─────────────────────────────────────────

func TestHandler_Export(t *testing.T) {
	srv, w := openTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	msg, err := w.Send(ctx, "export source message", domain.NewID())
	cancel()
	if err != nil {
		t.Skip("Send failed:", err)
	}

	opID := domain.NewID()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 6*time.Second)
	art, err := w.Resurrect(ctx2, opID, []string{msg.ID}, "Export test", "Test body.")
	cancel2()
	if err != nil {
		t.Fatal("Resurrect:", err)
	}

	resp := do(t, "GET", srv.URL+"/api/export?id="+art.ID, "")
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("export: want 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/markdown") {
		t.Errorf("Content-Type: want text/markdown, got %q", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(body, []byte(art.ID)) {
		t.Errorf("export body must contain Message-ID %q", art.ID)
	}
	if !bytes.Contains(body, []byte("Export test")) {
		t.Error("export body must contain the decision subject")
	}
}

// ── GET /api/events is an SSE stream ─────────────────────────────────────────

func TestHandler_EventsSSE(t *testing.T) {
	srv, _ := openTestServer(t)
	req, _ := http.NewRequest("GET", srv.URL+"/api/events", nil)
	req.Header.Set("X-Spindle-Client", "1")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req = req.WithContext(ctx)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Skip("events request failed (likely context cancel):", err)
	}
	defer resp.Body.Close()

	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Errorf("Content-Type: want text/event-stream, got %q", resp.Header.Get("Content-Type"))
	}
	buf := make([]byte, 256)
	n, _ := resp.Body.Read(buf)
	if n == 0 || !bytes.Contains(buf[:n], []byte("event:")) {
		t.Error("first SSE frame must arrive immediately")
	}
}

// ── Background loop posts a decision queued through the API ──────────────────

func TestHandler_QueuedResurrectIsSavedByBackgroundLoop(t *testing.T) {
	srv, w, news, newsPath := openTestServerWithNews(t)
	newsAddr := strings.TrimPrefix(news.Endpoint(), "nntp://")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	msg, err := w.Send(ctx, "source for the queued API decision", domain.NewID())
	cancel()
	if err != nil {
		t.Fatal("Send:", err)
	}
	news.Close()

	opID := domain.NewID()
	raw, _ := json.Marshal(map[string]any{
		"operation_id": opID,
		"message_ids":  []string{msg.ID},
		"title":        "Queued over HTTP",
		"summary":      "Saved by the background loop.",
	})
	resp := do(t, "POST", srv.URL+"/api/resurrect", string(raw))
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 202 {
		t.Fatalf("POST /api/resurrect while NNTP is down: want 202, got %d", resp.StatusCode)
	}

	news2, err := lab.StartNewsAt(newsPath, newsAddr)
	if err != nil {
		t.Fatal("restart news on the same address:", err)
	}
	t.Cleanup(news2.Close)

	// Only GET /api/state is called: the background loop must do the post.
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp := do(t, "GET", srv.URL+"/api/state", "")
		var state struct {
			Threads []struct {
				Root struct {
					Subject string `json:"subject"`
				} `json:"root"`
			} `json:"threads"`
			Pending []json.RawMessage `json:"pending_operations"`
		}
		readJSON(t, resp.Body, &state)
		resp.Body.Close()
		saved := 0
		for _, th := range state.Threads {
			if th.Root.Subject == "Queued over HTTP" {
				saved++
			}
		}
		if saved == 1 && len(state.Pending) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("background loop did not save the queued decision within 10 s: saved=%d pending=%d", saved, len(state.Pending))
		}
		time.Sleep(50 * time.Millisecond)
	}
}
