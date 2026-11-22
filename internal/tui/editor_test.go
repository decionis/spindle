package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"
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

func editing(text string) model {
	m := baseModel()
	m.input("chat")
	m.buffer, m.inputCursor = text, len(text)
	return m
}

func onBoundary(text string, at int) bool {
	if at == 0 || at == len(text) {
		return true
	}
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		if _, end := g.Positions(); end == at {
			return true
		}
	}
	return false
}

func TestCtrlWDeletesPreviousWord(t *testing.T) {
	m := modified(editing("ship the canary"), 'w', tea.ModCtrl)
	if m.buffer != "ship the " || m.inputCursor != len("ship the ") {
		t.Fatalf("Ctrl+W left %q with cursor %d", m.buffer, m.inputCursor)
	}
	m = modified(m, 'w', tea.ModCtrl) // Trailing space goes with the word before it.
	if m.buffer != "ship " {
		t.Fatalf("second Ctrl+W left %q", m.buffer)
	}
}

func TestAltBackspaceDeletesPreviousWord(t *testing.T) {
	m := modified(editing("ship the canary"), tea.KeyBackspace, tea.ModAlt)
	if m.buffer != "ship the " {
		t.Fatalf("Alt+Backspace left %q", m.buffer)
	}
}

func TestCtrlUDeletesToStartOfLine(t *testing.T) {
	m := modified(editing("a\nbc"), 'u', tea.ModCtrl)
	if m.buffer != "a\n" || m.inputCursor != 2 {
		t.Fatalf("Ctrl+U left %q with cursor %d", m.buffer, m.inputCursor)
	}
	m.inputCursor = 1 // End of the first line: only that line's text goes.
	m = modified(m, 'u', tea.ModCtrl)
	if m.buffer != "\n" || m.inputCursor != 0 {
		t.Fatalf("Ctrl+U on the first line left %q with cursor %d", m.buffer, m.inputCursor)
	}
}

func TestCtrlAAndCtrlEMoveWithinTheLine(t *testing.T) {
	m := editing("first\nsecond")
	m.inputCursor = len("first\nsec")
	m = modified(m, 'a', tea.ModCtrl)
	if m.inputCursor != len("first\n") {
		t.Fatalf("Ctrl+A moved to %d", m.inputCursor)
	}
	m = modified(m, 'e', tea.ModCtrl)
	if m.inputCursor != len(m.buffer) {
		t.Fatalf("Ctrl+E on the last line moved to %d", m.inputCursor)
	}
	m.inputCursor = 2
	m = modified(m, 'e', tea.ModCtrl)
	if m.inputCursor != len("first") {
		t.Fatalf("Ctrl+E on the first line moved to %d", m.inputCursor)
	}
	m = modified(m, 'a', tea.ModCtrl)
	if m.inputCursor != 0 || m.buffer != "first\nsecond" {
		t.Fatalf("Ctrl+A moved to %d or changed %q", m.inputCursor, m.buffer)
	}
}

func TestWordMovement(t *testing.T) {
	for _, mod := range []tea.KeyMod{tea.ModAlt, tea.ModCtrl} {
		m := editing("ship the canary")
		for _, want := range []int{9, 5, 0, 0} {
			m = modified(m, tea.KeyLeft, mod)
			if m.inputCursor != want {
				t.Fatalf("mod %v: word left went to %d, want %d", mod, m.inputCursor, want)
			}
		}
		for _, want := range []int{4, 8, 15, 15} {
			m = modified(m, tea.KeyRight, mod)
			if m.inputCursor != want {
				t.Fatalf("mod %v: word right went to %d, want %d", mod, m.inputCursor, want)
			}
		}
		if m.buffer != "ship the canary" {
			t.Fatalf("word movement changed the draft: %q", m.buffer)
		}
	}
}

func TestEditingKeysKeepGraphemeClustersWhole(t *testing.T) {
	const text = "cafe\u0301 👍🏽"
	thumb := strings.Index(text, "👍")
	cases := []struct {
		name   string
		code   rune
		mod    tea.KeyMod
		from   int
		buffer string
		cursor int
	}{
		{"Ctrl+W", 'w', tea.ModCtrl, len(text), "cafe\u0301 ", thumb},
		{"Alt+Backspace", tea.KeyBackspace, tea.ModAlt, len(text), "cafe\u0301 ", thumb},
		{"Ctrl+W after accent", 'w', tea.ModCtrl, thumb - 1, " 👍🏽", 0},
		{"Ctrl+U", 'u', tea.ModCtrl, len(text), "", 0},
		{"Ctrl+A", 'a', tea.ModCtrl, len(text), text, 0},
		{"Ctrl+E", 'e', tea.ModCtrl, 0, text, len(text)},
		{"Alt+Left", tea.KeyLeft, tea.ModAlt, len(text), text, thumb},
		{"Ctrl+Left", tea.KeyLeft, tea.ModCtrl, len(text), text, thumb},
		{"Alt+Right", tea.KeyRight, tea.ModAlt, 0, text, len("cafe\u0301")},
		{"Ctrl+Right", tea.KeyRight, tea.ModCtrl, thumb, text, len(text)},
	}
	for _, c := range cases {
		m := editing(text)
		m.inputCursor = c.from
		m = modified(m, c.code, c.mod)
		if m.buffer != c.buffer || m.inputCursor != c.cursor {
			t.Errorf("%s: got %q cursor %d, want %q cursor %d", c.name, m.buffer, m.inputCursor, c.buffer, c.cursor)
		}
		if !onBoundary(m.buffer, m.inputCursor) {
			t.Errorf("%s: cursor %d splits a grapheme cluster in %q", c.name, m.inputCursor, m.buffer)
		}
	}
}

func TestEditingKeysDoNotChangeFrozenDraft(t *testing.T) {
	keys := []struct {
		code rune
		mod  tea.KeyMod
	}{
		{'w', tea.ModCtrl}, {tea.KeyBackspace, tea.ModAlt}, {'u', tea.ModCtrl},
		{'a', tea.ModCtrl}, {'e', tea.ModCtrl},
		{tea.KeyLeft, tea.ModAlt}, {tea.KeyRight, tea.ModAlt},
		{tea.KeyLeft, tea.ModCtrl}, {tea.KeyRight, tea.ModCtrl},
	}
	for _, k := range keys {
		m := editing("ship the canary")
		m.frozen = true
		before := m.buffer
		m = modified(m, k.code, k.mod)
		if m.buffer != before || !m.frozen {
			t.Errorf("key %v+%c changed a frozen draft: %q frozen=%v", k.mod, k.code, m.buffer, m.frozen)
		}
	}
}

// Review fix for K1: readline's Alt+B / Alt+F, which iTerm2 and Terminal.app
// send for Option+Left / Option+Right, move one word like Alt+Left / Alt+Right.
func TestAltBAndAltFMoveOneWord(t *testing.T) {
	m := editing("ship the canary")
	next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'b', Mod: tea.ModAlt}))
	m = next.(model)
	if m.inputCursor != len("ship the ") {
		t.Fatalf("alt+b cursor = %d", m.inputCursor)
	}
	next, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: 'f', Mod: tea.ModAlt}))
	m = next.(model)
	if m.inputCursor != len("ship the canary") {
		t.Fatalf("alt+f cursor = %d", m.inputCursor)
	}
}
