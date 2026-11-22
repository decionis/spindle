package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/termshare/hub"
	"spindle.local/spindle/internal/termshare/screen"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/workspace"
)

// ---- test environment -------------------------------------------------------

type shareClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *shareClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *shareClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// recScreen wraps a real screen and counts what was written to it. gate, when
// set, makes Write block until it is closed (a stuck emulator call).
type recScreen struct {
	screen.Screen
	gate    chan struct{}
	started chan struct{}
	once    sync.Once
	mu      sync.Mutex
	bytes   int
	closed  bool
}

func (s *recScreen) Write(p []byte) {
	s.once.Do(func() {
		if s.started != nil {
			close(s.started)
		}
	})
	if s.gate != nil {
		<-s.gate
	}
	s.mu.Lock()
	s.bytes += len(p)
	s.mu.Unlock()
	s.Screen.Write(p)
}
func (s *recScreen) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return s.Screen.Close()
}
func (s *recScreen) written() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bytes
}

type actor struct {
	cookies []*http.Cookie
	headers map[string]string
}

type shareOpts struct {
	hosted    bool
	screen    func(cols, rows int) screen.Screen
	heartbeat time.Duration
	clock     hub.Clock // the hub's clock; nil means the real one
	// sharesPath keeps the viewer record across restarts (N2). It is a file
	// in the test's own directory.
	sharesPath string
	linkTTL    time.Duration // test-only link lifetime (N8); zero means 30 minutes
}

type shareEnv struct {
	t       *testing.T
	srv     *httptest.Server
	handler http.Handler
	w       *workspace.Workspace
	dir     string
	now     *shareClock
	client  *http.Client
	hosted  bool
	owner   actor
	token   string
	cfg     web.Config
}

const ownerTokenForShares = "owner-access-token-owner-access-token-owner-access-token-"

func newShareEnv(t *testing.T, o shareOpts) *shareEnv {
	t.Helper()
	w, dir := openRecWorkspace(t)
	e := &shareEnv{t: t, w: w, dir: dir, hosted: o.hosted, now: &shareClock{t: time.Unix(1_800_000_000, 0)}, token: ownerTokenForShares}
	cfg := web.Config{Now: e.now.Now, ShareClock: o.clock, ShareScreen: o.screen, ShareHeartbeat: o.heartbeat, SharesPath: o.sharesPath, ShareLinkTTL: o.linkTTL}
	srv := httptest.NewUnstartedServer(nil)
	if o.hosted {
		cfg.PublicURL = "https://" + srv.Listener.Addr().String()
		cfg.OwnerToken = e.token
		cfg.SessionsPath = filepath.Join(t.TempDir(), "sessions.json")
	}
	e.cfg = cfg
	h, err := web.NewHandler(w, cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.handler = h
	srv.Config.Handler = h
	if o.hosted {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(func() { e.srv.Close() }) // the current server, which restart may have replaced
	e.srv = srv
	e.client = srv.Client()
	e.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	e.owner = actor{headers: map[string]string{}}
	if o.hosted {
		resp, data := e.do(actor{}, "POST", "/api/login", mustJSON(map[string]string{"token": e.token}), "application/json")
		if resp.StatusCode != 200 {
			t.Fatalf("login: %d %s", resp.StatusCode, data)
		}
		var login map[string]string
		_ = json.Unmarshal(data, &login)
		e.owner = actor{cookies: resp.Cookies(), headers: map[string]string{"X-Spindle-CSRF": login["csrf"]}}
	}
	return e
}

// restart stands in for a gateway restart on loopback: open connections are
// cut, the handler and every in-memory share are dropped, and a new handler
// starts on the same workspace and the same SharesPath.
func (e *shareEnv) restart() {
	e.t.Helper()
	e.srv.CloseClientConnections()
	e.srv.Close()
	srv := httptest.NewUnstartedServer(nil)
	h, err := web.NewHandler(e.w, e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	e.handler = h
	srv.Config.Handler = h
	srv.Start()
	e.srv = srv
	e.client = srv.Client()
	e.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
}

func (e *shareEnv) request(a actor, method, path string, body []byte, ctype string) *http.Request {
	r, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(body))
	r.Header.Set("X-Spindle-Client", "1")
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	for _, c := range a.cookies {
		r.AddCookie(c)
	}
	for k, v := range a.headers {
		r.Header.Set(k, v)
	}
	return r
}

func (e *shareEnv) do(a actor, method, path string, body []byte, ctype string) (*http.Response, []byte) {
	e.t.Helper()
	resp, err := e.client.Do(e.request(a, method, path, body, ctype))
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func (e *shareEnv) json(a actor, method, path string, body any) (*http.Response, map[string]any) {
	e.t.Helper()
	var raw []byte
	if body != nil {
		raw = mustJSON(body)
	}
	resp, data := e.do(a, method, path, raw, "application/json")
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return resp, out
}

// create starts a share as the owner and stops it when the test ends.
func (e *shareEnv) create() string {
	e.t.Helper()
	resp, out := e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
	if resp.StatusCode != 201 {
		e.t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	id, _ := out["id"].(string)
	e.t.Cleanup(func() { e.json(e.owner, "POST", "/api/shares/"+id+"/stop", nil) })
	return id
}

// link creates a viewer link and returns the code from its fragment.
func (e *shareEnv) link(id string) string {
	e.t.Helper()
	resp, out := e.json(e.owner, "POST", "/api/shares/"+id+"/links", nil)
	if resp.StatusCode != 200 {
		e.t.Fatalf("link: %d %v", resp.StatusCode, out)
	}
	u, err := url.Parse(out["url"].(string))
	if err != nil {
		e.t.Fatal(err)
	}
	code := strings.TrimPrefix(u.Fragment, "code=")
	if code == "" || code == u.Fragment {
		e.t.Fatalf("no code in fragment of %q", out["url"])
	}
	return code
}

func (e *shareEnv) redeem(code string) (*http.Response, map[string]any) {
	e.t.Helper()
	return e.json(actor{}, "POST", "/api/share-session", map[string]string{"code": code})
}

// viewer makes a link, redeems it and returns the viewer's credentials.
func (e *shareEnv) viewer(id string) actor {
	e.t.Helper()
	resp, out := e.redeem(e.link(id))
	if resp.StatusCode != 200 {
		e.t.Fatalf("redeem: %d %v", resp.StatusCode, out)
	}
	var cookies []*http.Cookie
	for _, c := range resp.Cookies() {
		if strings.Contains(c.Name, "viewer") {
			cookies = append(cookies, c)
		}
	}
	if len(cookies) != 1 {
		e.t.Fatalf("viewer cookie missing: %v", resp.Cookies())
	}
	return actor{cookies: cookies, headers: map[string]string{}}
}

func (e *shareEnv) post(id, what string, body any) (*http.Response, map[string]any) {
	e.t.Helper()
	return e.json(e.owner, "POST", "/api/shares/"+id+"/"+what, body)
}

func (e *shareEnv) output(id string, p []byte) (*http.Response, map[string]any) {
	e.t.Helper()
	resp, data := e.do(e.owner, "POST", "/api/shares/"+id+"/output", p, "application/octet-stream")
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return resp, out
}

func (e *shareEnv) status(id string) map[string]any {
	e.t.Helper()
	resp, out := e.json(e.owner, "GET", "/api/shares/"+id, nil)
	if resp.StatusCode != 200 {
		e.t.Fatalf("status: %d %v", resp.StatusCode, out)
	}
	return out
}

func (e *shareEnv) waitAudience(id string, n int) {
	e.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if int(e.status(id)["audience"].(float64)) == n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("audience never reached %d: %v", n, e.status(id))
}

// ---- SSE reader -------------------------------------------------------------

type watchEvent struct {
	Raw       map[string]json.RawMessage
	ElapsedMS int64
	Kind      string // frame, skipped or ended
	Reason    string
	Text      string // frame text
}

type stream struct {
	resp   *http.Response
	cancel context.CancelFunc
	lines  chan string
}

func (e *shareEnv) watch(a actor, id string) *stream {
	e.t.Helper()
	s, err := e.watchErr(a, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *shareEnv) watchErr(a actor, id string) (*stream, error) {
	ctx, cancel := context.WithCancel(context.Background())
	r := e.request(a, "GET", "/api/shares/"+id+"/watch", nil, "").WithContext(ctx)
	resp, err := e.client.Do(r)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != 200 {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("watch: %d %s", resp.StatusCode, data)
	}
	s := &stream{resp: resp, cancel: cancel, lines: make(chan string, 1024)}
	go func() {
		defer close(s.lines)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
	}()
	e.t.Cleanup(func() { cancel(); resp.Body.Close() })
	return s, nil
}

// line returns the next raw line, or false on timeout or end of stream.
func (s *stream) line(d time.Duration) (string, bool) {
	select {
	case l, ok := <-s.lines:
		return l, ok
	case <-time.After(d):
		return "", false
	}
}

// next returns the next data event, skipping comment lines. ok is false on
// timeout or when the stream ended.
func (s *stream) next(t *testing.T, d time.Duration) (watchEvent, bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		l, ok := s.line(time.Until(deadline))
		if !ok {
			return watchEvent{}, false
		}
		data, found := strings.CutPrefix(l, "data: ")
		if !found {
			continue
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(data), &raw); err != nil {
			t.Fatalf("event is not JSON: %q", data)
		}
		ev := watchEvent{Raw: raw}
		kinds := 0
		for k, v := range raw {
			switch k {
			case "elapsed_ms":
				_ = json.Unmarshal(v, &ev.ElapsedMS)
			case "frame", "skipped", "ended":
				kinds++
				ev.Kind = k
			default:
				t.Fatalf("unexpected key %q in %s", k, data)
			}
		}
		if _, has := raw["elapsed_ms"]; !has || kinds != 1 {
			t.Fatalf("an event needs elapsed_ms and exactly one of frame, skipped, ended: %s", data)
		}
		switch ev.Kind {
		case "ended":
			var e struct{ Reason string }
			_ = json.Unmarshal(raw["ended"], &e)
			ev.Reason = e.Reason
		case "frame":
			var f struct {
				Lines [][]struct{ Text string } `json:"lines"`
			}
			if err := json.Unmarshal(raw["frame"], &f); err != nil {
				t.Fatal(err)
			}
			var rows []string
			for _, l := range f.Lines {
				var b strings.Builder
				for _, sp := range l {
					b.WriteString(sp.Text)
				}
				rows = append(rows, strings.TrimRight(b.String(), " "))
			}
			ev.Text = strings.Join(rows, "\n")
		}
		return ev, true
	}
}

// drain reads to the end of the stream, which must close promptly.
func (s *stream) drain(t *testing.T) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-s.lines:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("stream still open")
		}
	}
}

// until reads events until one satisfies ok.
func (s *stream) until(t *testing.T, d time.Duration, ok func(watchEvent) bool) watchEvent {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		ev, got := s.next(t, time.Until(deadline))
		if !got {
			t.Fatal("stream ended or timed out before the expected event")
		}
		if ok(ev) {
			return ev
		}
	}
}

