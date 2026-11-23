package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

// safeBuffer is a bytes.Buffer that a test can read while a goroutine writes.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeTerm is a terminal that records what the command did to it.
type fakeTerm struct {
	mu           sync.Mutex
	raw          bool
	makeRaw      int
	restores     int
	cols, rows   int
	sawRawInside bool
}

func (f *fakeTerm) MakeRaw() (func() error, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raw = true
	f.makeRaw++
	return func() error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.raw = false
		f.restores++
		return nil
	}, nil
}

func (f *fakeTerm) Size() (int, int, error) {
	if f.cols == 0 {
		return 80, 24, nil
	}
	return f.cols, f.rows, nil
}

func (f *fakeTerm) isRaw() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.raw
}

// castBytes builds a recording file.
func castBytes(t testing.TB, cols, rows int, events ...cast.Event) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := cast.NewWriter(&b, cast.Header{Version: 2, Width: cols, Height: rows, Timestamp: 1})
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

func out(t float64, data string) cast.Event { return cast.Event{Time: t, Code: "o", Data: data} }

// startGateway runs the real web handler on lab IRC and NNTP servers and
// returns its URL (the same arrangement as the web package's recording tests).
func startGateway(t *testing.T) string {
	t.Helper()
	url, _, _ := startGatewayNews(t)
	return url
}

// startGatewayNews also returns the news fixture and its data folder, so a
// test can stop and restart the archive.
func startGatewayNews(t *testing.T) (string, *lab.News, string) {
	t.Helper()
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)
	// Open ties the background reconnect, refresh and retry loop to ctx, so ctx
	// must live as long as the test. Cancel it after w.Close (cleanups run
	// last-in, first-out).
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w, err := workspace.Open(ctx, workspace.Config{WorkspaceID: "cli-rec", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "clirec", Cache: filepath.Join(dir, "ws.json"), Store: filepath.Join(dir, "outbox.db"), Lab: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	h, err := web.NewHandler(w, web.Config{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL, news, dir
}

func TestGatewayQueuedDecisionIsPostedOnceByBackgroundLoop(t *testing.T) {
	url, news, dir := startGatewayNews(t)
	addr := strings.TrimPrefix(news.Endpoint(), "nntp://")
	post := func(path string, in any) (int, map[string]any) {
		body, _ := json.Marshal(in)
		req, _ := http.NewRequest("POST", url+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Spindle-Client", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	status, msg := post("/api/messages", map[string]string{"text": "source for the loop test", "request_id": domain.NewID()})
	if status != 200 {
		t.Fatalf("send: %d %v", status, msg)
	}
	news.Close()
	opID := domain.NewID()
	var art map[string]any
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		// An operation id is idempotent, so retrying the same request is safe.
		var st int
		st, art = post("/api/resurrect", map[string]any{"operation_id": opID, "message_ids": []string{msg["id"].(string)}, "title": "Queued decision", "summary": "Saved while the archive was down."})
		if st == http.StatusAccepted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("decision was not queued while the archive was down: %d %v", st, art)
		}
	}
	id, _ := art["id"].(string)
	news2, err := lab.StartNewsAt(filepath.Join(dir, "news.json"), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news2.Close)
	count := func() int {
		list, err := (wire.NNTP{Endpoint: news2.Endpoint()}).Articles(context.Background())
		if err != nil {
			return -1
		}
		n := 0
		for _, a := range list {
			if a.ID == id {
				n++
			}
		}
		return n
	}
	for deadline := time.Now().Add(10 * time.Second); count() != 1; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("background loop did not post the queued decision: copies=%d", count())
		}
	}
	time.Sleep(200 * time.Millisecond) // a short settle to catch a duplicate post
	if n := count(); n != 1 {
		t.Fatalf("want exactly one article, got %d", n)
	}
}
