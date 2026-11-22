package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
)

// UX01: a draft written while the gateway is known to be offline stays
// editable; Enter does not send it and says when it will.
func TestOfflineEnterKeepsDraftEditable(t *testing.T) {
	m := baseModel()
	m.url = "http://127.0.0.1:7999"
	m.input("chat")
	m = press(m, "written during an outage")
	next, _ := m.Update(stateMsg{err: errors.New("connection refused")})
	m = next.(model)
	if !strings.Contains(m.View().Content, "Enter sends once the workspace reconnects") {
		t.Fatal("the editor does not say that Enter waits for the workspace")
	}
	m, cmd := key(m, tea.KeyEnter, "")
	if m.busy || m.frozen || (cmd != nil && isAction(cmd)) {
		t.Fatal("Enter sent or froze a draft while the workspace was offline")
	}
	m = press(m, "!")
	if m.buffer != "written during an outage!" {
		t.Fatalf("draft is not editable after Enter while offline: %q", m.buffer)
	}
}

// UX01: a refused connection proves nothing was sent, so the draft is not
// frozen and the message says so in plain words.
func TestRefusedConnectionLeavesDraftEditable(t *testing.T) {
	m := baseModel()
	m.url = closedURL(t)
	m.input("chat")
	m = press(m, "hello")
	m, cmd := key(m, tea.KeyEnter, "")
	if cmd == nil {
		t.Fatal("no send command")
	}
	m = applyCommand(t, m, cmd)
	if m.frozen || m.busy {
		t.Fatal("a refused connection froze the draft")
	}
	if !strings.Contains(m.notice, "nothing was sent") {
		t.Fatalf("notice = %q", m.notice)
	}
	m = press(m, "!")
	if m.buffer != "hello!" {
		t.Fatalf("draft not editable after refused send: %q", m.buffer)
	}
}

// UX01: a draft that was already unconfirmed stays frozen even when the
// check attempt itself is refused; the first attempt may have been saved.
func TestUnconfirmedDraftStaysFrozenWhenItsCheckIsRefused(t *testing.T) {
	m := baseModel()
	m.url = closedURL(t)
	m.input("chat")
	m = press(m, "maybe saved")
	m.frozen = true
	m, cmd := key(m, tea.KeyEnter, "")
	m = applyCommand(t, m, cmd)
	if !m.frozen {
		t.Fatal("a possibly delivered draft became editable")
	}
}

// UX01: a connection lost after the request was written stays unconfirmed.
func TestLostConnectionAfterSendStaysFrozen(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer server.Close()
	m := baseModel()
	m.url = server.URL
	m.input("chat")
	m = press(m, "sent then lost")
	m, cmd := key(m, tea.KeyEnter, "")
	m = applyCommand(t, m, cmd)
	if !m.frozen {
		t.Fatal("a send whose receipt was lost became editable")
	}
	if !strings.Contains(m.View().Content, "isn't sure this was saved") {
		t.Fatal("the frozen hint is not in plain language")
	}
}

// UX03: this client's own messages and the gateway's echoes of its saves are
// not unread.
func TestOwnMessagesAreNotUnread(t *testing.T) {
	m := baseModel()
	m.state.WorkspaceID, m.state.Nick = "w", "you"
	m.pane = 1
	state := m.state
	state.Messages = append(append([]domain.Message(nil), state.Messages...),
		domain.Message{ID: "own-echo", Author: "You", Text: "Saved decision: Ship canary first"},
		domain.Message{ID: "other", Author: "mira", Text: "Looks good"})
	next, _ := m.Update(stateMsg{state: state})
	m = next.(model)
	if m.unread != 1 || m.unreadItems[(domain.Message{ID: "own-echo", Author: "You"}).Key()] {
		t.Fatalf("unread = %d; own echo counted: %v", m.unread, m.unreadItems)
	}
	if !m.unreadItems[(domain.Message{ID: "other", Author: "mira"}).Key()] {
		t.Fatal("another person's message lost its unread cue")
	}
}

// UX06: a success message does not follow the user into an unrelated view
// and expires on its own.
func TestSuccessNoticeDoesNotGoStale(t *testing.T) {
	m := baseModel()
	m.overlay, m.overlayTarget = "export", "<target@spindle.local>"
	next, _ := m.Update(actionMsg{mode: "export", body: []byte(`{"path":"/tmp/x.md"}`)})
	m = next.(model)
	if !strings.Contains(m.statusNotice(), "Exported Markdown") {
		t.Fatal("export confirmation missing")
	}
	m, _ = key(m, tea.KeyEscape, "")
	m = press(m, "m")
	if strings.Contains(m.statusNotice(), "Exported Markdown") {
		t.Fatal("export confirmation stayed on screen in the attachments view")
	}

	m = baseModel()
	m.flash("Message delivered to the live room.")
	if !strings.Contains(m.statusNotice(), "delivered") {
		t.Fatal("fresh confirmation missing")
	}
	m.noticeAt = m.noticeAt.Add(-time.Minute)
	if strings.Contains(m.statusNotice(), "delivered") {
		t.Fatal("confirmation did not expire")
	}

	m = baseModel()
	m.notice = "Draft could not be saved on this device: disk full"
	m = press(m, "j")
	if !strings.Contains(m.statusNotice(), "disk full") {
		t.Fatal("an error was cleared by navigation")
	}
}

// UX06: Esc with nothing to clear says nothing; with something, it says what.
func TestEscReportsOnlyWhatItCleared(t *testing.T) {
	m := baseModel()
	m, _ = key(m, tea.KeyEscape, "")
	if m.notice != "" {
		t.Fatalf("Esc on a clean view said %q", m.notice)
	}
	m = press(m, " ")
	m, _ = key(m, tea.KeyEscape, "")
	if m.notice != "Selection cleared." {
		t.Fatalf("notice = %q", m.notice)
	}
}

