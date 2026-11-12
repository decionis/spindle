package tui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/workspace"
)

func key(m model, code rune, text string) (model, tea.Cmd) {
	next, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: code, Text: text}))
	return next.(model), cmd
}
func press(m model, text string) model { next, _ := key(m, []rune(text)[0], text); return next }
func baseModel() model {
	return model{client: http.DefaultClient, width: 120, height: 36, selected: map[string]bool{}, state: workspace.Snapshot{
		Messages: []domain.Message{{ID: "source-one", Author: "dev", Text: "Keep the same retry key."}},
		Threads: []domain.Thread{
			{Root: domain.Article{ID: "<newer@spindle.local>", Subject: "Newer decision", Body: "Different topic"}},
			{Root: domain.Article{ID: "<target@spindle.local>", Subject: "Target decision", Body: "Original context"}, Replies: []domain.Article{{Body: "needle-in-reply"}}},
		},
	}}
}

func TestFilteredReplyKeepsTargetAcrossRefresh(t *testing.T) {
	var received map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&received)
		rw.Header().Set("Content-Type", "application/json")
		rw.Write([]byte(`{}`))
	}))
	defer server.Close()
	m := baseModel()
	m.url = server.URL
	m = press(m, "/")
	m = press(m, "needle-in-reply")
	m, _ = key(m, tea.KeyEnter, "")
	if m.active() == nil || m.active().Root.ID != "<target@spindle.local>" || !strings.Contains(m.memory(60, 24), "Target decision") {
		t.Fatal("search display and active thread disagree")
	}
	m = press(m, "a")
	m = press(m, "Keep this reply attached.")
	updated := m.state
	updated.Threads = append([]domain.Thread{{Root: domain.Article{ID: "<arrived@spindle.local>", Subject: "needle-in-reply new arrival"}}}, updated.Threads...)
	next, _ := m.Update(stateMsg{state: updated})
	m = next.(model)
	m, cmd := key(m, tea.KeyEnter, "")
	if cmd == nil {
		t.Fatal("reply command missing")
	}
	m.Update(cmd())
	if received["thread_id"] != "<target@spindle.local>" {
		t.Fatalf("reply went to %q", received["thread_id"])
	}
}

func TestDraftCancelResumeAndFailedRetryKeepIdentity(t *testing.T) {
	m := baseModel()
	m = press(m, "c")
	m = press(m, "återförsök 🌱")
	id := m.requestID
	m, _ = key(m, tea.KeyEscape, "")
	m = press(m, "c")
	if m.buffer != "återförsök 🌱" || m.requestID != id {
		t.Fatal("Esc lost draft or retry identity")
	}
	next, _ := m.Update(actionMsg{mode: "chat", err: errors.New("offline")})
	m = next.(model)
	if m.buffer != "återförsök 🌱" || m.requestID != id {
		t.Fatal("failed send lost draft")
	}
	m, _ = key(m, tea.KeyEscape, "")
	m, _ = key(m, tea.KeyTab, "")
	m = press(m, "h")
	next, _ = m.Update(actionMsg{mode: "handoff", body: []byte(`{"id":"ticket-id","thread_id":"<newer@spindle.local>"}`)})
	m = next.(model)
	m, _ = key(m, tea.KeyEscape, "") // Return from the phone-link view.
	m = press(m, "c")
	if m.buffer != "återförsök 🌱" {
		t.Fatal("handoff erased unrelated chat draft")
	}
}

func TestDecisionDraftKeepsSourcesAndQueuedIsNotSaved(t *testing.T) {
	m := baseModel()
	m.selected["source-one"] = true
	m = press(m, "r")
	id := m.requestID
	m = press(m, "Keep retries safe")
	m, _ = key(m, tea.KeyEnter, "")
	m = press(m, "Reuse the key after every timeout.")
	m, _ = key(m, tea.KeyEscape, "")
	m.selected = map[string]bool{}
	m = press(m, "r")
	if m.mode != "summary" || m.title != "Keep retries safe" || m.requestID != id || len(m.sourceIDs) != 1 {
		t.Fatal("decision draft changed after closing")
	}
	next, _ := m.Update(actionMsg{mode: "resurrect", body: []byte(`{"id":"<queued@test>","state":"queued"}`)})
	m = next.(model)
	if !strings.Contains(m.notice, "Queued") || strings.Contains(m.notice, "saved") {
		t.Fatalf("misleading queued state: %s", m.notice)
	}
}

func TestNoSearchMatchCannotReplyOrHandoff(t *testing.T) {
	m := baseModel()
	m.filter = "no such decision"
	if m.active() != nil {
		t.Fatal("search retained a hidden active decision")
	}
	m = press(m, "a")
	if m.mode != "" {
		t.Fatal("reply opened for a hidden decision")
	}
	_, cmd := key(m, 'h', "h")
	if cmd != nil {
		t.Fatal("handoff targeted a hidden decision")
	}
}

func TestTerminalFitsSupportedSizes(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {120, 36}} {
		m := baseModel()
		m.width, m.height = size.w, size.h
		for _, pane := range []int{0, 1} {
			m.pane = pane
			view := m.View().Content
			if lipgloss.Width(view) > size.w || lipgloss.Height(view) > size.h {
				t.Fatalf("%dx%d view overflowed: %dx%d", size.w, size.h, lipgloss.Width(view), lipgloss.Height(view))
			}
		}
		m.input("chat")
		m.buffer = strings.Repeat("å界", 1000)
		view := m.View().Content
		if lipgloss.Width(view) > size.w || lipgloss.Height(view) > size.h {
			t.Fatalf("%dx%d draft overflowed: %dx%d", size.w, size.h, lipgloss.Width(view), lipgloss.Height(view))
		}
	}
}

func TestSavedDecisionBecomesActiveAfterRefresh(t *testing.T) {
	m := baseModel()
	m.filter = "needle-in-reply"
	next, _ := m.Update(actionMsg{mode: "resurrect", body: []byte(`{"id":"<created@spindle.local>"}`)})
	m = next.(model)
	updated := m.state
	updated.Threads = append([]domain.Thread{{Root: domain.Article{ID: "<created@spindle.local>", Subject: "Just saved"}}}, updated.Threads...)
	next, _ = m.Update(stateMsg{state: updated})
	m = next.(model)
	if m.active() == nil || m.active().Root.ID != "<created@spindle.local>" || m.filter != "" || m.pane != 1 {
		t.Fatal("saving retained a previously active or filtered decision")
	}
}
