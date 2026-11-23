//go:build !windows

package integration_tests

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/creack/pty"
	"spindle.local/spindle/internal/client"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

// screen runs the real `spindle tui` binary in a pseudo-terminal and keeps a
// terminal-emulator copy of what it draws. Captured bytes are only ever fed to
// the emulator, never to the host terminal.
type screen struct {
	t    *testing.T
	pty  *os.File
	mu   sync.Mutex
	emu  *vt.Emulator
	done chan struct{}
}

func startTUI(t *testing.T, base string) *screen {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "spindle")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../cmd/spindle")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build spindle: %v\n%s", err, out)
	}
	cmd := exec.CommandContext(t.Context(), bin, "tui", "--url", base, "--drafts", filepath.Join(t.TempDir(), "drafts.json"))
	env := []string{"NO_COLOR=1", "TERM=xterm-256color", "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	cmd.Env = env
	p, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 120, Rows: 36})
	if err != nil {
		t.Fatal(err)
	}
	s := &screen{t: t, pty: p, emu: vt.NewEmulator(120, 36), done: make(chan struct{})}
	go func() {
		// The emulator answers terminal queries (cursor position, colours) on
		// its input pipe; forward them so Bubble Tea does not wait for them.
		_, _ = io.Copy(p, s.emu)
	}()
	go func() {
		defer close(s.done)
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				s.mu.Lock()
				_, _ = s.emu.Write(buf[:n])
				s.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_, _ = p.WriteString("\x03")
		time.Sleep(50 * time.Millisecond)
		_ = p.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return s
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ansi.Strip(s.emu.String())
}

func (s *screen) press(keys string) {
	s.t.Helper()
	if _, err := s.pty.WriteString(keys); err != nil {
		s.t.Fatal(err)
	}
}

// waitFor waits until the rendered screen contains every text, and returns it.
func (s *screen) waitFor(texts ...string) string {
	s.t.Helper()
	var last string
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		last = s.text()
		ok := true
		for _, want := range texts {
			ok = ok && strings.Contains(last, want)
		}
		if ok {
			return last
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.t.Fatalf("terminal never showed %q at 120x36; last screen:\n%s", texts, last)
	return ""
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not a JSON object: %#v", v)
	}
	return m
}

func asList(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("not a JSON array: %#v", v)
	}
	return l
}

func str(v any) string { s, _ := v.(string); return s }

func strs(t *testing.T, v any) []string {
	t.Helper()
	var out []string
	for _, item := range asList(t, v) {
		out = append(out, str(item))
	}
	return out
}

