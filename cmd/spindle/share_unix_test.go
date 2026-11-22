//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/reason"
	"spindle.local/spindle/internal/termshare/record"
)

// fakeGateway stands in for the share routes of the web handler, with hooks
// for the cases a real gateway only reaches by accident.
type fakeGateway struct {
	*httptest.Server
	release chan struct{} // closed at cleanup, frees blocked handlers

	mu       sync.Mutex
	events   []string // "create", "links", "output", "resize", "status", "stop" in arrival order
	outputs  [][]byte
	resizes  []string
	stops    int
	stopBody []string // body of each stop request
	linkReqs int

	createStatus int                                     // 0 means 201
	output       func(w http.ResponseWriter, n int) bool // returns true when it wrote the reply; n counts output requests
	audience     int
	statusEnded  string // non-empty: status reports the share ended with this reason
}

func newFakeGateway(t *testing.T) *fakeGateway {
	g := &fakeGateway{release: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/shares", func(w http.ResponseWriter, r *http.Request) {
		g.note("create")
		if g.createStatus == 409 {
			w.WriteHeader(409)
			_, _ = io.WriteString(w, `{"error":"A share is already running; stop it before starting another","reason":"running"}`)
			return
		}
		w.WriteHeader(201)
		_, _ = io.WriteString(w, `{"id":"s1","started":"2026-01-01T00:00:00Z"}`)
	})
	mux.HandleFunc("POST /api/shares/s1/links", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.linkReqs++
		n := g.linkReqs
		g.events = append(g.events, "links")
		g.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"url": fmt.Sprintf("http://gw.test/watch#code=CODE%d", n), "expires": time.Now().Add(30 * time.Minute).UTC()})
	})
	mux.HandleFunc("POST /api/shares/s1/output", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.events = append(g.events, "output")
		g.outputs = append(g.outputs, body)
		n, hook := len(g.outputs), g.output
		g.mu.Unlock()
		if hook != nil && hook(w, n) {
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/shares/s1/resize", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.events = append(g.events, "resize")
		g.resizes = append(g.resizes, string(bytes.TrimSpace(body)))
		g.mu.Unlock()
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/shares/s1", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		aud, ended := g.audience, g.statusEnded
		g.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "s1", "audience": aud, "elapsed_ms": 1000, "ended": ended != "", "reason": ended})
	})
	mux.HandleFunc("POST /api/shares/s1/stop", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.stops++
		g.stopBody = append(g.stopBody, string(body))
		g.events = append(g.events, "stop")
		g.mu.Unlock()
		_, _ = io.WriteString(w, `{"id":"s1","ended":true,"reason":"The owner stopped sharing."}`)
	})
	g.Server = httptest.NewServer(mux)
	t.Cleanup(func() { close(g.release); g.Server.Close() })
	return g
}

func (g *fakeGateway) note(ev string) {
	g.mu.Lock()
	g.events = append(g.events, ev)
	g.mu.Unlock()
}

func (g *fakeGateway) sent() []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return bytes.Join(g.outputs, nil)
}

func (g *fakeGateway) stopCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stops
}

// stopReasons returns the "reason" of each stop request ("" when none was sent).
func (g *fakeGateway) stopReasons() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []string{}
	for _, b := range g.stopBody {
		var v struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal([]byte(b), &v)
		out = append(out, v.Reason)
	}
	return out
}

func (g *fakeGateway) wantStopReason(t *testing.T, want string) {
	t.Helper()
	got := g.stopReasons()
	if len(got) != 1 || got[0] != want {
		t.Fatalf("stop reasons = %q, want [%q]", got, want)
	}
	if text, ok := reason.Text(want); !ok || !reason.Fixed(text) {
		t.Fatalf("the CLI sent %q, which has no fixed viewer text", want)
	}
}

func (g *fakeGateway) index(ev string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, e := range g.events {
		if e == ev {
			return i
		}
	}
	return -1
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 1000; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func runShareWithin(t *testing.T, d time.Duration, e *recEnv, args ...string) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- runShare(e.stdio, args) }()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		t.Fatalf("share did not finish within %v\nstderr:\n%s", d, e.stderr.String())
		return nil
	}
}

