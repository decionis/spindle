package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestForgetNeedsConfirmationAndSaysWhatRemains(t *testing.T) {
	var path string
	var received map[string]string
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&received)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","remains_on_nntp":true,"notice":"Removed from this workspace. The NNTP server still has the decision and its replies."}`))
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client, m.pane, m.threadCursor = server.URL, server.Client(), 1, 1

	m, cmd := key(m, 'D', "D")
	if cmd != nil || m.busy || m.overlay != "forget" || requests != 0 {
		t.Fatal("pressing D removed something without asking")
	}
	view := m.View().Content
	for _, want := range []string{"REMOVE FROM THIS WORKSPACE", "Target decision", "STAYS on the NNTP server", "cannot be restored", "Esc keeps it"} {
		if !strings.Contains(view, want) {
			t.Fatalf("confirmation lacks %q:\n%s", want, view)
		}
	}
	m, _ = key(m, tea.KeyEscape, "")
	if requests != 0 || m.overlay != "" {
		t.Fatal("Esc removed the decision")
	}

	m = press(m, "D")
	m, cmd = key(m, tea.KeyEnter, "")
	next, _ := m.Update(cmd())
	m = next.(model)
	if requests != 1 || path != "/api/decisions/forget" || received["id"] != "<target@spindle.local>" {
		t.Fatalf("forget request wrong: %d %s %v", requests, path, received)
	}
	if m.overlay != "" || m.busy || !strings.Contains(m.notice, "NNTP server still has") {
		t.Fatalf("after forget: overlay=%q busy=%v notice=%q", m.overlay, m.busy, m.notice)
	}
	if help := press(m, "?").View().Content; !strings.Contains(help, "Remove a decision from this workspace") {
		t.Fatal("help does not list D")
	}
}