// ---- owner routes -----------------------------------------------------------

func TestShareOwnerLifecycleOnLoopbackDemo(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	resp, out := e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	id, _ := out["id"].(string)
	started, _ := out["started"].(string)
	if len(id) < 16 || started == "" {
		t.Fatalf("create reply: %v", out)
	}
	if _, err := time.Parse(time.RFC3339Nano, started); err != nil {
		t.Fatalf("started %q: %v", started, err)
	}

	if resp, _ := e.output(id, []byte("hello\r\n")); resp.StatusCode != 204 {
		t.Fatalf("output: %d", resp.StatusCode)
	}
	if resp, out := e.post(id, "resize", map[string]int{"cols": 100, "rows": 30}); resp.StatusCode != 204 && resp.StatusCode != 200 {
		t.Fatalf("resize: %d %v", resp.StatusCode, out)
	}
	st := e.status(id)
	if st["id"] != id || st["ended"] != false || st["audience"].(float64) != 0 || st["reason"] != "" {
		t.Fatalf("status: %v", st)
	}
	if _, ok := st["elapsed_ms"].(float64); !ok {
		t.Fatalf("status has no elapsed_ms: %v", st)
	}

	code := e.link(id)
	if len(code) < 32 {
		t.Fatalf("code too short: %q", code)
	}
	linkResp, linkOut := e.post(id, "links", nil)
	raw, _ := linkOut["url"].(string)
	if linkResp.StatusCode != 200 || strings.Contains(raw, "?") || !strings.Contains(raw, "#") {
		t.Fatalf("link must carry the code in the fragment only: %d %q", linkResp.StatusCode, raw)
	}
	expires, err := time.Parse(time.RFC3339Nano, linkOut["expires"].(string))
	if err != nil || expires.Sub(e.now.Now()) != 30*time.Minute {
		t.Fatalf("expires %v (%v), want 30 minutes after %v", linkOut["expires"], err, e.now.Now())
	}

	resp, out = e.post(id, "stop", nil)
	if resp.StatusCode != 200 || out["ended"] != true || out["reason"] == "" {
		t.Fatalf("stop: %d %v", resp.StatusCode, out)
	}
	st = e.status(id)
	if st["ended"] != true || st["reason"] != out["reason"] {
		t.Fatalf("status after stop: %v", st)
	}
	// Stopping twice is harmless. Output after the end says why with 410.
	if resp, _ := e.post(id, "stop", nil); resp.StatusCode != 200 {
		t.Fatalf("second stop: %d", resp.StatusCode)
	}
	resp, out = e.output(id, []byte("late"))
	if resp.StatusCode != 410 || out["reason"] != st["reason"] {
		t.Fatalf("output after stop: %d %v", resp.StatusCode, out)
	}
	if resp, _ := e.post(id, "links", nil); resp.StatusCode != 410 {
		t.Fatalf("link after stop: %d", resp.StatusCode)
	}
	if resp, _ := e.json(e.owner, "GET", "/api/shares/nosuchshare", nil); resp.StatusCode != 404 {
		t.Fatalf("unknown share: %d", resp.StatusCode)
	}
}