func TestShareSendsOutputInOrderInChunksOfAtMost64KiB(t *testing.T) {
	g := newFakeGateway(t)
	e := newRecEnv(t, strings.NewReader(""))
	script := `i=0; while [ $i -lt 40 ]; do head -c 5000 /dev/zero | tr '\0' "$(printf %d $((i%10)))"; i=$((i+1)); done; printf END`
	if err := runShareWithin(t, 30*time.Second, e, "--url", g.URL, "--", "sh", "-c", script); err != nil {
		t.Fatalf("%v\n%s", err, e.stderr.String())
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.outputs) == 0 {
		t.Fatal("no output reached the gateway")
	}
	for i, o := range g.outputs {
		if len(o) == 0 || len(o) > 64<<10 {
			t.Fatalf("chunk %d has %d bytes", i, len(o))
		}
	}
	got := string(bytes.Join(g.outputs, nil))
	if got != e.stdout.String() {
		t.Fatalf("gateway got %d bytes, the local terminal %d: they differ or are out of order", len(got), len(e.stdout.String()))
	}
	if len(got) < 200000 || !strings.HasSuffix(got, "END") {
		t.Fatalf("expected the whole 200 KB and END, got %d bytes", len(got))
	}
}

func TestShareChunksNeverExceed64KiBForAHugeSingleWrite(t *testing.T) {
	// The queue joins small writes up to 64 KiB, so check the cap with a direct feed too.
	q := newShareQueue(1 << 20)
	for i := 0; i < 5; i++ {
		if !q.add(bytes.Repeat([]byte{'a'}, 32<<10)) {
			t.Fatal("queue refused a write within its bound")
		}
	}
	total := 0
	for {
		item, ok := q.next(false)
		if !ok {
			break
		}
		if len(item.data) > 64<<10 {
			t.Fatalf("chunk of %d bytes", len(item.data))
		}
		total += len(item.data)
	}
	if total != 5*(32<<10) {
		t.Fatalf("total %d", total)
	}
}

func TestCtrlBracketStopsTheShareCallsStopAndIsNeverSent(t *testing.T) {
	g := newFakeGateway(t)
	pr, pw := io.Pipe()
	e := newRecEnv(t, pr)
	done := make(chan error, 1)
	go func() { done <- runShare(e.stdio, []string{"--url", g.URL, "--", "cat"}) }()
	go func() {
		_, _ = pw.Write([]byte("hi"))
		for i := 0; i < 500 && !strings.Contains(string(g.sent()), "hi"); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		_, _ = pw.Write([]byte("\x1d"))
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%v\n%s", err, e.stderr.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Ctrl+] did not stop the share")
	}
	sent := g.sent()
	if !bytes.Contains(sent, []byte("hi")) {
		t.Fatalf("the echoed text never reached the gateway: %q", sent)
	}
	if bytes.IndexByte(sent, 0x1d) >= 0 || bytes.Contains(sent, []byte("^]")) {
		t.Fatalf("the stop key reached /output: %q", sent)
	}
	if g.stopCount() != 1 {
		t.Fatalf("stop called %d times", g.stopCount())
	}
	if e.term.isRaw() || e.term.restores != 1 {
		t.Fatalf("terminal left raw: raw=%v restores=%d", e.term.isRaw(), e.term.restores)
	}
	if got := e.stderr.String(); !strings.Contains(got, "Sharing stopped: you stopped it.") {
		t.Fatalf("no final reason:\n%s", got)
	}
}

func TestSecondShareIsRefusedBeforeAnythingRuns(t *testing.T) {
	g := newFakeGateway(t)
	g.createStatus = 409
	e := newRecEnv(t, strings.NewReader(""))
	marker := filepath.Join(t.TempDir(), "ran")
	err := runShareWithin(t, 10*time.Second, e, "--url", g.URL, "--", "touch", marker)
	if err == nil || !strings.Contains(err.Error(), "running") || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("error = %v, want the gateway's reason with \"running\"", err)
	}
	if _, serr := os.Stat(marker); serr == nil {
		t.Fatal("the command ran")
	}
	if e.term.makeRaw != 0 || g.index("links") >= 0 || g.index("output") >= 0 {
		t.Fatalf("something started: makeRaw=%d events=%v", e.term.makeRaw, g.events)
	}
}

func TestUnreachableGatewayIsExplainedAndNothingRuns(t *testing.T) {
	e := newRecEnv(t, strings.NewReader(""))
	marker := filepath.Join(t.TempDir(), "ran")
	err := runShareWithin(t, 10*time.Second, e, "--url", deadURL, "--", "touch", marker)
	if err == nil || !strings.Contains(err.Error(), "no Spindle gateway is running") {
		t.Fatalf("error = %v", err)
	}
	if _, serr := os.Stat(marker); serr == nil || e.term.makeRaw != 0 {
		t.Fatal("something started")
	}
}

