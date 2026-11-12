package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"spindle.local/spindle/internal/domain"
)

func TestUnreadableDraftStoragePreventsSubmission(t *testing.T) {
	m := baseModel()
	m.state.WorkspaceID = "test"
	m.draftPath = t.TempDir() // A directory cannot store the private draft document.
	if err := m.loadDraftFile(); err == nil {
		t.Fatal("invalid draft storage was accepted")
	}
	m.input("chat")
	m.buffer, m.busy, m.frozen = "Retain this draft", true, true
	sent := false
	cmd := m.persistDraftCommand(func() tea.Msg { sent = true; return actionMsg{} })
	result := cmd().(actionMsg)
	if sent || result.err == nil || !result.ambiguous {
		t.Fatal("unpersisted request was sent or its immutable retry state was lost")
	}
}

func TestTruncatedSuccessKeepsDraftAndRetryIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":`))
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client = server.URL, server.Client()
	m.input("chat")
	m.buffer, m.busy = "Do not lose this draft", true
	id := m.requestID
	result := m.post("/api/messages", map[string]string{"text": m.buffer}, "chat")().(actionMsg)
	if result.err == nil || !result.ambiguous {
		t.Fatal("truncated acknowledgement was treated as success")
	}
	next, _ := m.Update(result)
	m = next.(model)
	if m.buffer != "Do not lose this draft" || m.requestID != id || !m.frozen {
		t.Fatal("ambiguous acknowledgement discarded the retry draft")
	}
}

func TestDraftRestartScopeRevisionAndImmutableRetry(t *testing.T) {
	m := baseModel()
	m.state.WorkspaceID = "test"
	m.url = "http://127.0.0.1:7331"
	m.draftPath = filepath.Join(t.TempDir(), "drafts.json")
	if err := m.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	m.input("chat")
	m.buffer = "c r a h / are text 🌱"
	m.frozen = true
	cmd := m.persistDraftCommand(nil)
	if saved := cmd().(draftSaved); saved.err != nil {
		t.Fatal(saved.err)
	}
	id := m.requestID
	value := m.diskDrafts()
	// A delayed earlier command must not replace a newer revision.
	if err := m.draftWriter.save(10, value); err != nil {
		t.Fatal(err)
	}
	if err := m.draftWriter.save(9, draftFile{Workspace: "wrong"}); err != nil {
		t.Fatal(err)
	}
	n := baseModel()
	n.state.WorkspaceID = m.state.WorkspaceID
	n.url = m.url
	n.draftPath = m.draftPath
	if err := n.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	n.input("chat")
	if n.buffer != m.buffer || n.requestID != id || !n.frozen {
		t.Fatal("draft or retry identity lost after restart")
	}
	n = press(n, "accidental edit")
	if n.buffer != m.buffer {
		t.Fatal("ambiguous submitted payload changed")
	}
	n, _ = key(n, tea.KeyEscape, "")
	n.input("chat")
	if n.requestID != id {
		t.Fatal("Esc replaced retry identity")
	}
	wrong := baseModel()
	wrong.state.WorkspaceID = "different"
	wrong.url = m.url
	wrong.draftPath = m.draftPath
	if err := wrong.loadDraftFile(); err == nil {
		t.Fatal("draft leaked into another workspace")
	}
	info, _ := os.Stat(m.draftPath)
	if info.Mode().Perm() != 0600 {
		t.Fatal("draft file is not private")
	}
}
func TestASCIIAndNoColorHaveTextFocusCues(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("SPINDLE_ASCII", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m := baseModel()
		m.width, m.height = size[0], size[1]
		m.notice = strings.Repeat("A long recovery notice ", 50)
		text := m.View().Content
		focus := "[LIVE]"
		if m.wide() {
			focus = "> #build-room"
		}
		if strings.ContainsAny(text, "\x1b╭╮╰╯█") || !strings.Contains(text, focus) {
			t.Fatalf("ASCII/no-color focus contract not met at %dx%d; wanted %q:\n%s", size[0], size[1], focus, text)
		}
		if lipgloss.Width(text) > size[0] || lipgloss.Height(text) > size[1] {
			t.Fatal("long notice overflowed supported viewport")
		}
	}
}
func TestLiveFocusAndUnreadRemainStableAcrossIncomingMessages(t *testing.T) {
	m := baseModel()
	m.cursor = 0
	m.pane = 1
	update := m.state
	update.Messages = append([]domain.Message{{ID: "arrived", Text: "New"}}, m.state.Messages...)
	next, _ := m.Update(stateMsg{state: update})
	m = next.(model)
	if m.cursor != 1 || m.unread != 1 {
		t.Fatal("incoming message moved source focus or lost unread cue")
	}
	m, _ = key(m, tea.KeyTab, "")
	if m.unread != 1 {
		t.Fatal("switching to an older message silently cleared unread")
	}
	m, _ = key(m, tea.KeyEnd, "")
	if m.unread != 0 {
		t.Fatal("reaching the latest message did not clear unread")
	}
}

func TestConfirmedDecisionAcceptsImmediateReplyAndBusyNavigation(t *testing.T) {
	m := baseModel()
	m.busy = true
	m.mode = "summary"
	m, _ = key(m, tea.KeyTab, "")
	if m.pane != 1 {
		t.Fatal("network wait blocked view navigation")
	}
	next, _ := m.Update(actionMsg{mode: "resurrect", body: []byte(`{"id":"<immediate@test>","subject":"Confirmed new decision"}`)})
	m = next.(model)
	m = press(m, "a")
	if m.replyTarget != "<immediate@test>" {
		t.Fatal("immediate reply targeted a stale decision")
	}
	stale := baseModel().state
	next, _ = m.Update(stateMsg{state: stale})
	m = next.(model)
	if m.active() == nil || m.active().Root.ID != "<immediate@test>" {
		t.Fatal("older in-flight snapshot hid the confirmed decision")
	}
}