func TestShareRoutesRefuseBadInput(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	for _, size := range []map[string]int{{"cols": 0, "rows": 24}, {"cols": 80, "rows": 0}, {"cols": 301, "rows": 24}, {"cols": 80, "rows": 101}, {"cols": -1, "rows": 5}} {
		if resp, _ := e.json(e.owner, "POST", "/api/shares", size); resp.StatusCode != 400 {
			t.Fatalf("create %v: %d", size, resp.StatusCode)
		}
	}
	if resp, _ := e.json(e.owner, "POST", "/api/shares", nil); resp.StatusCode != 400 {
		t.Fatalf("create without size: %d", resp.StatusCode)
	}
	id := e.create()
	if resp, _ := e.post(id, "resize", map[string]int{"cols": 0, "rows": 5}); resp.StatusCode != 400 {
		t.Fatalf("bad resize: %d", resp.StatusCode)
	}
	if resp, _ := e.output(id, bytes.Repeat([]byte("a"), 64<<10)); resp.StatusCode != 204 {
		t.Fatalf("64 KiB output: %d", resp.StatusCode)
	}
	if resp, _ := e.output(id, bytes.Repeat([]byte("a"), 64<<10+1)); resp.StatusCode != 413 {
		t.Fatalf("64 KiB + 1 output: %d", resp.StatusCode)
	}
	if resp, _ := e.output("nosuchshare", []byte("x")); resp.StatusCode != 404 {
		t.Fatalf("output to unknown share: %d", resp.StatusCode)
	}
	if resp, _ := e.post("nosuchshare", "resize", map[string]int{"cols": 80, "rows": 24}); resp.StatusCode != 404 {
		t.Fatalf("resize unknown share: %d", resp.StatusCode)
	}
	if resp, _ := e.post("nosuchshare", "links", nil); resp.StatusCode != 404 {
		t.Fatalf("link unknown share: %d", resp.StatusCode)
	}
	if resp, _ := e.post("nosuchshare", "stop", nil); resp.StatusCode != 404 {
		t.Fatalf("stop unknown share: %d", resp.StatusCode)
	}
	// The share survives all of the above.
	if st := e.status(id); st["ended"] != false {
		t.Fatalf("share ended: %v", st)
	}
}

func TestOnlyOneShareAtATime(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	resp, out := e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
	if resp.StatusCode != 409 || out["error"] == "" || out["reason"] != "running" {
		t.Fatalf("second create: %d %v", resp.StatusCode, out)
	}
	e.post(id, "stop", nil)
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, out = e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
		if resp.StatusCode == 201 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a new share never started after stop: %d %v", resp.StatusCode, out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	second := out["id"].(string)
	t.Cleanup(func() { e.post(second, "stop", nil) })
	if second == id {
		t.Fatal("new share reuses the old id")
	}
	// The old share is still readable as ended, until it is replaced.
	if st := e.status(id); st["ended"] != true {
		t.Fatalf("old share: %v", st)
	}
}

// A share that was stopped still has a render goroutine inside a stuck
// emulator call. It must keep counting as the active share (T12 carry-over).
func TestStoppedShareStillRenderingBlocksANewShare(t *testing.T) {
	stuck := &recScreen{Screen: screen.New(80, 24), gate: make(chan struct{}), started: make(chan struct{})}
	var calls int
	var mu sync.Mutex
	e := newShareEnv(t, shareOpts{screen: func(c, r int) screen.Screen {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return stuck
		}
		return screen.New(c, r)
	}})
	released := false
	release := func() {
		if !released {
			released = true
			close(stuck.gate)
		}
	}
	t.Cleanup(release)
	id := e.create()
	if resp, _ := e.output(id, []byte("this write never returns")); resp.StatusCode != 204 {
		t.Fatalf("output: %d", resp.StatusCode)
	}
	select {
	case <-stuck.started:
	case <-time.After(3 * time.Second):
		t.Fatal("the screen never saw the write")
	}
	if resp, _ := e.post(id, "stop", nil); resp.StatusCode != 200 {
		t.Fatalf("stop: %d", resp.StatusCode)
	}
	if st := e.status(id); st["ended"] != true {
		t.Fatalf("status: %v", st)
	}
	// Stopped, viewers told, but the render goroutine is still inside Write.
	for range 3 {
		resp, out := e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
		if resp.StatusCode != 409 || out["reason"] != "stopping" {
			t.Fatalf("create while the old render runs: %d %v", resp.StatusCode, out)
		}
		time.Sleep(30 * time.Millisecond)
	}
	mu.Lock()
	n := calls
	mu.Unlock()
	if n != 1 {
		t.Fatalf("a second screen was created while the first was stuck: %d", n)
	}
	release()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, out := e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
		if resp.StatusCode == 201 {
			second := out["id"].(string)
			t.Cleanup(func() { e.post(second, "stop", nil) })
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no new share after the render goroutine exited: %d %v", resp.StatusCode, out)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ---- viewer links -----------------------------------------------------------

func TestViewerLinkRefusalsHaveTheirOwnReasons(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	reasons := map[string]string{}
	check := func(name string, resp *http.Response, out map[string]any, status int, reason string) {
		t.Helper()
		if resp.StatusCode != status || out["reason"] != reason {
			t.Fatalf("%s: %d %v, want %d %q", name, resp.StatusCode, out, status, reason)
		}
		text, _ := out["error"].(string)
		if text == "" || strings.Contains(text, "invalid") && reason == "full" {
			t.Fatalf("%s: unhelpful text %q", name, text)
		}
		for other, seen := range reasons {
			if seen == text {
				t.Fatalf("%s and %s share the text %q", name, other, text)
			}
		}
		reasons[name] = text
	}

	// Redeem once, then again.
	code := e.link(id)
	resp, out := e.redeem(code)
	if resp.StatusCode != 200 || out["share_id"] != id {
		t.Fatalf("redeem: %d %v", resp.StatusCode, out)
	}
	if _, ok := out["elapsed_ms"].(float64); !ok {
		t.Fatalf("redeem has no elapsed_ms: %v", out)
	}
	resp, out = e.redeem(code)
	check("used", resp, out, 410, "used")

	resp, out = e.redeem("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	check("unknown", resp, out, 404, "unknown")

	// Expiry, with an injected clock: exactly 30 minutes after creation.
	old := e.link(id)
	e.now.Add(30*time.Minute - time.Second)
	if resp, _ := e.redeem(old); resp.StatusCode != 200 {
		t.Fatalf("a link one second before expiry: %d", resp.StatusCode)
	}
	stale := e.link(id)
	e.now.Add(30 * time.Minute)
	resp, out = e.redeem(stale)
	check("expired", resp, out, 410, "expired")

	// A share that ended refuses new viewers.
	pending := e.link(id)
	e.post(id, "stop", nil)
	resp, out = e.redeem(pending)
	check("ended", resp, out, 410, "ended")
	if len(reasons) != 4 {
		t.Fatalf("reasons: %v", reasons)
	}
}

func TestSixthViewerIsRefusedAndItsLinkSurvives(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	var streams []*stream
	for range 5 {
		streams = append(streams, e.watch(e.viewer(id), id))
	}
	for _, s := range streams {
		if ev, ok := s.next(t, 2*time.Second); !ok || ev.Kind != "frame" {
			t.Fatalf("first event: %+v %v", ev, ok)
		}
	}
	e.waitAudience(id, 5)
	sixth := e.link(id)
	resp, out := e.redeem(sixth)
	if resp.StatusCode != 409 || out["reason"] != "full" || !strings.Contains(out["error"].(string), "5") {
		t.Fatalf("sixth viewer: %d %v", resp.StatusCode, out)
	}
	// The refused link was not used up: a seat that opens lets it in.
	streams[0].cancel()
	e.waitAudience(id, 4)
	if resp, out := e.redeem(sixth); resp.StatusCode != 200 {
		t.Fatalf("link after a seat opened: %d %v", resp.StatusCode, out)
	}
}

func TestRedeemedSessionsThatHaveNotConnectedYetHoldSeats(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	for range 5 {
		e.viewer(id)
	}
	resp, out := e.redeem(e.link(id))
	if resp.StatusCode != 409 || out["reason"] != "full" {
		t.Fatalf("sixth: %d %v", resp.StatusCode, out)
	}
}

// ---- watch stream -----------------------------------------------------------

func TestWatchSendsFirstFrameThenLiveFramesThenEnded(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	e.output(id, []byte("before\r\n"))
	time.Sleep(150 * time.Millisecond) // let the frame be published
	s := e.watch(e.viewer(id), id)
	first, ok := s.next(t, 2*time.Second)
	if !ok || first.Kind != "frame" {
		t.Fatalf("first event: %+v %v", first, ok)
	}
	var f struct {
		Cols, Rows int
		Lines      [][]map[string]any
	}
	_ = json.Unmarshal(first.Raw["frame"], &f)
	if f.Cols != 80 || f.Rows != 24 {
		t.Fatalf("frame size %dx%d", f.Cols, f.Rows)
	}
	if !strings.Contains(first.Text, "before") {
		t.Fatalf("the first event is not the current screen: %q", first.Text)
	}
	if first.ElapsedMS < 100 {
		t.Fatalf("elapsed_ms %d", first.ElapsedMS)
	}
	e.output(id, []byte("\x1b[1mlive\x1b[0m\r\n"))
	live := s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "frame" && strings.Contains(ev.Text, "live") })
	if live.ElapsedMS < first.ElapsedMS {
		t.Fatalf("elapsed went backwards: %d then %d", first.ElapsedMS, live.ElapsedMS)
	}
	if strings.Contains(string(live.Raw["frame"]), "\x1b") || strings.Contains(string(live.Raw["frame"]), `\u001b`) {
		t.Fatal("raw escape bytes reached the viewer")
	}

	began := time.Now()
	e.post(id, "stop", nil)
	end := s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
	if took := time.Since(began); took > time.Second {
		t.Fatalf("ended arrived after %v", took)
	}
	if end.Reason != "The owner stopped sharing." {
		t.Fatalf("reason %q", end.Reason)
	}
	if _, ok := s.next(t, 2*time.Second); ok {
		t.Fatal("events after ended")
	}
	s.drain(t)
}