func TestLinkCountIsValidatedBeforeAnyRequest(t *testing.T) {
	g := newFakeGateway(t)
	for _, n := range []string{"0", "6", "-1"} {
		e := newRecEnv(t, strings.NewReader(""))
		if err := runShareWithin(t, 5*time.Second, e, "--url", g.URL, "--links", n, "--", "true"); err == nil {
			t.Errorf("--links %s accepted", n)
		}
	}
	if g.index("create") >= 0 {
		t.Fatalf("a share was created for an invalid --links: %v", g.events)
	}
}

func TestLinksArePrintedOnStderrWithTheWarningBeforeTheCommandStarts(t *testing.T) {
	g := newFakeGateway(t)
	e := newRecEnv(t, strings.NewReader(""))
	if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--links", "3", "--", "printf", "x"); err != nil {
		t.Fatal(err)
	}
	got := e.stderr.String()
	for _, want := range []string{"http://gw.test/watch#code=CODE1", "http://gw.test/watch#code=CODE2", "http://gw.test/watch#code=CODE3", "expires", "Anyone with a link can watch", "until the share ends", "Nothing is recorded"} {
		if !strings.Contains(got, want) {
			t.Errorf("stderr lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(e.stdout.String(), "CODE1") {
		t.Fatal("a viewer link went to stdout, the shared stream")
	}
	if g.linkReqs != 3 {
		t.Fatalf("%d link requests", g.linkReqs)
	}
	if g.index("output") >= 0 && g.index("links") > g.index("output") {
		t.Fatalf("links were made after output started: %v", g.events)
	}
	if !strings.Contains(got, "Ctrl+] stops") || !strings.Contains(got, "Sharing") {
		t.Fatalf("no indicator:\n%s", got)
	}
}

func TestDefaultIsOneLink(t *testing.T) {
	g := newFakeGateway(t)
	e := newRecEnv(t, strings.NewReader(""))
	if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "true"); err != nil {
		t.Fatal(err)
	}
	if g.linkReqs != 1 {
		t.Fatalf("%d link requests, want 1", g.linkReqs)
	}
}

func TestGatewayAnswering410StopsTheChildAndShowsTheReason(t *testing.T) {
	const gwReason = "Sharing could not keep up."
	g := newFakeGateway(t)
	g.output = func(w http.ResponseWriter, n int) bool {
		if n < 2 {
			return false
		}
		w.WriteHeader(410)
		_, _ = io.WriteString(w, `{"error":"This share has ended: `+gwReason+`","reason":"`+gwReason+`"}`)
		return true
	}
	e := newRecEnv(t, strings.NewReader(""))
	pidFile := filepath.Join(t.TempDir(), "pid")
	script := `echo $$ > ` + pidFile + `; while :; do echo tick; sleep 0.05; done`
	start := time.Now()
	if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "sh", "-c", script); err != nil {
		t.Fatalf("%v\n%s", err, e.stderr.String())
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("took too long to stop")
	}
	pid := readPid(t, pidFile)
	waitFor(t, "the child to be gone", func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) })
	if got := e.stderr.String(); !strings.Contains(got, "Sharing stopped: "+gwReason) {
		t.Fatalf("reason not shown:\n%s", got)
	}
	if e.term.isRaw() || e.term.restores != 1 {
		t.Fatal("terminal not restored")
	}
}

func TestStatusEndedWithAReasonStopsTheShare(t *testing.T) {
	g := newFakeGateway(t)
	g.statusEnded = "The 5-minute limit was reached."
	e := newRecEnv(t, strings.NewReader(""))
	if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "sleep", "30"); err != nil {
		t.Fatal(err)
	}
	if got := e.stderr.String(); !strings.Contains(got, "Sharing stopped: The 5-minute limit was reached.") {
		t.Fatalf("reason not shown:\n%s", got)
	}
}

