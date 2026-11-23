//go:build windows

package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// winGateway is the smallest stand-in for the share routes: it keeps the
// output and counts stop requests.
type winGateway struct {
	*httptest.Server
	mu    sync.Mutex
	out   bytes.Buffer
	stops int
}

func newWinGateway(t *testing.T) *winGateway {
	g := &winGateway{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/shares", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		_, _ = io.WriteString(w, `{"id":"s1","started":"2026-01-01T00:00:00Z"}`)
	})
	mux.HandleFunc("POST /api/shares/s1/links", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"url":"http://gw.test/watch#code=CODE1","expires":"2099-01-01T00:00:00Z"}`)
	})
	mux.HandleFunc("POST /api/shares/s1/output", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.out.Write(body)
		g.mu.Unlock()
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/shares/s1/resize", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /api/shares/s1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"s1","audience":0,"elapsed_ms":1000,"ended":false,"reason":""}`)
	})
	mux.HandleFunc("POST /api/shares/s1/stop", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.stops++
		g.mu.Unlock()
		_, _ = io.WriteString(w, `{"id":"s1","ended":true,"reason":"The owner stopped sharing."}`)
	})
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Server.Close)
	return g
}

func (g *winGateway) sent() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.out.String()
}

func (g *winGateway) stopCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stops
}

func TestShareOnWindowsSendsTheCommandsOutputAndStopsTheShare(t *testing.T) {
	g := newWinGateway(t)
	e := newWinEnv(t, strings.NewReader(""))
	done := make(chan error, 1)
	go func() {
		done <- runShare(e.stdio, []string{"--url", g.URL, "--", "cmd.exe", "/c", "echo spindle-share-win"})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%v\n%s", err, e.stderr.String())
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("share did not finish\n%s", e.stderr.String())
	}
	if !strings.Contains(g.sent(), "spindle-share-win") {
		t.Fatalf("the output never reached the gateway: %q", g.sent())
	}
	if g.stopCount() != 1 {
		t.Fatalf("stop called %d times", g.stopCount())
	}
	if !strings.Contains(e.stdout.String(), "spindle-share-win") {
		t.Fatalf("the local display lacks the output: %q", e.stdout.String())
	}
}

func TestCtrlBracketStopsTheShareOnWindowsAndIsNeverSent(t *testing.T) {
	g := newWinGateway(t)
	pr, pw := io.Pipe()
	e := newWinEnv(t, pr)
	done := make(chan error, 1)
	go func() { done <- runShare(e.stdio, []string{"--url", g.URL, "--", "cmd.exe"}) }()
	go func() {
		// Wait for the shell's prompt (it ends in ">") before typing.
		winWaitFor(func() bool { return strings.Contains(g.sent(), ">") })
		mark := len(g.sent())
		_, _ = pw.Write([]byte("hi"))
		winWaitFor(func() bool { return strings.Contains(g.sent()[min(mark, len(g.sent())):], "hi") })
		_, _ = pw.Write([]byte("\x1d"))
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%v\n%s", err, e.stderr.String())
		}
	case <-time.After(60 * time.Second):
		t.Fatal("Ctrl+] did not stop the share")
	}
	sent := g.sent()
	if !strings.Contains(sent, "hi") {
		t.Fatalf("the echoed text never reached the gateway: %q", sent)
	}
	if strings.IndexByte(sent, 0x1d) >= 0 || strings.Contains(sent, "^]") {
		t.Fatalf("the stop key reached /output: %q", sent)
	}
	if g.stopCount() != 1 {
		t.Fatalf("stop called %d times", g.stopCount())
	}
	if !strings.Contains(e.stderr.String(), "Sharing stopped: you stopped it.") {
		t.Fatalf("no final reason:\n%s", e.stderr.String())
	}
	if e.term.isRaw() {
		t.Fatal("terminal left raw")
	}
}