func TestStopEndsFiveViewersWithinOneSecond(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	var streams []*stream
	for range 5 {
		s := e.watch(e.viewer(id), id)
		if _, ok := s.next(t, 2*time.Second); !ok {
			t.Fatal("no first frame")
		}
		streams = append(streams, s)
	}
	began := time.Now()
	e.post(id, "stop", nil)
	var wg sync.WaitGroup
	for i, s := range streams {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ev := s.until(t, time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
			if ev.Reason == "" {
				t.Errorf("viewer %d: no reason", i)
			}
		}()
	}
	wg.Wait()
	if took := time.Since(began); took > time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestWatchHeartbeatEveryInterval(t *testing.T) {
	e := newShareEnv(t, shareOpts{heartbeat: 40 * time.Millisecond})
	id := e.create()
	s := e.watch(e.viewer(id), id)
	beats := 0
	deadline := time.Now().Add(2 * time.Second)
	for beats < 3 && time.Now().Before(deadline) {
		l, ok := s.line(time.Until(deadline))
		if !ok {
			break
		}
		if strings.HasPrefix(l, ":") {
			beats++
		}
	}
	if beats < 3 {
		t.Fatalf("saw %d heartbeats", beats)
	}
}

func TestDefaultHeartbeatIsFifteenSeconds(t *testing.T) {
	if web.DefaultShareHeartbeat != 15*time.Second {
		t.Fatalf("%v", web.DefaultShareHeartbeat)
	}
}

func TestWatchRevalidatesTheViewerSession(t *testing.T) {
	e := newShareEnv(t, shareOpts{heartbeat: 40 * time.Millisecond})
	id := e.create()
	s := e.watch(e.viewer(id), id)
	if _, ok := s.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}
	// The session lasts 10 minutes (longer than a share can run). Moving the
	// clock past that must end the stream at the next heartbeat.
	e.now.Add(11 * time.Minute)
	ev := s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
	if !strings.Contains(ev.Reason, "session") {
		t.Fatalf("reason %q", ev.Reason)
	}
	s.drain(t)
	// The share itself keeps running and the seat is free again.
	if st := e.status(id); st["ended"] != false {
		t.Fatalf("share: %v", st)
	}
	e.waitAudience(id, 0)
	// The old cookie no longer opens a stream.
	if _, err := e.watchErr(actor{cookies: s.resp.Request.Cookies()}, id); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expired session watch: %v", err)
	}
}

func TestReconnectResumesFromTheCurrentScreen(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	v := e.viewer(id)
	first := e.watch(v, id)
	a, ok := first.next(t, 2*time.Second)
	if !ok {
		t.Fatal("no first frame")
	}
	time.Sleep(120 * time.Millisecond)
	e.output(id, []byte("while you were away\r\n"))
	time.Sleep(150 * time.Millisecond)
	// Reconnect with the same session while the old stream is still open.
	second := e.watch(v, id)
	b, ok := second.next(t, 2*time.Second)
	if !ok || b.Kind != "frame" || !strings.Contains(b.Text, "while you were away") {
		t.Fatalf("reconnect: %+v %v", b, ok)
	}
	if b.ElapsedMS <= a.ElapsedMS {
		t.Fatalf("joined at %d ms, earlier than %d ms", b.ElapsedMS, a.ElapsedMS)
	}
	// The old stream was replaced, and only one seat is in use.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := <-first.lines; !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("old stream still open")
		}
	}
	e.waitAudience(id, 1)
}

// A viewer that does not read must never slow the publisher, and must be told
// it skipped (S16). The handler is driven directly with a writer that blocks.
type blockingWriter struct {
	mu      sync.Mutex
	header  http.Header
	buf     bytes.Buffer
	gate    chan struct{}
	allowed int // writes before blocking
	writes  int
}

