package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/workspace"
)

func TestSourcePreviewSurvivesEvictionAndDraftRestart(t *testing.T) {
	m := baseModel()
	m.state.WorkspaceID, m.url = "design-test", "http://localhost:7331"
	m.draftPath = filepath.Join(t.TempDir(), "drafts.json")
	if err := m.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	m = press(m, " ")
	state := m.state
	state.Messages = nil
	next, _ := m.Update(stateMsg{state: state})
	m = next.(model)
	m.pane = 1
	m = press(m, "r")
	m = press(m, "Retain the original sources")
	m, _ = key(m, tea.KeyTab, "")
	m = press(m, "Context outlives the live window.")
	m, _ = key(m, tea.KeyTab, "") // Persist while editing the title, with a body already written.
	cmd := m.persistDraftCommand(nil)
	if result := cmd().(draftSaved); result.err != nil {
		t.Fatal(result.err)
	}
	n := baseModel()
	n.state = state
	n.url, n.draftPath = m.url, m.draftPath
	if err := n.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	n = press(n, "r")
	if len(n.sourceContext) != 1 || n.sourceContext[0].Text != "Keep the same retry key." || n.summary != "Context outlives the live window." {
		t.Fatal("restart lost the source snapshot or the other decision field")
	}
	for _, width := range []int{80, 120} {
		n.width, n.height = width, 24
		view := n.View().Content
		if !strings.Contains(view, "SELECTED CONTEXT") || !strings.Contains(view, "Keep the same retry key.") || !strings.Contains(view, "Retain the original sources") {
			t.Fatalf("source or draft hidden at width %d:\n%s", width, view)
		}
	}
}

func TestDraftAndActionsFitEverySupportedLayout(t *testing.T) {
	for _, plain := range []bool{false, true} {
		color, ascii := "", ""
		if plain {
			color, ascii = "1", "1"
		}
		t.Setenv("NO_COLOR", color)
		t.Setenv("SPINDLE_ASCII", ascii)
		for _, size := range [][2]int{{80, 24}, {110, 24}, {120, 36}} {
			for _, mode := range []string{"chat", "title", "summary", "reply", "phone", "search"} {
				for _, pending := range []bool{false, true} {
					m := baseModel()
					m.width, m.height = size[0], size[1]
					m.selected["source-one"] = true
					m.input(mode)
					m.title = "Decision title"
					m = press(m, strings.Repeat("A long line of text 界. ", 30)+"VISIBLE DRAFT")
					m.busy, m.busyMode = pending, mode
					m.notice = strings.Repeat("A recovery notice. ", 30)
					view := m.View().Content
					if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] {
						t.Fatalf("%dx%d %s pending=%t plain=%t got %dx%d", size[0], size[1], mode, pending, plain, lipgloss.Width(view), lipgloss.Height(view))
					}
					if !strings.Contains(view, "VISIBLE DRAFT") || !strings.Contains(view, "Esc") {
						t.Fatalf("draft or actions hidden at %dx%d %s:\n%s", size[0], size[1], mode, view)
					}
					if strings.Contains(view, "[38;2;") && !strings.Contains(view, "\x1b[38;2;") {
						t.Fatal("terminal formatting escaped into the draft text")
					}
				}
			}
		}
	}
}

func TestLiveScrollingKeepsFocusAndUnreadUntilLatest(t *testing.T) {
	m := baseModel()
	m.width, m.height, m.liveFollow = 80, 24, true
	m.state.Messages = nil
	for i := range 20 {
		m.state.Messages = append(m.state.Messages, domain.Message{ID: fmt.Sprint(i), Author: "mira", Text: fmt.Sprintf("Message %02d", i)})
	}
	m.cursor = 19
	m, _ = key(m, tea.KeyPgUp, "")
	if m.liveFollow || m.detailOffset != 0 || strings.Contains(m.View().Content, "Message 19") {
		t.Fatal("PageUp failed to scroll the live conversation independently")
	}
	selected := m.state.Messages[m.cursor].ID
	m = press(m, " ")
	state := m.state
	state.Messages = append(append([]domain.Message(nil), state.Messages...), domain.Message{ID: "new", Text: "Latest arrival"})
	next, _ := m.Update(stateMsg{state: state})
	m = next.(model)
	if m.unread != 1 || m.state.Messages[m.cursor].ID != selected || !m.selected[selected] {
		t.Fatal("a new message moved the focused source or lost the unread cue")
	}
	m, _ = key(m, tea.KeyEnd, "")
	if m.unread != 0 || !m.liveFollow || !strings.Contains(m.View().Content, "Latest arrival") {
		t.Fatal("End failed to resume the live conversation")
	}
}

func TestOfflineAndQueuedStatesNeedActualArchiveConfirmation(t *testing.T) {
	m := baseModel()
	m.state.IRCOnline, m.state.NNTPOnline = true, true
	m.input("chat")
	m = press(m, "A draft through disconnect")
	next, _ := m.Update(stateMsg{err: errors.New("gateway offline")})
	m = next.(model)
	view := m.View().Content
	if !strings.Contains(view, "WORKSPACE OFFLINE") || !strings.Contains(view, m.buffer) || strings.Contains(view, "IRC connected") {
		t.Fatal("gateway failure displayed stale online state or hid the draft")
	}
	next, _ = m.Update(actionMsg{mode: "resurrect", body: []byte(`{"id":"<queued@test>","state":"queued"}`)})
	m = next.(model)
	state := m.state
	state.Pending = nil // An older in-flight snapshot is not a save receipt.
	next, _ = m.Update(stateMsg{state: state})
	m = next.(model)
	if !strings.Contains(m.statusNotice(), "Queued") || snapshotHasArticle(m.state.Threads, "<queued@test>") {
		t.Fatal("pending disappearance fabricated a saved decision")
	}
	state.Threads = append(state.Threads, domain.Thread{Root: domain.Article{ID: "<queued@test>"}})
	next, _ = m.Update(stateMsg{state: state})
	m = next.(model)
	if !strings.Contains(m.statusNotice(), "Decision saved") {
		t.Fatal("actual archive confirmation left a stale queued notice")
	}
	m.state.PendingDeliveries = 1
	if !strings.Contains(m.statusNotice(), "room update pending") {
		t.Fatal("a delayed room announcement lost its separate status")
	}
	m.state.Pending = []workspace.PendingOperation{{ID: "uncertain", State: "uncertain"}}
	if !strings.Contains(m.statusNotice(), "checking whether saved") {
		t.Fatal("an uncertain archive post was mislabeled as queued or saved")
	}
}

func TestSavedSourcesAndMissingParentHaveTextCues(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := baseModel()
	m.state.Threads[0].Root.SourceIDs = []string{"source-one"}
	if !strings.Contains(m.View().Content, "[saved]") {
		t.Fatal("confirmed provenance has no text cue")
	}
	m.state.Threads[0].MissingRoot = true
	m.pane = 1
	view := m.View().Content
	if strings.Contains(view, "[saved]") || !strings.Contains(view, "Original not received") {
		t.Fatal("a missing original was shown as saved")
	}
	m = press(m, "a")
	if m.mode != "" {
		t.Fatal("replying to the missing original was allowed")
	}
}
