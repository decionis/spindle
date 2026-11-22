package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
)

func viewText(m model) string { return ansi.Strip(m.View().Content) }

// keptReply opens a reply to the first decision in baseModel, types text and
// presses Esc, leaving a kept reply draft.
func keptReply(m model) model {
	m.pane = 1
	m = press(m, "a")
	m = typeText(m, "ok")
	m, _ = key(m, tea.KeyEscape, "")
	return m
}

func TestEscNamesTheKeyThatReopensTheDraft(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	cases := []struct {
		name, want string
		open       func(model) model
	}{
		{"chat", "Draft kept. Press c to continue it.", func(m model) model { return press(m, "c") }},
		{"decision", "Decision draft kept. Press r to continue it.", func(m model) model {
			m = press(m, " ")
			return press(m, "r")
		}},
		{"reply", "Reply draft kept. Press a on this decision to continue it.", func(m model) model { m.pane = 1; return press(m, "a") }},
		{"phone", "Phone reply kept. Press p to continue it.", func(m model) model { m.ticket = "T1"; return press(m, "p") }},
	}
	for _, c := range cases {
		m := typeText(c.open(baseModel()), "x")
		m, _ = key(m, tea.KeyEscape, "")
		if m.notice != c.want || !m.isFlash() {
			t.Errorf("%s: notice = %q (flash %v), want %q", c.name, m.notice, m.isFlash(), c.want)
		}
	}
}

func TestChatDraftMarkerShowsAndClears(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := baseModel()
	if strings.Contains(viewText(m), "✎") {
		t.Fatal("marker shown with no drafts")
	}
	m = typeText(press(m, "c"), "hello")
	m, _ = key(m, tea.KeyEscape, "")
	if v := viewText(m); !strings.Contains(v, "✎ chat") || !strings.Contains(v, "DRAFTS") {
		t.Fatalf("kept chat draft not shown in the rail:\n%s", v)
	}
	m = press(m, "c")
	next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'x', Mod: tea.ModCtrl}))
	m = next.(model)
	if v := viewText(m); strings.Contains(v, "✎") || strings.Contains(v, "DRAFTS") {
		t.Fatalf("marker still shown after Ctrl+X:\n%s", v)
	}
}

func TestReplyDraftShowsTitleAndDecisionLine(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := keptReply(baseModel())
	v := viewText(m)
	if !strings.Contains(v, "✎ reply: Newe…") {
		t.Fatalf("rail does not name the decision:\n%s", v)
	}
	if !strings.Contains(v, "✎ Reply draft kept · a continues") {
		t.Fatalf("decisions pane has no reply-draft line:\n%s", v)
	}
	for i, line := range strings.Split(v, "\n") {
		if w := ansi.StringWidth(line); w > 120 {
			t.Fatalf("row %d is %d wide", i, w)
		}
	}
}

func TestNarrowHeaderListsDrafts(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := baseModel()
	m.width, m.height = 80, 24
	m = typeText(press(m, "c"), "hi")
	m, _ = key(m, tea.KeyEscape, "")
	m = press(m, "r")
	if m.mode != "" {
		t.Fatal("decision opened without sources")
	}
	m = press(m, " ")
	m = typeText(press(m, "r"), "t")
	m, _ = key(m, tea.KeyEscape, "")
	v := viewText(m)
	if !strings.Contains(v, "View: [LIVE]  Decisions · ✎ chat, decision") || !strings.Contains(v, "Tab or d switches pane") {
		t.Fatalf("header does not list drafts:\n%s", v)
	}
	if strings.Contains(v, "DRAFTS") {
		t.Fatal("narrow layout has a rail")
	}
	if got := strings.Count(v, "\n") + 1; got > 24 {
		t.Fatalf("view is %d rows", got)
	}
}

func TestDraftMarkerASCIIMode(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("SPINDLE_ASCII", "1")
	m := typeText(press(baseModel(), "c"), "hi")
	m, _ = key(m, tea.KeyEscape, "")
	m = keptReply(m)
	v := viewText(m)
	if strings.Contains(v, "✎") || !strings.Contains(v, "* chat") || !strings.Contains(v, "* Reply draft kept") {
		t.Fatalf("ASCII markers wrong:\n%s", v)
	}
}

func TestDraftMarkerColourLeavesNoEscapeResidue(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	for _, ascii := range []string{"", "1"} {
		t.Setenv("SPINDLE_ASCII", ascii)
		for _, size := range [][2]int{{120, 36}, {80, 24}} {
			m := baseModel()
			m.width, m.height = size[0], size[1]
			m = typeText(press(m, "c"), "hi")
			m, _ = key(m, tea.KeyEscape, "")
			m = keptReply(m)
			v := viewText(m)
			if strings.Contains(v, "38;2") || strings.Contains(v, "[1;") || strings.Contains(v, "\x1b") {
				t.Fatalf("escape residue at %v ascii=%q:\n%s", size, ascii, v)
			}
			if !strings.Contains(v, map[string]string{"": "✎", "1": "*"}[ascii]+" chat") {
				t.Fatalf("no marker at %v ascii=%q:\n%s", size, ascii, v)
			}
		}
	}
}

func TestFrozenDraftIsMarkedUnconfirmed(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := baseModel()
	m.drafts = map[string]inputDraft{"chat": {mode: "chat", buffer: "x", frozen: true, requestID: domain.NewID()}}
	if v := viewText(m); !strings.Contains(v, "✎ chat") || !strings.Contains(v, "!") {
		t.Fatalf("frozen draft not flagged:\n%s", v)
	}
}

func TestRestoreNoticeNamesDrafts(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	isolateCache(t)
	m := draftModel("http://127.0.0.1:1", "")
	m.drafts = map[string]inputDraft{
		"chat":     {mode: "chat", buffer: "a", requestID: domain.NewID()},
		"decision": {mode: "title", buffer: "b", requestID: domain.NewID()},
	}
	m.keepDraft()
	if err := m.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	// Save, then load into a fresh model.
	if err := m.draftWriter.save(1, m.diskDrafts()); err != nil {
		t.Fatal(err)
	}
	fresh := draftModel("http://127.0.0.1:1", "")
	if err := fresh.loadDraftFile(); err != nil {
		t.Fatal(err)
	}
	if fresh.notice != "Drafts restored: chat, decision." {
		t.Fatalf("notice = %q", fresh.notice)
	}
}