func (b *blockingWriter) Header() http.Header { return b.header }
func (b *blockingWriter) WriteHeader(int)     {}
func (b *blockingWriter) Flush()              {}
func (b *blockingWriter) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.writes++
	block := b.writes > b.allowed
	b.mu.Unlock()
	if block {
		<-b.gate
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}
func (b *blockingWriter) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestSlowViewerSkipsAndNeverSlowsThePublisher(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	v := e.viewer(id)
	r := e.request(v, "GET", "/api/shares/"+id+"/watch", nil, "")
	r.Host = strings.TrimPrefix(e.srv.URL, "http://")
	ctx, cancel := context.WithCancel(context.Background())
	r = r.WithContext(ctx)
	bw := &blockingWriter{header: http.Header{}, gate: make(chan struct{}), allowed: 2}
	done := make(chan struct{})
	go func() { e.handler.ServeHTTP(bw, r); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-bw.gate:
		default:
			close(bw.gate)
		}
		<-done
	})
	e.waitAudience(id, 1)

	var worst time.Duration
	for i := range 60 {
		began := time.Now()
		if resp, _ := e.output(id, []byte(fmt.Sprintf("line %d\r\n", i))); resp.StatusCode != 204 {
			t.Fatalf("output %d: %d", i, resp.StatusCode)
		}
		worst = max(worst, time.Since(began))
		time.Sleep(60 * time.Millisecond) // one frame per write
	}
	if worst > 500*time.Millisecond {
		t.Fatalf("a stalled viewer slowed the publisher: slowest write %v", worst)
	}
	close(bw.gate)
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(bw.text(), `"skipped"`) {
		if time.Now().After(deadline) {
			t.Fatalf("viewer was never told it skipped:\n%s", bw.text())
		}
		time.Sleep(10 * time.Millisecond)
	}
	// After the skipped notice comes the newest frame.
	deadline = time.Now().Add(3 * time.Second)
	for {
		text := bw.text()
		i := strings.Index(text, `"skipped"`)
		if strings.Contains(text[i:], "line 59") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no current frame after skipped:\n%s", text[i:])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---- no path from a viewer to the publisher ----------------------------------

// registeredRoutes reads the route patterns out of the package source, so a
// new route cannot be added without being walked by the viewer test.
func registeredRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
				return true
			}
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				p, _ := strconv.Unquote(lit.Value)
				found[p] = true
			} else if name != "server.go" {
				t.Errorf("%s registers a route with a non-literal pattern; the walk cannot see it", name)
			}
			return true
		})
	}
	// server.go registers its pages from a map: "GET "+route.
	for _, p := range []string{"/", "/app", "/phone", "/watch", "/login"} {
		found["GET "+p] = true
	}
	var out []string
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// publicToViewers are the paths an anonymous visitor can use in hosted mode
// (static pages, health, login attempt). A viewer gets the same and no more.
func publicToViewers(method, path string) bool {
	switch {
	case path == "/" || path == "/login" || path == "/phone" || path == "/watch" || path == "/api/health":
		return true
	case strings.HasPrefix(path, "/static/"):
		return true
	case path == "/api/login" || path == "/api/device-session" && method == "POST":
		return true
	}
	return false
}

func TestViewerSessionReachesOnlyItsWatchAndShareSession(t *testing.T) {
	routes := registeredRoutes(t)
	for _, want := range []string{"POST /api/shares", "POST /api/shares/{id}/output", "POST /api/shares/{id}/resize", "GET /api/shares/{id}", "POST /api/shares/{id}/links", "POST /api/shares/{id}/stop", "POST /api/share-session", "GET /api/shares/{id}/watch", "GET /api/state", "POST /api/recordings", "GET /api/recordings/frames", "GET /api/events"} {
		if i := sort.SearchStrings(routes, want); i == len(routes) || routes[i] != want {
			t.Fatalf("route walk does not know %q; routes: %v", want, routes)
		}
	}
	for _, hosted := range []bool{true, false} {
		t.Run(fmt.Sprintf("hosted=%v", hosted), func(t *testing.T) {
			sink := &recScreen{Screen: screen.New(80, 24)}
			e := newShareEnv(t, shareOpts{hosted: hosted, screen: func(int, int) screen.Screen { return sink }})
			id := e.create()
			other := "someothershare"
			v := e.viewer(id)
			allowed := 0
			for _, pattern := range routes {
				method, path, _ := strings.Cut(pattern, " ")
				path = strings.NewReplacer("{id}", id, "{action}", "connect").Replace(path)
				if strings.HasSuffix(path, "/") && path != "/" {
					path += "x"
				}
				var body []byte
				ctype := "application/json"
				switch pattern {
				case "POST /api/share-session":
					body = mustJSON(map[string]string{"code": e.link(id)})
				case "POST /api/shares/{id}/output":
					body, ctype = []byte("keystrokes?"), "application/octet-stream"
				default:
					if method == "POST" {
						body = []byte(`{}`)
					}
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				req := e.request(v, method, path, body, ctype).WithContext(ctx)
				resp, err := e.client.Do(req)
				if err != nil {
					cancel()
					t.Fatalf("%s: %v", pattern, err)
				}
				status := resp.StatusCode
				resp.Body.Close()
				cancel()
				switch {
				case pattern == "POST /api/share-session" || pattern == "GET /api/shares/{id}/watch":
					allowed++
					if status != 200 {
						t.Errorf("%s: viewer got %d, want 200", pattern, status)
					}
				case publicToViewers(method, path):
					if status == 403 {
						t.Errorf("%s: public path refused with 403", pattern)
					}
				default:
					if status != 403 {
						t.Errorf("%s: viewer got %d, want 403", pattern, status)
					}
				}
			}
			if allowed != 2 {
				t.Fatalf("walked %d allowed routes", allowed)
			}
			for _, c := range []struct{ method, path string }{
				{"GET", "/api/shares/" + other + "/watch"},
				{"HEAD", "/api/shares/" + id + "/watch"},
				{"DELETE", "/api/shares/" + id},
				{"PUT", "/api/shares/" + id + "/output"},
				{"POST", "/api/shares/" + id + "/watch"},
				{"GET", "/api/shares/" + id + "/watch/../stop"},
				{"GET", "/api/shares/" + id + "/output"},
			} {
				resp, _ := e.do(v, c.method, c.path, nil, "")
				if resp.StatusCode != 403 {
					t.Errorf("%s %s: %d, want 403", c.method, c.path, resp.StatusCode)
				}
			}
			// The share was not touched: nothing reached the screen, it still runs.
			if sink.written() != 0 {
				t.Fatalf("%d bytes reached the screen from a viewer", sink.written())
			}
			if st := e.status(id); st["ended"] != false {
				t.Fatalf("a viewer ended the share: %v", st)
			}
		})
	}
}

func TestViewerSessionIsScopedToItsShare(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	first := e.create()
	v := e.viewer(first)
	e.post(first, "stop", nil)
	var second string
	deadline := time.Now().Add(3 * time.Second)
	for second == "" {
		resp, out := e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
		if resp.StatusCode == 201 {
			second = out["id"].(string)
		} else if time.Now().After(deadline) {
			t.Fatalf("second share: %d %v", resp.StatusCode, out)
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	t.Cleanup(func() { e.post(second, "stop", nil) })
	if resp, _ := e.do(v, "GET", "/api/shares/"+second+"/watch", nil, ""); resp.StatusCode != 403 {
		t.Fatalf("other share: %d", resp.StatusCode)
	}
	// Its own, ended share still answers, with the ended event.
	s := e.watch(v, first)
	ev, ok := s.next(t, 2*time.Second)
	if !ok || ev.Kind != "ended" || ev.Reason == "" {
		t.Fatalf("ended share: %+v %v", ev, ok)
	}
}

// ---- hosted mode and demo mode ----------------------------------------------

func TestShareRoutesInHostedMode(t *testing.T) {
	e := newShareEnv(t, shareOpts{hosted: true})
	anon := actor{headers: map[string]string{}}

	// Anonymous callers are asked to sign in on every owner route.
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/shares"}, {"POST", "/api/shares/x/output"}, {"POST", "/api/shares/x/resize"},
		{"GET", "/api/shares/x"}, {"POST", "/api/shares/x/links"}, {"POST", "/api/shares/x/stop"},
		{"GET", "/api/shares/x/watch"},
	} {
		if resp, _ := e.json(anon, c.method, c.path, map[string]int{"cols": 80, "rows": 24}); resp.StatusCode != 401 {
			t.Errorf("anonymous %s %s: %d", c.method, c.path, resp.StatusCode)
		}
	}
	// The owner needs the CSRF header on unsafe methods.
	noCSRF := actor{cookies: e.owner.cookies, headers: map[string]string{}}
	if resp, _ := e.json(noCSRF, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24}); resp.StatusCode != 403 {
		t.Fatalf("owner without CSRF: %d", resp.StatusCode)
	}
	// A bearer token works like the owner for the CLI and needs no CSRF.
	bearer := actor{headers: map[string]string{"Authorization": "Bearer " + e.token}}
	resp, out := e.json(bearer, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
	if resp.StatusCode != 201 {
		t.Fatalf("bearer create: %d %v", resp.StatusCode, out)
	}
	id := out["id"].(string)
	t.Cleanup(func() { e.post(id, "stop", nil) })
	if resp, _ := e.json(bearer, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24}); resp.StatusCode != 409 {
		t.Fatalf("second share: %d", resp.StatusCode)
	}
	if resp, _ := e.output(id, []byte("hosted\r\n")); resp.StatusCode != 204 {
		t.Fatalf("owner output: %d", resp.StatusCode)
	}

	// Link, cookie attributes, one use.
	resp, out = e.post(id, "links", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("link: %d %v", resp.StatusCode, out)
	}
	raw := out["url"].(string)
	u, _ := url.Parse(raw)
	if u.Scheme != "https" || u.RawQuery != "" || !strings.HasPrefix(u.Fragment, "code=") || e.srv.URL != u.Scheme+"://"+u.Host {
		t.Fatalf("link %q", raw)
	}
	code := strings.TrimPrefix(u.Fragment, "code=")
	resp, out = e.redeem(code)
	if resp.StatusCode != 200 {
		t.Fatalf("redeem: %d %v", resp.StatusCode, out)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		cookie = c
	}
	if cookie == nil || cookie.Name != "__Secure-spindle-viewer" || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api/shares/"+id+"/watch" {
		t.Fatalf("viewer cookie: %+v", cookie)
	}
	if strings.Contains(fmt.Sprint(out), cookie.Value) {
		t.Fatal("session token is in the response body")
	}
	if resp, out := e.redeem(code); resp.StatusCode != 410 || out["reason"] != "used" {
		t.Fatalf("reuse: %d %v", resp.StatusCode, out)
	}
	viewer := actor{cookies: []*http.Cookie{cookie}, headers: map[string]string{}}
	s := e.watch(viewer, id)
	if ev, ok := s.next(t, 2*time.Second); !ok || ev.Kind != "frame" {
		t.Fatalf("viewer first event: %+v %v", ev, ok)
	}
	s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "frame" && strings.Contains(ev.Text, "hosted") })
	// A viewer on the owner's routes, with or without a CSRF value, is refused.
	for _, path := range []string{"/api/shares/" + id + "/stop", "/api/shares/" + id + "/links", "/api/shares/" + id + "/output"} {
		if resp, _ := e.json(viewer, "POST", path, nil); resp.StatusCode != 403 {
			t.Errorf("viewer POST %s: %d", path, resp.StatusCode)
		}
	}
	if resp, _ := e.json(viewer, "GET", "/api/state", nil); resp.StatusCode != 403 {
		t.Fatalf("viewer state: %d", resp.StatusCode)
	}
	if resp, _ := e.json(viewer, "GET", "/api/shares/"+id, nil); resp.StatusCode != 403 {
		t.Fatalf("viewer status: %d", resp.StatusCode)
	}

	// Cross-origin requests are refused like every other route.
	r := e.request(e.owner, "POST", "/api/shares/"+id+"/links", nil, "application/json")
	r.Header.Set("Origin", "https://evil.example")
	if resp, err := e.client.Do(r); err != nil || resp.StatusCode != 403 {
		t.Fatalf("cross-origin: %v %v", resp, err)
	}
}

