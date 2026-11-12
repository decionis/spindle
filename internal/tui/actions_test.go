package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
)

func TestHandoffRequiresConfirmationAndPinsItsTarget(t *testing.T) {
	var received map[string]string
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_ = json.NewDecoder(r.Body).Decode(&received)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/handoff" {
			_ = json.NewEncoder(w).Encode(domain.Handoff{ID: "test-ticket", ThreadID: received["thread_id"]})
		} else {
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client, m.pane, m.threadCursor = server.URL, server.Client(), 1, 1
	m, cmd := key(m, 'h', "h")
	if cmd != nil || m.busy || m.overlay != "handoff" || requests != 0 {
		t.Fatal("opening handoff performed an external action")
	}
	if view := m.View().Content; !strings.Contains(view, "Target decision") || !strings.Contains(view, "Local phone simulator") || !strings.Contains(view, "Only this decision") {
		t.Fatal("handoff did not show its named destination and scope")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if requests != 0 || m.overlay != "" {
		t.Fatal("cancel created a handoff")
	}
	m = press(m, "h")
	state := m.state
	state.Threads = append([]domain.Thread{{Root: domain.Article{ID: "<arrived@test>", Subject: "Another decision"}}}, state.Threads...)
	next, _ := m.Update(stateMsg{state: state})
	m = next.(model)
	m, cmd = key(m, tea.KeyEnter, "")
	next, _ = m.Update(cmd())
	m = next.(model)
	if requests != 1 || received["thread_id"] != "<target@spindle.local>" || m.overlay != "handoff-link" {
		t.Fatal("confirmed handoff lost its pinned decision")
	}
	m.width, m.height = 80, 24
	m.linkURL = "https://phone.example/continue?token=" + strings.Repeat("a", 64) + "FULL-LINK-END"
	if view := m.View().Content; !strings.Contains(view, "FULL-LINK-END") || !strings.Contains(view, "https://phone.example") {
		t.Fatalf("the usable phone link was truncated:\n%s", view)
	}
	m, cmd = key(m, 'x', "x")
	next, _ = m.Update(cmd())
	m = next.(model)
	if requests != 2 || received["ticket_id"] != "test-ticket" || m.ticket != "" || !strings.Contains(m.View().Content, "HANDOFF ENDED") {
		t.Fatal("revocation did not show the handoff's ended state")
	}
}

func TestExportSavesPrivateMarkdownAndKeepsExistingFileOnFailure(t *testing.T) {
	want := "# A portable decision\n\nMessage-ID: <root@test>\n\nOriginal context and a reply.\n"
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") != "<root@test>" {
			t.Error("export changed the selected article identity")
		}
		if fail {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/markdown")
		_, _ = w.Write([]byte(want))
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client = server.URL, server.Client()
	m.draftWriter = &draftWriter{path: filepath.Join(t.TempDir(), "drafts.json")}
	result := m.exportThread("<root@test>")().(actionMsg)
	if result.err != nil {
		t.Fatal(result.err)
	}
	var exported struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(result.body, &exported); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exported.Path)
	if err != nil || string(data) != want {
		t.Fatalf("export content changed: %q, %v", data, err)
	}
	info, err := os.Stat(exported.Path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("the exported conversation is not private")
	}
	fail = true
	result = m.exportThread("<root@test>")().(actionMsg)
	if result.err == nil || !strings.Contains(result.err.Error(), "Enter retries") {
		t.Fatal("failed export has no recovery action")
	}
	data, err = os.ReadFile(exported.Path)
	if err != nil || string(data) != want {
		t.Fatal("failed export replaced a previously saved file")
	}
}

func TestIncompleteArchiveReceiptRetainsDraft(t *testing.T) {
	m := baseModel()
	m.selected["source-one"] = true
	m.input("title")
	m = press(m, "Keep the original key")
	m, _ = key(m, tea.KeyEnter, "")
	m = press(m, "Keep this text until the archive confirms it.")
	id := m.requestID
	next, _ := m.Update(actionMsg{mode: "resurrect", body: []byte(`{}`)})
	m = next.(model)
	if m.mode != "summary" || m.requestID != id || !m.frozen || !strings.Contains(m.buffer, "archive confirms") {
		t.Fatal("an incomplete receipt was treated as a saved decision")
	}
}

func TestIncompleteHandoffReceiptDoesNotInventAUsableLink(t *testing.T) {
	m := press(baseModel(), "h")
	next, _ := m.Update(actionMsg{mode: "handoff", body: []byte(`{}`)})
	m = next.(model)
	if m.ticket != "" || m.overlay != "handoff" || !strings.Contains(m.notice, "incomplete") {
		t.Fatal("an incomplete handoff receipt was shown as a usable phone link")
	}
}

func TestConfirmedReplySurvivesAnOlderSnapshot(t *testing.T) {
	m := baseModel()
	stale := m.state
	next, _ := m.Update(actionMsg{mode: "reply", body: []byte(`{"id":"<reply@test>","body":"Confirmed reply","references":["<newer@spindle.local>"]}`)})
	m = next.(model)
	next, _ = m.Update(stateMsg{state: stale})
	m = next.(model)
	if !snapshotHasArticle(m.state.Threads, "<reply@test>") || !strings.Contains(m.View().Content, "Confirmed reply") {
		t.Fatal("a snapshot from before the send hid the acknowledged reply")
	}
}

func TestRevocationFromAnotherClientKeepsAnOpenReplyDraft(t *testing.T) {
	m := baseModel()
	m.ticket = "ended-ticket"
	m.input("phone")
	m = press(m, "Keep this reply even if the handoff ends.")
	state := m.state
	state.Handoffs = []domain.Handoff{{ID: "ended-ticket", Status: "revoked"}}
	next, _ := m.Update(stateMsg{state: state})
	m = next.(model)
	m, cmd := key(m, tea.KeyEnter, "")
	if cmd != nil || m.busy || m.buffer != "Keep this reply even if the handoff ends." || !strings.Contains(m.notice, "handoff has ended") {
		t.Fatal("revocation lost the draft or allowed another send")
	}
}
