package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/web"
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
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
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
	return srv.URL
}