func TestDeviceSessionCannotUseShareRoutes(t *testing.T) {
	e := newShareEnv(t, shareOpts{hosted: true})
	id := e.create()
	m, _ := e.w.Send(t.Context(), "A private source", domain.NewID())
	a, err := e.w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Thread", "Body.")
	if err != nil {
		t.Fatal(err)
	}
	handoff, err := e.w.Handoff(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	resp, out := e.json(e.owner, "POST", "/api/device-links", map[string]string{"ticket_id": handoff.ID})
	if resp.StatusCode != 200 {
		t.Fatalf("device link: %d %v", resp.StatusCode, out)
	}
	u, _ := url.Parse(out["url"].(string))
	resp, out = e.json(actor{}, "POST", "/api/device-session", map[string]string{"code": strings.TrimPrefix(u.Fragment, "pair=")})
	if resp.StatusCode != 200 {
		t.Fatalf("device session: %d %v", resp.StatusCode, out)
	}
	device := actor{cookies: resp.Cookies(), headers: map[string]string{"X-Spindle-Device": "1", "X-Spindle-CSRF": out["csrf"].(string)}}
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/shares"}, {"POST", "/api/shares/" + id + "/output"}, {"POST", "/api/shares/" + id + "/resize"},
		{"GET", "/api/shares/" + id}, {"POST", "/api/shares/" + id + "/links"}, {"POST", "/api/shares/" + id + "/stop"},
		{"GET", "/api/shares/" + id + "/watch"},
	} {
		if resp, _ := e.json(device, c.method, c.path, map[string]int{"cols": 80, "rows": 24}); resp.StatusCode != 403 {
			t.Errorf("device %s %s: %d", c.method, c.path, resp.StatusCode)
		}
	}
	// A device cannot mint a viewer session out of nothing either.
	if resp, _ := e.redeem("0123456789abcdef0123456789abcdef"); resp.StatusCode != 404 {
		t.Fatalf("unknown code: %d", resp.StatusCode)
	}
}

func TestDemoModeNeedsLoopbackAndClientHeader(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	r, _ := http.NewRequest("POST", e.srv.URL+"/api/shares", strings.NewReader(`{"cols":80,"rows":24}`))
	r.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(r)
	if err != nil || resp.StatusCode != 403 {
		t.Fatalf("without client header: %v %v", resp, err)
	}
	id := e.create()
	// A page from another origin cannot create links or stream.
	r = e.request(e.owner, "POST", "/api/shares/"+id+"/links", nil, "application/json")
	r.Header.Set("Origin", "http://evil.example")
	if resp, err := e.client.Do(r); err != nil || resp.StatusCode != 403 {
		t.Fatalf("cross-origin: %v %v", resp, err)
	}
	// A non-loopback Host is refused.
	r = e.request(e.owner, "GET", "/api/shares/"+id, nil, "")
	r.Host = "gateway.example.com"
	if resp, err := e.client.Do(r); err != nil || resp.StatusCode != 403 {
		t.Fatalf("non-loopback host: %v %v", resp, err)
	}
	// The demo cookie is scoped, HttpOnly and SameSite=Strict, not Secure over http.
	redeem, _ := e.redeem(e.link(id))
	var found bool
	for _, c := range redeem.Cookies() {
		if strings.Contains(c.Name, "viewer") {
			found = true
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure || strings.HasPrefix(c.Name, "__Host-") {
				t.Fatalf("demo cookie: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("no viewer cookie")
	}
}

// ---- no recording (S18) -------------------------------------------------------

func TestLiveShareIsNeverRecorded(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	count := func() int {
		n := 0
		_ = filepath.Walk(e.dir, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && strings.Contains(p, ".assets") {
				n++
			}
			return nil
		})
		return n
	}
	recordings := func() int {
		resp, out := e.json(e.owner, "GET", "/api/recordings", nil)
		if resp.StatusCode != 200 {
			t.Fatalf("list: %d", resp.StatusCode)
		}
		list, _ := out["recordings"].([]any)
		return len(list)
	}
	before := count()
	id := e.create()
	s := e.watch(e.viewer(id), id)
	for i := range 20 {
		e.output(id, []byte(fmt.Sprintf("secret-looking line %d\r\n", i)))
		time.Sleep(10 * time.Millisecond)
	}
	e.post(id, "resize", map[string]int{"cols": 90, "rows": 30})
	s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "frame" && strings.Contains(ev.Text, "line 19") })
	if count() != before || recordings() != 0 {
		t.Fatalf("something was stored during the share: files %d -> %d, recordings %d", before, count(), recordings())
	}
	e.post(id, "stop", nil)
	s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
	if count() != before || recordings() != 0 {
		t.Fatalf("something was stored after the share: files %d -> %d, recordings %d", before, count(), recordings())
	}
	if st := e.w.Snapshot(); len(st.Messages) != 0 {
		t.Fatalf("share output reached the workspace: %d messages", len(st.Messages))
	}
}

