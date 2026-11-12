package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"spindle.local/spindle/internal/domain"
)

func testMediaRef() domain.MediaRef {
	return domain.MediaRef{AssetID: "image-test", Hash: strings.Repeat("a", 64), MIMEType: "image/png", Bytes: 100, Width: 20, Height: 10, Filename: "diagram.png", AltText: "A deployment diagram", AuthorID: "owner:test", Scope: "private", Locator: "spindle://test/image-test"}
}

func TestTerminalSourceSelectionAndUnreadAreNetworkScoped(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := baseModel()
	a := m.state.Messages[0].WithIdentity("east")
	b := a.WithIdentity("west")
	m.state.Messages = []domain.Message{a, b}
	m.cursor = 0
	m = press(m, " ")
	m.cursor = 1
	m = press(m, " ")
	m.input("title")
	if len(m.sourceIDs) != 2 || !m.sourceEvents || m.sourceIDs[0] == m.sourceIDs[1] {
		t.Fatal("same raw msgid on two networks collapsed in the draft")
	}
	m.mode = ""
	m.pane = 1
	snapshot := m.state
	newMessage := a.WithIdentity("third-network")
	newMessage.Author = strings.Repeat("n", 80)
	snapshot.Messages = append(append([]domain.Message(nil), snapshot.Messages...), newMessage)
	m.applyState(stateMsg{state: snapshot})
	if m.unread != 1 || !m.unreadItems[newMessage.Key()] {
		t.Fatal("cross-network message was not unread")
	}
	rows, _ := m.messageRows(28, m.state.Messages, false)
	if !strings.Contains(strings.Join(rows, "\n"), "[new]") {
		t.Fatal("a narrow NO_COLOR pane lost the per-item unread cue")
	}
}

func TestLegacySavedMarkerSurvivesMigrationWithoutCollapsingNetworks(t *testing.T) {
	m := baseModel()
	a := m.state.Messages[0].WithIdentity("east")
	m.state.Messages = []domain.Message{a}
	m.state.Threads = []domain.Thread{{Root: domain.Article{SourceIDs: []string{a.ID}}}}
	if !m.remembered()[a.Key()] {
		t.Fatal("a migrated source lost its legacy saved marker")
	}
	m.state.Messages = append(m.state.Messages, a.WithIdentity("west"))
	if len(m.remembered()) != 0 {
		t.Fatal("ambiguous legacy ID marked multiple networks as saved")
	}
	m.state.Threads[0].Root.Sources = []domain.Message{a}
	if got := m.remembered(); len(got) != 1 || !got[a.Key()] {
		t.Fatal("structured provenance did not select the exact source network")
	}
	m.state.Threads[0].MissingRoot = true
	if len(m.remembered()) != 0 {
		t.Fatal("missing original implied saved source provenance")
	}
}

func TestAttachmentAndIdentityModeSurviveTerminalDraftRestart(t *testing.T) {
	m := baseModel()
	m.url = "http://localhost:7331"
	m.state.WorkspaceID = "media-drafts"
	m.state.Messages[0] = m.state.Messages[0].WithIdentity("stable-network")
	m.draftPath = filepath.Join(t.TempDir(), "drafts.json")
	if err := m.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	m = press(m, " ")
	m.input("title")
	m.attachments = []domain.MediaRef{testMediaRef()}
	m.buffer = "A draft with an image"
	m.keepDraft()
	if err := m.draftWriter.save(1, m.diskDrafts()); err != nil {
		t.Fatal(err)
	}
	n := baseModel()
	n.url = m.url
	n.state.WorkspaceID = m.state.WorkspaceID
	n.draftPath = m.draftPath
	if err := n.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	n.input("title")
	if !n.sourceEvents || len(n.sourceIDs) != 1 || len(n.attachments) != 1 || n.attachments[0] != testMediaRef() {
		t.Fatal("restart lost attachment or source identity")
	}
	if !strings.Contains(n.View().Content, "1 image(s) attached") {
		t.Fatal("restored attachment is invisible")
	}
}

func TestPreviewIsExplicitAndResizeCancelsHTTPAndStaleOutput(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLORTERM", "truecolor")
	var calls atomic.Int32
	started, stopped := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("mode") != "ascii" || r.URL.Query().Get("article") != "<newer@spindle.local>" {
			t.Error("preview changed mode or article scope")
		}
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client = server.URL, server.Client()
	m.state.Threads[0].Root.Attachments = []domain.MediaRef{testMediaRef()}
	m, command := key(m, 'm', "m")
	if command != nil || calls.Load() != 0 || m.overlay != "media" {
		t.Fatal("attachment card fetched without a preview request")
	}
	m, command = key(m, tea.KeyEnter, "")
	if command == nil || !m.mediaLoading {
		t.Fatal("preview did not enter its loading state")
	}
	result := make(chan tea.Msg, 1)
	go func() { result <- command() }()
	<-started
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(model)
	<-stopped
	next, _ = m.Update(<-result)
	m = next.(model)
	if m.mediaLoading || m.mediaText != "" {
		t.Fatal("stale preview replaced the resized view")
	}
	if view := m.View().Content; lipgloss.Width(view) != 80 || lipgloss.Height(view) != 24 {
		t.Fatal("media overlay escaped the terminal viewport")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if m.overlay != "" {
		t.Fatal("preview did not restore thread navigation")
	}
}

func TestTerminalRejectsControlsEvenFromPreviewService(t *testing.T) {
	for _, text := range []string{"\x1b]52;c;clipboard\a", "\x1b[2J", "\x1b]0;title\a", "\x1b[38;2;999;0;0m▀", "\x1b_Gpayload\x1b\\", "\x07"} {
		if safePreview(text, "truecolor", 80, 24) {
			t.Fatalf("unsafe control output accepted: %q", text)
		}
	}
	if !safePreview("\x1b[38;2;12;34;56m\x1b[48;2;0;0;0m▀\x1b[0m\n", "truecolor", 80, 24) {
		t.Fatal("valid pixel output rejected")
	}
	if safePreview("123456789", "ascii", 8, 24) || safePreview("1\n2\n", "ascii", 80, 1) {
		t.Fatal("oversized output accepted")
	}
}

func TestTerminalAttachmentSubmissionKeepsReferencesInRequest(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client = server.URL, server.Client()
	m.input("reply")
	m.buffer = "This reply has an image."
	m.attachments = []domain.MediaRef{testMediaRef()}
	_, command := m.submitInput()
	command()
	ids, ok := body["attachment_ids"].([]any)
	if !ok || len(ids) != 1 || ids[0] != testMediaRef().AssetID || body["thread_id"] != "<newer@spindle.local>" {
		t.Fatal("reply lost its attachment or parent")
	}
}
