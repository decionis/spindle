package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
)

func modified(m model, code rune, mod tea.KeyMod) model {
	next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: code, Mod: mod}))
	return next.(model)
}

func TestEditorMovesAndDeletesWholeGraphemes(t *testing.T) {
	m := baseModel()
	m.input("chat")
	m = press(m, "a界e\u0301👩‍💻z")
	m, _ = key(m, tea.KeyLeft, "") // Before z.
	m, _ = key(m, tea.KeyLeft, "") // Before the joined emoji.
	m, _ = key(m, tea.KeyBackspace, "")
	if m.buffer != "a界👩‍💻z" {
		t.Fatalf("backspace split a combining character: %q", m.buffer)
	}
	m, _ = key(m, tea.KeyDelete, "")
	if m.buffer != "a界z" {
		t.Fatalf("delete split a joined emoji: %q", m.buffer)
	}
	m, _ = key(m, tea.KeyHome, "")
	m = press(m, "crha/ ")
	m, _ = key(m, tea.KeyEnd, "")
	m = modified(m, 'j', tea.ModCtrl)
	m = press(m, "e\u0301👩‍💻")
	m, _ = key(m, tea.KeyLeft, "")
	m, _ = key(m, tea.KeyUp, "")
	m, _ = key(m, tea.KeyDown, "")
	m = press(m, "!")
	if m.buffer != "crha/ a界z\ne\u0301!👩‍💻" {
		t.Fatalf("vertical movement or ordinary typing changed the draft: %q", m.buffer)
	}
	m = modified(m, tea.KeyEnd, tea.ModCtrl)
	m = modified(m, tea.KeyEnter, tea.ModShift)
	m = press(m, "last line")
	if !strings.HasSuffix(m.buffer, "\nlast line") {
		t.Fatal("explicit Shift+Enter did not insert a newline")
	}
}

func TestDecisionFieldsValidateAndReturnToOriginPane(t *testing.T) {
	m := baseModel()
	m = press(m, " ")
	m.pane = 1
	m = press(m, "r")
	id := m.requestID
	if m.pane != 0 || len(m.sourceContext) != 1 {
		t.Fatal("opening the decision editor hid its selected context")
	}
	m, _ = key(m, tea.KeyTab, "")
	m = press(m, "The body can be written first.")
	m, command := key(m, tea.KeyEnter, "")
	if command != nil || m.busy || !strings.Contains(m.notice, "title") {
		t.Fatal("a decision without a title was submitted")
	}
	m = modified(m, tea.KeyTab, tea.ModShift)
	next, _ := m.Update(tea.PasteMsg{Content: "Keep\nthe original key"})
	m = next.(model)
	if m.buffer != "Keep the original key" {
		t.Fatalf("title paste retained a newline: %q", m.buffer)
	}
	m, _ = key(m, tea.KeyTab, "")
	if m.buffer != "The body can be written first." || m.title != "Keep the original key" {
		t.Fatal("Tab lost the other decision field")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if m.pane != 1 {
		t.Fatal("closing the editor lost its originating pane")
	}
	m = press(m, "r")
	if m.requestID != id || m.mode != "summary" || m.buffer != "The body can be written first." {
		t.Fatal("reopening the editor lost its draft or retry identity")
	}
}

func TestMultilineChatRetriesConfirmedPrefixWithoutDuplicateDelivery(t *testing.T) {
	var mu sync.Mutex
	requests := []map[string]string{}
	receipts := map[string]domain.Message{}
	failSecond := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var request map[string]string
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		requests = append(requests, request)
		w.Header().Set("Content-Type", "application/json")
		if request["text"] == "second" && failSecond {
			failSecond = false
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"room offline"}`))
			return
		}
		id := request["request_id"]
		if _, exists := receipts[id]; !exists {
			receipts[id] = domain.Message{ID: "server-" + id, Text: request["text"], RequestID: id}
		}
		_ = json.NewEncoder(w).Encode(receipts[id])
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client = server.URL, server.Client()
	m.input("chat")
	next, _ := m.Update(tea.PasteMsg{Content: "first\n\nsecond"})
	m = next.(model)
	id := m.requestID
	m, cmd := key(m, tea.KeyEnter, "")
	if !m.busy || !strings.Contains(m.View().Content, "first") {
		t.Fatal("pending multiline send hid the draft")
	}
	next, _ = m.Update(cmd())
	m = next.(model)
	if m.busy || !m.frozen || m.buffer != "first\n\nsecond" || m.requestID != id {
		t.Fatal("partial send lost the unchanged full draft")
	}
	m = press(m, "an accidental edit")
	if m.buffer != "first\n\nsecond" {
		t.Fatal("the acknowledged prefix was editable before retry")
	}
	m, cmd = key(m, tea.KeyEnter, "")
	next, _ = m.Update(cmd())
	m = next.(model)
	mu.Lock()
	defer mu.Unlock()
	if len(receipts) != 2 || len(requests) != 4 {
		t.Fatalf("wrong delivery count: %d receipts from %d requests", len(receipts), len(requests))
	}
	if requests[0]["request_id"] != requests[2]["request_id"] || requests[1]["request_id"] != requests[3]["request_id"] || requests[0]["request_id"] == requests[1]["request_id"] {
		t.Fatal("multiline retry changed or reused a line identity")
	}
	if m.mode != "" || !m.liveFollow || m.state.Messages[len(m.state.Messages)-1].Text != "second" {
		t.Fatal("confirmed multiline chat did not return to the latest message")
	}
}

func TestChatValidationKeepsLongLineWithoutRequest(t *testing.T) {
	m := baseModel()
	m.input("chat")
	m = press(m, strings.Repeat("界", 121)) // 363 bytes, beyond the IRC line limit.
	m, cmd := key(m, tea.KeyEnter, "")
	if cmd != nil || m.busy || m.buffer == "" || !strings.Contains(m.notice, "line 1") {
		t.Fatal("an oversized IRC line was sent or its text was discarded")
	}
}