// A browser sends a cookie only to paths under its Path. The owner who opens a
// viewing link in the same browser must keep the workspace.
func TestViewerCookieNeverReachesOwnerRoutesInTheSameBrowser(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	code := e.link(id)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: e.client.CheckRedirect}
	send := func(method, path string, body any) (*http.Response, []byte) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw = mustJSON(body)
		}
		resp, err := browser.Do(e.request(actor{headers: map[string]string{}}, method, path, raw, "application/json"))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp, data
	}
	resp, data := send("POST", "/api/share-session", map[string]string{"code": code})
	if resp.StatusCode != 200 {
		t.Fatalf("redeem: %d %s", resp.StatusCode, data)
	}
	var viewer *http.Cookie
	for _, c := range resp.Cookies() {
		if strings.Contains(c.Name, "viewer") {
			viewer = c
		}
	}
	if viewer == nil || viewer.Path != "/api/shares/"+id+"/watch" || !viewer.HttpOnly || viewer.SameSite != http.SameSiteStrictMode {
		t.Fatalf("viewer cookie: %+v", viewer)
	}
	for _, path := range []string{"/api/state", "/api/shares/" + id, "/api/recordings/frames"} {
		u, _ := url.Parse(e.srv.URL + path)
		for _, c := range jar.Cookies(u) {
			if strings.Contains(c.Name, "viewer") && path != "/api/shares/"+id+"/watch" {
				t.Fatalf("browser would send the viewer cookie to %s", path)
			}
		}
	}
	if resp, data := send("GET", "/api/state", nil); resp.StatusCode != 200 {
		t.Fatalf("owner state after redeeming a viewer link: %d %s", resp.StatusCode, data)
	}
	if resp, data := send("GET", "/api/shares/"+id, nil); resp.StatusCode != 200 {
		t.Fatalf("owner share status: %d %s", resp.StatusCode, data)
	}
	if resp, data := send("POST", "/api/shares/"+id+"/links", nil); resp.StatusCode != 200 {
		t.Fatalf("owner link: %d %s", resp.StatusCode, data)
	}
	// The same browser's viewer cookie still reaches the watch stream.
	u, _ := url.Parse(e.srv.URL + "/api/shares/" + id + "/watch")
	if cs := jar.Cookies(u); len(cs) != 1 || !strings.Contains(cs[0].Name, "viewer") {
		t.Fatalf("watch path cookies: %v", cs)
	}
}

func TestShareSessionIsRateLimitedPerClient(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	var last *http.Response
	limited := 0
	for i := 0; i < 15; i++ {
		resp, out := e.redeem("not-a-real-code")
		if resp.StatusCode == 429 {
			limited++
			last = resp
			if out["reason"] != "rate_limited" {
				t.Fatalf("429 body: %v", out)
			}
		} else if resp.StatusCode != 404 {
			t.Fatalf("attempt %d: %d %v", i, resp.StatusCode, out)
		}
	}
	if limited != 5 || last.Header.Get("Retry-After") != "60" {
		t.Fatalf("limited=%d", limited)
	}
	// Sign-in attempts have their own budget.
	if resp, _ := e.json(actor{}, "POST", "/api/login", map[string]string{"token": "x"}); resp.StatusCode == 429 {
		t.Fatal("share-session attempts used up the sign-in budget")
	}
}