func readPid(t *testing.T, path string) int {
	t.Helper()
	var data []byte
	waitFor(t, "the pid file", func() bool {
		var err error
		data, err = os.ReadFile(path)
		return err == nil && strings.HasSuffix(string(data), "\n")
	})
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func TestSlowGatewayStopsTheShareWithTheQueueReasonAndNeverBlocksTheTerminal(t *testing.T) {
	g := newFakeGateway(t)
	g.output = func(w http.ResponseWriter, n int) bool {
		select { // the gateway never answers
		case <-g.release:
		case <-time.After(30 * time.Second):
		}
		return true
	}
	e := newRecEnv(t, strings.NewReader(""))
	script := `i=0; while [ $i -lt 2000 ]; do head -c 4096 /dev/zero | tr '\0' b; i=$((i+1)); done; printf DONE`
	start := time.Now()
	if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "sh", "-c", script); err != nil {
		t.Fatalf("%v\n%s", err, e.stderr.String())
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %v: the slow gateway held the terminal up", time.Since(start))
	}
	if got := e.stderr.String(); !strings.Contains(got, "Sharing stopped: the gateway could not keep up with the output") {
		t.Fatalf("no queue reason:\n%s", got)
	}
	if n := len(e.stdout.String()); n < shareQueueBytes {
		t.Fatalf("the local terminal got only %d bytes; it should have kept receiving while the queue filled (%d)", n, shareQueueBytes)
	}
	if g.stopCount() != 1 {
		t.Fatalf("stop called %d times", g.stopCount())
	}
	if e.term.isRaw() {
		t.Fatal("terminal left raw")
	}
}

func TestIndicatorShowsAudienceAndTime(t *testing.T) {
	g := newFakeGateway(t)
	g.audience = 2
	e := newRecEnv(t, strings.NewReader(""))
	e.OutTerm = nil // stdout is not the shared stream, so the line may be redrawn
	if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "sleep", "3"); err != nil {
		t.Fatal(err)
	}
	got := e.stderr.String()
	for _, want := range []string{"Sharing  2 watching", "elapsed", "left", "Ctrl+] stops", "\r\x1b[2K"} {
		if !strings.Contains(got, want) {
			t.Errorf("indicator lacks %q:\n%q", want, got)
		}
	}
	if !strings.Contains(got, "Sharing stopped: the command exited. 2 viewers were watching.") {
		t.Errorf("final line:\n%q", got)
	}
}

func TestIndicatorIsNotRedrawnOverTheSharedTerminal(t *testing.T) {
	g := newFakeGateway(t)
	e := newRecEnv(t, strings.NewReader(""))
	e.Record = func(ctx context.Context, cfg record.Config) (record.Result, error) {
		for _, el := range []time.Duration{0, time.Second, 2 * time.Second} {
			cfg.Status(record.Status{Elapsed: el, Remaining: record.MaxDuration - el})
		}
		return record.Result{Reason: record.StopExited}, nil
	}
	if err := runShareWithin(t, 10*time.Second, e, "--url", g.URL); err != nil {
		t.Fatal(err)
	}
	got := e.stderr.String()
	if strings.Contains(got, "\x1b") || strings.Count(got, "Sharing  ") != 1 {
		t.Fatalf("the indicator was redrawn over the shared screen:\n%q", got)
	}
}

func TestResizesAreSentToTheGateway(t *testing.T) {
	g := newFakeGateway(t)
	e := newRecEnv(t, strings.NewReader(""))
	sizes := make(chan record.Size, 1)
	e.Resize = func(context.Context, terminal) <-chan record.Size { return sizes }
	e.Record = func(ctx context.Context, cfg record.Config) (record.Result, error) {
		sizes <- record.Size{Cols: 500, Rows: 200}
		select {
		case <-cfg.Resize:
		case <-time.After(5 * time.Second):
			return record.Result{}, errors.New("no resize reached Record")
		}
		return record.Result{Reason: record.StopExited}, nil
	}
	if err := runShareWithin(t, 10*time.Second, e, "--url", g.URL); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.resizes) != 1 || g.resizes[0] != `{"cols":300,"rows":100}` {
		t.Fatalf("resizes = %v", g.resizes)
	}
}

func TestShareStartsWithTheTerminalSizeAndRecordsNothing(t *testing.T) {
	g := newFakeGateway(t)
	e := newRecEnv(t, strings.NewReader(""))
	e.term.cols, e.term.rows = 120, 40
	var cfgSeen record.Config
	e.Record = func(ctx context.Context, cfg record.Config) (record.Result, error) {
		cfgSeen = cfg
		return record.Result{Reason: record.StopExited}, nil
	}
	if err := runShareWithin(t, 10*time.Second, e, "--url", g.URL); err != nil {
		t.Fatal(err)
	}
	if !cfgSeen.NoRecording || cfgSeen.Output != nil || cfgSeen.Cols != 120 || cfgSeen.Rows != 40 {
		t.Fatalf("config = %+v", cfgSeen)
	}
	if left, _ := filepath.Glob(filepath.Join(e.temp, "*")); len(left) != 0 {
		t.Fatalf("share wrote files: %v", left)
	}
}