// TestBrowserAndTerminalShowTheSameDecisionIdentity resurrects two messages from
// two nicks, posts one reply, and compares what the browser reads (/api/state
// and /api/article, as app.js does) with what the terminal reads and draws.
//
// The terminal draws author, local time, text and reply text but never a
// Message-ID or msgid, so for IDs the terminal side is the snapshot the TUI
// fetches through internal/client; for everything it does draw, the rendered
// 120x36 screen is checked as well.
func TestBrowserAndTerminalShowTheSameDecisionIdentity(t *testing.T) {
	cfg, irc, news := fixture(t)
	w := open(t, cfg)
	base := api(t, w)

	ana, err := wire.ConnectIRC(t.Context(), irc.Endpoint(), "ana", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ana.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	first, err := ana.Send(ctx, "Keep one retry key per operation.", "ident", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	second := send(t, w, "Reuse it after a lost acknowledgement.")
	eventually(t, func() bool {
		seen := map[string]bool{}
		for _, m := range w.Snapshot().Messages {
			seen[m.ID] = true
		}
		return seen[first.ID] && seen[second.ID]
	})

	var root domain.Article
	request(t, base, "/api/resurrect", map[string]any{"operation_id": domain.NewID(), "message_ids": []string{first.ID, second.ID}, "title": "One key per operation", "summary": "Reuse the key on every retry."}, 200, &root)
	var reply domain.Article
	request(t, base, "/api/replies", map[string]any{"thread_id": root.ID, "request_id": domain.NewID(), "text": "Agreed, and log the key."}, 200, &reply)

	// Browser path: the JSON app.js reads, as untyped JSON.
	var page map[string]any
	request(t, base, "/api/state", nil, 200, &page)
	threads := asList(t, page["threads"])
	if len(threads) != 1 {
		t.Fatalf("browser sees %d decisions, want 1", len(threads))
	}
	thread := asMap(t, threads[0])
	webRoot := asMap(t, thread["root"])
	webReplies := asList(t, thread["replies"])
	if len(webReplies) != 1 {
		t.Fatalf("browser sees %d replies, want 1", len(webReplies))
	}
	webReply := asMap(t, webReplies[0])
	webSources := asList(t, webRoot["sources"])
	articleText := string(request(t, base, "/api/article?id="+root.ID, nil, 200, nil))

	// Terminal path: the same fetch the TUI makes, through internal/client.
	httpClient, err := client.New(base)
	if err != nil {
		t.Fatal(err)
	}
	res, err := httpClient.Get(base + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var tuiState workspace.Snapshot
	if err = json.NewDecoder(res.Body).Decode(&tuiState); err != nil {
		t.Fatal(err)
	}
	if len(tuiState.Threads) != 1 || len(tuiState.Threads[0].Replies) != 1 {
		t.Fatalf("terminal snapshot: %+v", tuiState.Threads)
	}
	tuiRoot, tuiReply := tuiState.Threads[0].Root, tuiState.Threads[0].Replies[0]

	// Independent reader: the article straight from the NNTP fixture.
	nntpRoot, err := (wire.NNTP{Endpoint: news.Endpoint()}).Article(t.Context(), root.ID)
	if err != nil {
		t.Fatal(err)
	}
	nntpReply, err := (wire.NNTP{Endpoint: news.Endpoint()}).Article(t.Context(), reply.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Decision Message-ID.
	for name, got := range map[string]string{"browser": str(webRoot["id"]), "terminal snapshot": tuiRoot.ID, "NNTP": nntpRoot.ID} {
		if got != root.ID {
			t.Errorf("%s decision Message-ID %q, want %q", name, got, root.ID)
		}
	}
	if !strings.Contains(articleText, "Message-ID: "+root.ID) {
		t.Errorf("/api/article lacks Message-ID %s:\n%s", root.ID, articleText)
	}

	// Sources: server msgid, event ID, author and time.
	// The live-room messages the workspace ingested carry the event IDs (the
	// ana client above has its own network identity, so its copy does not).
	var want []domain.Message
	for _, id := range []string{first.ID, second.ID} {
		i := slices.IndexFunc(w.Snapshot().Messages, func(m domain.Message) bool { return m.ID == id })
		if i < 0 {
			t.Fatalf("live room lost message %s", id)
		}
		want = append(want, w.Snapshot().Messages[i])
	}
	if len(webSources) != 2 || len(tuiRoot.Sources) != 2 {
		t.Fatalf("source counts: browser %d, terminal %d, want 2", len(webSources), len(tuiRoot.Sources))
	}
	if !slices.Equal(strs(t, webRoot["source_ids"]), tuiRoot.SourceIDs) || !slices.Equal(tuiRoot.SourceIDs, nntpRoot.SourceIDs) {
		t.Errorf("source IDs differ: browser %v, terminal %v, NNTP %v", webRoot["source_ids"], tuiRoot.SourceIDs, nntpRoot.SourceIDs)
	}
	for i, src := range want {
		b, tm := asMap(t, webSources[i]), tuiRoot.Sources[i]
		if str(b["id"]) != src.ID || tm.ID != src.ID {
			t.Errorf("source %d msgid: browser %q, terminal %q, want %q", i, b["id"], tm.ID, src.ID)
		}
		if src.EventID == "" || str(b["event_id"]) != src.EventID || tm.EventID != src.EventID {
			t.Errorf("source %d event ID: browser %q, terminal %q, want %q", i, b["event_id"], tm.EventID, src.EventID)
		}
		if str(b["author"]) != src.Author || tm.Author != src.Author {
			t.Errorf("source %d author: browser %q, terminal %q, want %q", i, b["author"], tm.Author, src.Author)
		}
		webTime, err := time.Parse(time.RFC3339Nano, str(b["time"]))
		if err != nil || !webTime.Equal(src.Time) || !tm.Time.Equal(src.Time) {
			t.Errorf("source %d time: browser %q, terminal %v, want %v (%v)", i, b["time"], tm.Time, src.Time, err)
		}
	}
	if want[0].Author == want[1].Author {
		t.Fatalf("both sources have author %q", want[0].Author)
	}

	// Reply Message-ID and References.
	for name, got := range map[string]string{"browser": str(webReply["id"]), "terminal snapshot": tuiReply.ID, "NNTP": nntpReply.ID} {
		if got != reply.ID {
			t.Errorf("%s reply Message-ID %q, want %q", name, got, reply.ID)
		}
	}
	refs := []string{root.ID}
	for name, got := range map[string][]string{"browser": strs(t, webReply["references"]), "terminal snapshot": tuiReply.References, "NNTP": nntpReply.References} {
		if !slices.Equal(got, refs) {
			t.Errorf("%s reply References %v, want %v", name, got, refs)
		}
	}
	replyText := string(request(t, base, "/api/article?id="+reply.ID, nil, 200, nil))
	if !strings.Contains(replyText, "Message-ID: "+reply.ID) || !strings.Contains(replyText, "References: "+root.ID) {
		t.Errorf("/api/article reply headers disagree:\n%s", replyText)
	}

	// What the terminal draws at 120x36: decision, counts, reply, then Sources.
	tui := startTUI(t, base)
	tui.waitFor("One key per operation")
	tui.press("d")
	detail := tui.waitFor("2 sources · 1 reply", "Agreed, and log the key.")
	if !strings.Contains(detail, "One key per operation") {
		t.Errorf("decision title missing:\n%s", detail)
	}
	tui.press("s")
	sources := tui.waitFor("ORIGINAL CONVERSATION")
	for _, src := range want {
		head := src.Author + "  " + src.Time.Local().Format("15:04")
		sources = tui.waitFor(head, src.Text)
	}
	t.Logf("terminal Sources view:\n%s", sources)
}
