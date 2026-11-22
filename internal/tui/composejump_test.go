package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
)

// jumpModel has 15 two-line messages, enough to need scrolling at 80x24 and
// 120x36, with live-follow on and the cursor on the newest message.
func jumpModel(width, height int) model {
	m := baseModel()
	m.width, m.height = width, height
	m.state.Messages = nil
	for i := 1; i <= 15; i++ {
		m.state.Messages = append(m.state.Messages, domain.Message{
			ID:     fmt.Sprintf("m%02d", i),
			Author: "dev",
			Time:   time.Date(2026, 11, 22, 10, i, 0, 0, time.UTC),
			Text:   fmt.Sprintf("message %02d first line\nmessage %02d last line", i, i),
		})
	}
	m.liveFollow = true
	m.cursor = len(m.state.Messages) - 1
	return m
}

func scrollUp(m model, pages int) model {
	for i := 0; i < pages; i++ {
		nm, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyPgUp}))
		m = nm.(model)
	}
	return m
}

func lastMessageShown(t *testing.T, m model, label string) {
	t.Helper()
	v := viewText(m)
	for _, want := range []string{"message 15 first line", "message 15 last line"} {
		if !strings.Contains(v, want) {
			t.Errorf("%s: %q not visible above the editor:\n%s", label, want, v)
		}
	}
}

func TestComposeJumpShowsLatestMessageAndKeepsSelection(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		label := fmt.Sprintf("%dx%d", size[0], size[1])
		m := jumpModel(size[0], size[1])
		m.unread = 3
		m.unreadItems = map[string]bool{m.state.Messages[14].Key(): true}
		m = scrollUp(m, 2)
		if m.liveFollow {
			t.Fatalf("%s: setup: still following after PgUp", label)
		}
		m = press(m, " ")
		if len(m.selected) != 1 {
			t.Fatalf("%s: setup: selected = %v", label, m.selected)
		}
		var key string
		for k := range m.selected {
			key = k
		}
		m.unread = 3 // messages arrived while scrolled up
		m.unreadItems = map[string]bool{m.state.Messages[14].Key(): true}

		m = press(m, "c")
		if m.mode != "chat" {
			t.Fatalf("%s: mode = %q, want chat", label, m.mode)
		}
		lastMessageShown(t, m, label)
		if !m.liveFollow || m.liveOffset != 0 || m.cursor != 14 {
			t.Errorf("%s: liveFollow=%v liveOffset=%d cursor=%d, want true 0 14", label, m.liveFollow, m.liveOffset, m.cursor)
		}
		if !m.selected[key] || len(m.selectedContext) != 1 {
			t.Errorf("%s: selection lost: selected=%v context=%d", label, m.selected, len(m.selectedContext))
		}
		if m.unread != 0 || len(m.unreadItems) != 0 {
			t.Errorf("%s: unread=%d items=%v, want cleared", label, m.unread, m.unreadItems)
		}
		if v := viewText(m); strings.Contains(v, "[new]") {
			t.Errorf("%s: [new] cue still shown", label)
		}
	}
}

func TestComposeJumpKeepsSelectionCueOnScreen(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		label := fmt.Sprintf("%dx%d", size[0], size[1])
		m := jumpModel(size[0], size[1])
		m = press(m, " ") // select message 15, the cursor starts there
		m = scrollUp(m, 2)
		m = press(m, "c")
		lastMessageShown(t, m, label)
		v := viewText(m)
		// The TUI shows local time; build the cue from the message itself so
		// the test passes in every timezone (CI runs in UTC).
		want := "[x] dev  " + m.state.Messages[len(m.state.Messages)-1].Time.Local().Format("15:04")
		if !strings.Contains(v, want) {
			t.Errorf("%s: [x] cue for selected message 15 not shown:\n%s", label, v)
		}
	}
}

func TestComposeJumpOnRestoredChatDraft(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		label := fmt.Sprintf("%dx%d", size[0], size[1])
		m := jumpModel(size[0], size[1])
		m = typeText(press(m, "c"), "hello")
		m, _ = key(m, tea.KeyEscape, "")
		if m.mode != "" || m.drafts["chat"].buffer != "hello" {
			t.Fatalf("%s: setup: mode=%q drafts=%v", label, m.mode, m.drafts)
		}
		lastMessageShown(t, m, label+" after Esc")
		m = scrollUp(m, 2)
		m.unread = 2
		m = press(m, "c")
		if m.buffer != "hello" {
			t.Fatalf("%s: draft not restored: %q", label, m.buffer)
		}
		lastMessageShown(t, m, label+" restored")
		if !m.liveFollow || m.liveOffset != 0 || m.unread != 0 {
			t.Errorf("%s: liveFollow=%v liveOffset=%d unread=%d", label, m.liveFollow, m.liveOffset, m.unread)
		}
	}
}

func TestComposeJumpDoesNotChangeOtherEditors(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := jumpModel(80, 24)
	m = scrollUp(m, 2)
	m = press(m, " ")
	offset, follow, cursor := m.liveOffset, m.liveFollow, m.cursor
	m = press(m, "r")
	if m.mode != "title" {
		t.Fatalf("mode = %q, want title", m.mode)
	}
	if m.liveOffset != offset || m.liveFollow != follow || m.cursor != cursor {
		t.Errorf("r changed live scrolling: offset %d->%d cursor %d->%d follow %v", offset, m.liveOffset, cursor, m.cursor, m.liveFollow)
	}
}

func TestComposeJumpColourLeavesNoEscapeResidue(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := jumpModel(80, 24)
	m.selected = map[string]bool{m.state.Messages[13].Key(): true}
	m = scrollUp(m, 2)
	m = press(m, "c")
	// Review fix: prove colour is actually on, or this test checks nothing.
	if !strings.Contains(m.View().Content, "\x1b[") {
		t.Fatal("colour is off in this test; the residue check would prove nothing")
	}
	v := viewText(m)
	for _, bad := range []string{"38;2", "[1;", "\x1b"} {
		if strings.Contains(v, bad) {
			t.Errorf("escape residue %q in stripped view", bad)
		}
	}
	lastMessageShown(t, m, "colour 80x24")
}