func TestShareRestoresTheTerminalAndStopsOnEveryExitPath(t *testing.T) {
	for _, tc := range []struct {
		name      string
		in        io.Reader
		rec       func(context.Context, record.Config) (record.Result, error)
		wantErr   string
		wantPanic bool
	}{
		{"error", strings.NewReader(""), func(context.Context, record.Config) (record.Result, error) {
			return record.Result{}, errors.New("record: start failed")
		}, "start failed", false},
		{"panic in Record", strings.NewReader(""), func(context.Context, record.Config) (record.Result, error) { panic("boom") }, "", true},
		{"panic reading the keyboard", panicReader{}, func(ctx context.Context, cfg record.Config) (record.Result, error) {
			_, _ = cfg.Input.Read(make([]byte, 8))
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
				return record.Result{}, errors.New("the panic did not stop the share")
			}
			return record.Result{Reason: record.StopCancelled}, nil
		}, "panic", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newFakeGateway(t)
			e := newRecEnv(t, tc.in)
			e.Record = tc.rec
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil != tc.wantPanic {
						t.Fatalf("panic = %v, want %v", r, tc.wantPanic)
					}
				}()
				err = runShare(e.stdio, []string{"--url", g.URL})
			}()
			if e.term.makeRaw != 1 || e.term.restores != 1 || e.term.isRaw() {
				t.Fatalf("makeRaw=%d restores=%d raw=%v", e.term.makeRaw, e.term.restores, e.term.isRaw())
			}
			if g.stopCount() != 1 {
				t.Fatalf("the share was not stopped: %d stops", g.stopCount())
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestShareNeedsACommandAfterTheDashes(t *testing.T) {
	g := newFakeGateway(t)
	e := newRecEnv(t, strings.NewReader(""))
	if err := runShareWithin(t, 5*time.Second, e, "--url", g.URL, "make", "test"); err == nil || g.index("create") >= 0 {
		t.Fatalf("err=%v events=%v", err, g.events)
	}
}

// T14a: each way the share ends tells the gateway why, so viewers read the
// real reason.
func TestStopPathsSendTheMatchingReasonToTheGateway(t *testing.T) {
	t.Run("command exited", func(t *testing.T) {
		g := newFakeGateway(t)
		e := newRecEnv(t, strings.NewReader(""))
		if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "printf", "x"); err != nil {
			t.Fatal(err)
		}
		g.wantStopReason(t, "exited")
	})
	t.Run("ctrl+] stopped", func(t *testing.T) {
		g := newFakeGateway(t)
		pr, pw := io.Pipe()
		e := newRecEnv(t, pr)
		go func() {
			time.Sleep(300 * time.Millisecond)
			_, _ = pw.Write([]byte("\x1d"))
		}()
		if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "cat"); err != nil {
			t.Fatal(err)
		}
		g.wantStopReason(t, "stopped")
	})
	t.Run("five-minute limit", func(t *testing.T) {
		g := newFakeGateway(t)
		e := newRecEnv(t, strings.NewReader(""))
		e.Record = func(context.Context, record.Config) (record.Result, error) {
			return record.Result{Reason: record.StopTimeLimit}, nil
		}
		if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL); err != nil {
			t.Fatal(err)
		}
		g.wantStopReason(t, "time_limit")
	})
	t.Run("connection lost", func(t *testing.T) {
		g := newFakeGateway(t)
		g.output = func(w http.ResponseWriter, n int) bool {
			if n < 2 {
				return false
			}
			c, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				c.Close()
			}
			return true
		}
		e := newRecEnv(t, strings.NewReader(""))
		script := `while :; do echo tick; sleep 0.05; done`
		if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "sh", "-c", script); err != nil {
			t.Fatal(err)
		}
		g.wantStopReason(t, "lost")
	})
	t.Run("gateway could not keep up", func(t *testing.T) {
		g := newFakeGateway(t)
		g.output = func(w http.ResponseWriter, n int) bool {
			select {
			case <-g.release:
			case <-time.After(30 * time.Second):
			}
			return true
		}
		e := newRecEnv(t, strings.NewReader(""))
		script := `i=0; while [ $i -lt 2000 ]; do head -c 4096 /dev/zero | tr '\0' b; i=$((i+1)); done`
		if err := runShareWithin(t, 20*time.Second, e, "--url", g.URL, "--", "sh", "-c", script); err != nil {
			t.Fatal(err)
		}
		g.wantStopReason(t, "behind")
	})
}