// T14a: the owner may say why the share ended, from a fixed set. The gateway
// sends its own text for each value and never the client's.
func TestStopReasonIsMappedToFixedViewerText(t *testing.T) {
	for _, tc := range []struct {
		body any
		want string
	}{
		{nil, "The owner stopped sharing."},
		{map[string]string{}, "The owner stopped sharing."},
		{map[string]string{"reason": "stopped"}, "The owner stopped sharing."},
		{map[string]string{"reason": "exited"}, "The command exited."},
		{map[string]string{"reason": "time_limit"}, "The 5-minute limit was reached."},
		{map[string]string{"reason": "lost"}, "The connection to the gateway was lost."},
		{map[string]string{"reason": "behind"}, "Sharing could not keep up."},
	} {
		t.Run(tc.want+fmt.Sprint(tc.body), func(t *testing.T) {
			e := newShareEnv(t, shareOpts{})
			id := e.create()
			s := e.watch(e.viewer(id), id)
			if _, ok := s.next(t, 2*time.Second); !ok {
				t.Fatal("no first frame")
			}
			resp, out := e.post(id, "stop", tc.body)
			if resp.StatusCode != 200 || out["reason"] != tc.want {
				t.Fatalf("stop: %d %v", resp.StatusCode, out)
			}
			ev := s.until(t, time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
			if ev.Reason != tc.want {
				t.Fatalf("viewer reason = %q, want %q", ev.Reason, tc.want)
			}
		})
	}
}

func TestStopWithAnUnknownReasonIs400AndNothingIsEchoed(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	s := e.watch(e.viewer(id), id)
	if _, ok := s.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}
	for _, body := range []string{
		`{"reason":"<img src=x onerror=alert(1)>Free text"}`,
		`{"reason":"The command exited."}`, // display text is not the wire value
		`{"reason":"EXITED"}`,
		`{"reason":""}`,
		`{"reason":5}`,
		`{"reason":null}`,
		`{"reason":"exited","text":"free text"}`,
		`[]`,
		`not json`,
	} {
		resp, data := e.do(e.owner, "POST", "/api/shares/"+id+"/stop", []byte(body), "application/json")
		if resp.StatusCode != 400 {
			t.Errorf("%s: status %d, want 400", body, resp.StatusCode)
		}
		if strings.Contains(string(data), "Free text") || strings.Contains(string(data), "onerror") {
			t.Errorf("%s: the reply echoes client text: %s", body, data)
		}
	}
	if st := e.status(id); st["ended"] != false {
		t.Fatalf("a refused stop ended the share: %v", st)
	}
	// Nothing the client sent reached the viewer; the share is still live.
	for {
		ev, ok := s.next(t, 200*time.Millisecond)
		if !ok {
			break
		}
		if ev.Kind == "ended" || strings.Contains(string(ev.Raw["ended"]), "Free text") {
			t.Fatalf("viewer got %s", ev.Raw)
		}
	}
	// And the default still works afterwards.
	e.post(id, "stop", map[string]string{"reason": "behind"})
	ev := s.until(t, time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
	if ev.Reason != "Sharing could not keep up." {
		t.Fatalf("reason = %q", ev.Reason)
	}
}

func TestStopReasonDoesNotOverrideAnEarlierGatewayReason(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	e.post(id, "stop", map[string]string{"reason": "exited"})
	_, out := e.post(id, "stop", map[string]string{"reason": "lost"})
	if out["reason"] != "The command exited." {
		t.Fatalf("the first reason must win: %v", out)
	}
}

func TestViewerAndDeviceSessionsCannotStopAShareWithAReason(t *testing.T) {
	e := newShareEnv(t, shareOpts{hosted: true})
	id := e.create()
	viewer := e.viewer(id)
	viewer.headers = map[string]string{"X-Spindle-CSRF": "x"}
	for name, a := range map[string]actor{"viewer": viewer, "anonymous": {}} {
		resp, _ := e.json(a, "POST", "/api/shares/"+id+"/stop", map[string]string{"reason": "exited"})
		if resp.StatusCode != 401 && resp.StatusCode != 403 {
			t.Errorf("%s: stop answered %d", name, resp.StatusCode)
		}
	}
	if st := e.status(id); st["ended"] != false {
		t.Fatalf("a non-owner ended the share: %v", st)
	}
}

// T15: the viewer page is public like /phone, answers only GET, and carries
// no code or inline script.
func TestWatchPageIsPublicAndStatic(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		e := newShareEnv(t, shareOpts{hosted: hosted})
		resp, body := e.do(actor{}, "GET", "/watch", nil, "")
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			t.Fatalf("hosted=%v: %d %s", hosted, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		page := string(body)
		if !strings.Contains(page, "/static/watch.js") || !strings.Contains(page, "/static/frame.js") {
			t.Errorf("the page does not load the viewer scripts:\n%s", page)
		}
		if strings.Contains(page, "<input") || strings.Contains(page, "<textarea") || strings.Contains(page, "<form") || strings.Contains(page, "app.js") {
			t.Errorf("the viewer page must have no input and must not load the workspace script:\n%s", page)
		}
		if resp, _ := e.do(actor{}, "POST", "/watch", nil, ""); resp.StatusCode == 200 {
			t.Errorf("POST /watch answered 200")
		}
		if resp, _ := e.do(actor{}, "GET", "/watch/x", nil, ""); resp.StatusCode != 404 && resp.StatusCode != 401 && resp.StatusCode != 403 {
			t.Errorf("GET /watch/x answered %d", resp.StatusCode)
		}
		for _, f := range []string{"/static/watch.js", "/static/frame.js"} {
			if resp, _ := e.do(actor{}, "GET", f, nil, ""); resp.StatusCode != 200 {
				t.Errorf("%s: %d", f, resp.StatusCode)
			}
		}
	}
}

// ---- N7: one wording per stop reason ---------------------------------------

// hubClock drives the hub's frame ticker by hand: each Advance moves the time
// and delivers one tick, so a limit is reached without waiting for it.
type hubClock struct {
	mu   sync.Mutex
	t    time.Time
	tick chan time.Time
}

func newHubClock() *hubClock {
	return &hubClock{t: time.Unix(1_800_000_000, 0), tick: make(chan time.Time, 1)}
}
func (c *hubClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *hubClock) NewTicker(time.Duration) hub.Ticker { return hubTicker{c} }
func (c *hubClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	now := c.t
	c.mu.Unlock()
	select {
	case c.tick <- now:
	case <-time.After(time.Second):
	}
}

type hubTicker struct{ c *hubClock }

func (h hubTicker) C() <-chan time.Time { return h.c.tick }
func (hubTicker) Stop()                 {}

// Every way the gateway itself can end a share, and the owner's own stop, shows
// the viewer one of the fixed texts, and the owner's status says the same.
func TestGatewaySideStopsUseTheFixedTexts(t *testing.T) {
	endsWith := func(t *testing.T, e *shareEnv, id string, s *stream, want string) {
		t.Helper()
		ev := s.until(t, 3*time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
		if ev.Reason != want {
			t.Errorf("viewer reason = %q, want %q", ev.Reason, want)
		}
		if st := e.status(id); st["reason"] != want || st["ended"] != true {
			t.Errorf("owner status = %v, want reason %q", st, want)
		}
		s.drain(t)
	}
	first := func(t *testing.T, s *stream) {
		t.Helper()
		if _, ok := s.next(t, 2*time.Second); !ok {
			t.Fatal("no first frame")
		}
	}

	t.Run("the hub's own 5-minute limit", func(t *testing.T) {
		clk := newHubClock()
		e := newShareEnv(t, shareOpts{clock: clk})
		id := e.create()
		s := e.watch(e.viewer(id), id)
		first(t, s)
		clk.Advance(hub.TimeLimit)
		endsWith(t, e, id, s, "The 5-minute limit was reached.")
	})

	t.Run("rendering falls behind", func(t *testing.T) {
		clk := newHubClock()
		stuck := &recScreen{Screen: screen.New(80, 24), gate: make(chan struct{}), started: make(chan struct{})}
		t.Cleanup(func() { close(stuck.gate) })
		e := newShareEnv(t, shareOpts{clock: clk, screen: func(int, int) screen.Screen { return stuck }})
		id := e.create()
		s := e.watch(e.viewer(id), id)
		first(t, s)
		if resp, _ := e.output(id, []byte("stuck")); resp.StatusCode != 204 {
			t.Fatalf("output: %d", resp.StatusCode)
		}
		select {
		case <-stuck.started:
		case <-time.After(3 * time.Second):
			t.Fatal("the screen never saw the write")
		}
		clk.Advance(hub.RenderDeadline + 100*time.Millisecond)
		endsWith(t, e, id, s, "Sharing could not keep up.")
	})

	t.Run("the input bound is passed", func(t *testing.T) {
		stuck := &recScreen{Screen: screen.New(80, 24), gate: make(chan struct{}), started: make(chan struct{})}
		t.Cleanup(func() { close(stuck.gate) })
		e := newShareEnv(t, shareOpts{screen: func(int, int) screen.Screen { return stuck }})
		id := e.create()
		s := e.watch(e.viewer(id), id)
		first(t, s)
		chunk := make([]byte, 60<<10)
		for i := range chunk {
			chunk[i] = 'x'
		}
		refused := false
		for i := 0; i < 40 && !refused; i++ {
			resp, out := e.output(id, chunk)
			if resp.StatusCode == 410 {
				refused = true
				if out["reason"] != "Sharing could not keep up." {
					t.Errorf("the 410 reply says %v", out)
				}
			}
		}
		if !refused {
			t.Fatal("2.4 MiB of output into a stuck screen was never refused")
		}
		endsWith(t, e, id, s, "Sharing could not keep up.")
	})

	t.Run("the viewer session expires", func(t *testing.T) {
		e := newShareEnv(t, shareOpts{heartbeat: 40 * time.Millisecond})
		id := e.create()
		s := e.watch(e.viewer(id), id)
		first(t, s)
		e.now.Add(11 * time.Minute)
		ev := s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" })
		if ev.Reason != "Your viewing session expired." {
			t.Errorf("reason = %q", ev.Reason)
		}
	})
}