// UX06: before any gateway has answered, nothing claims there is a past
// conversation or invites the user to start chatting.
func TestNeverReachedGatewayDoesNotClaimHistory(t *testing.T) {
	m := model{url: "http://127.0.0.1:7999", selected: map[string]bool{}, width: 120, height: 36, liveFollow: true}
	next, _ := m.Update(stateMsg{err: errors.New("connection refused")})
	view := next.(model).View().Content
	for _, wrong := range []string{"last confirmed conversation", "Press c to start the conversation"} {
		if strings.Contains(view, wrong) {
			t.Fatalf("view claims %q before any gateway answered", wrong)
		}
	}
	if !strings.Contains(view, "No workspace yet") {
		t.Fatal("header does not say there is no workspace yet")
	}
}

// UX02: `spindle demo --tui` and `spindle tui --url` for the same gateway
// share one draft file, including localhost versus 127.0.0.1.
func TestDemoAndAttachShareDrafts(t *testing.T) {
	isolateCache(t)
	demo := draftModel("http://127.0.0.1:7331", filepath.Join(t.TempDir(), "tui-drafts.json"))
	if err := demo.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	demo.input("chat")
	demo.buffer = "kept in demo"
	demo.keepDraft()
	if err := demo.draftWriter.save(1, demo.diskDrafts()); err != nil {
		t.Fatal(err)
	}
	attach := draftModel("http://localhost:7331/", "")
	attach.legacyDraftPath = ""
	if err := attach.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	if attach.drafts["chat"].buffer != "kept in demo" {
		t.Fatal("spindle tui did not find the draft kept in spindle demo --tui")
	}
}

// UX02: drafts saved before this change, in the demo data folder or under
// the old URL-keyed cache name, are moved to the shared file once.
func TestOlderDraftFilesAreMovedOnce(t *testing.T) {
	cache := isolateCache(t)
	legacy := filepath.Join(t.TempDir(), "tui-drafts.json")
	// A demo started with --addr 127.0.0.1:0 recorded a different port.
	if err := domain.SaveJSON(legacy, draftFile{Workspace: "w", Origin: "http://127.0.0.1:61231", Drafts: map[string]diskDraft{"chat": {Mode: "chat", Buffer: "from data folder", RequestID: domain.NewID()}}}); err != nil {
		t.Fatal(err)
	}
	demo := draftModel("http://127.0.0.1:7331", legacy)
	if err := demo.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	if demo.drafts["chat"].buffer != "from data folder" {
		t.Fatal("demo data-folder draft was not loaded")
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("the old data-folder file was left behind after moving")
	}
	if _, err := os.Stat(demo.draftWriter.path); err != nil {
		t.Fatalf("shared draft file not written: %v", err)
	}

	url := "http://127.0.0.1:8000"
	sum := sha256.Sum256([]byte(url + "\x00w"))
	old := filepath.Join(cache, "spindle", "terminal-drafts", hex.EncodeToString(sum[:16])+".json")
	if err := domain.SaveJSON(old, draftFile{Workspace: "w", Origin: url, Drafts: map[string]diskDraft{"chat": {Mode: "chat", Buffer: "from old cache", RequestID: domain.NewID()}}}); err != nil {
		t.Fatal(err)
	}
	attach := draftModel(url, "")
	attach.legacyDraftPath = ""
	if err := attach.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	if attach.drafts["chat"].buffer != "from old cache" {
		t.Fatal("old URL-keyed cache draft was not loaded")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) && old != attach.draftWriter.path {
		t.Fatal("the old cache file was left behind after moving")
	}
}

func TestCanonicalOriginTreatsLoopbackNamesAlike(t *testing.T) {
	same := []string{"http://127.0.0.1:7331", "http://localhost:7331/", "http://LOCALHOST:7331", "http://[::1]:7331"}
	for _, u := range same {
		if canonicalOrigin(u) != canonicalOrigin(same[0]) {
			t.Fatalf("%s differs from %s", u, same[0])
		}
	}
	for _, u := range []string{"http://127.0.0.1:7332", "https://127.0.0.1:7331", "http://example.com:7331"} {
		if canonicalOrigin(u) == canonicalOrigin(same[0]) {
			t.Fatalf("%s treated as the same gateway", u)
		}
	}
	if canonicalOrigin("https://example.com") != canonicalOrigin("https://example.com:443/") {
		t.Fatal("default port not normalised")
	}
}

func draftModel(url, legacy string) model {
	m := model{url: url, selected: map[string]bool{}, width: 120, height: 36, liveFollow: true, legacyDraftPath: legacy}
	m.state.WorkspaceID = "w"
	return m
}

func isolateCache(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "xdg-cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "local"))
	dir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" && !strings.HasPrefix(dir, home) {
		t.Fatalf("cache dir %s is not isolated", dir)
	}
	return dir
}

func closedURL(t *testing.T) string {
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	return url
}

func isAction(cmd tea.Cmd) bool {
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		_, ok := msg.(actionMsg)
		return ok
	case <-time.After(2 * time.Second):
		return false
	}
}

// applyCommand runs cmd and feeds every message it yields back to the model.
func applyCommand(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		c := pending[0]
		pending = pending[1:]
		if c == nil {
			continue
		}
		msg := c()
		if batch, ok := msg.(tea.BatchMsg); ok {
			pending = append(pending, batch...)
			continue
		}
		next, more := m.Update(msg)
		m = next.(model)
		if _, ok := msg.(actionMsg); ok {
			return m
		}
		pending = append(pending, more)
	}
	return m
}
