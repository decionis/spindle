package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
)

func searchModel() model {
	m := baseModel()
	m.state.Threads = []domain.Thread{
		{Root: domain.Article{ID: "<a@spindle.local>", Subject: "Ship the Canary build", Body: "Roll out to the canary first."}},
		{Root: domain.Article{ID: "<b@spindle.local>", Subject: "Cache policy", Body: "Keep entries a day."}},
		{Root: domain.Article{ID: "<c@spindle.local>", Subject: "Canal docs", Body: "Cancel stale runs."}, Replies: []domain.Article{{Body: "The canary replied."}}},
	}
	return m
}

func typeText(m model, text string) model {
	for _, r := range text {
		m = press(m, string(r))
	}
	return m
}

func TestSearchFiltersBeforeEnter(t *testing.T) {
	m := typeText(press(searchModel(), "/"), "can")
	if m.mode != "search" {
		t.Fatalf("mode = %q", m.mode)
	}
	if got := len(m.filteredThreads()); got != 2 {
		t.Fatalf("after typing can, %d decisions match, want 2", got)
	}
	m = typeText(m, "ary")
	m, _ = key(m, tea.KeyBackspace, "")
	m, _ = key(m, tea.KeyBackspace, "")
	m, _ = key(m, tea.KeyBackspace, "")
	m, _ = key(m, tea.KeyBackspace, "")
	m, _ = key(m, tea.KeyBackspace, "")
	m, _ = key(m, tea.KeyBackspace, "")
	if got := len(m.filteredThreads()); got != 3 {
		t.Fatalf("after deleting the query, %d decisions match, want 3", got)
	}
	m = typeText(m, "cache")
	m, _ = key(m, tea.KeyEnter, "")
	if m.mode != "" || m.filter != "cache" {
		t.Fatalf("Enter should close the box and keep the filter, mode=%q filter=%q", m.mode, m.filter)
	}
}

func TestSearchEscRestoresPreviousFilter(t *testing.T) {
	m := typeText(press(searchModel(), "/"), "cache")
	m, _ = key(m, tea.KeyEnter, "")
	m = press(m, "/")
	m, _ = key(m, tea.KeyBackspace, "")
	m = typeText(m, "canary")
	if m.filter == "cache" {
		t.Fatal("filter did not change while typing")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if m.filter != "cache" || m.mode != "" {
		t.Fatalf("Esc should restore %q and close, got filter=%q mode=%q", "cache", m.filter, m.mode)
	}
	if strings.Contains(m.notice, "Search cleared") {
		t.Fatalf("notice = %q", m.notice)
	}
	m, _ = key(m, tea.KeyEscape, "")
	if m.filter != "" {
		t.Fatalf("Esc in the normal view should clear the filter, got %q", m.filter)
	}
}

func TestSearchReopenThenCtrlUClearsQuery(t *testing.T) {
	m := typeText(press(searchModel(), "/"), "canary")
	m, _ = key(m, tea.KeyEnter, "")
	m = press(m, "/")
	if m.buffer != "canary" {
		t.Fatalf("reopened buffer = %q", m.buffer)
	}
	next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'u', Mod: tea.ModCtrl}))
	m = next.(model)
	if m.buffer != "" || m.filter != "" {
		t.Fatalf("Ctrl+U left buffer=%q filter=%q", m.buffer, m.filter)
	}
}

func TestSearchHeaderShowsPosition(t *testing.T) {
	m := typeText(press(searchModel(), "/"), "canary")
	m, _ = key(m, tea.KeyEnter, "")
	if got := m.memory(60, 24); !strings.Contains(got, "Search: canary · 1 of 2") {
		t.Fatalf("header missing position:\n%s", got)
	}
	m = press(m, "j")
	if got := m.memory(60, 24); !strings.Contains(got, "Search: canary · 2 of 2") {
		t.Fatalf("header did not follow the cursor:\n%s", got)
	}
}

func TestSearchEditorIsNotADraft(t *testing.T) {
	m := press(searchModel(), "/")
	rows := strings.Join(m.editorRows(), "\n")
	if strings.Contains(rows, "DRAFT") || !strings.Contains(rows, "Search decisions") {
		t.Fatalf("editor label wrong:\n%s", rows)
	}
}

func TestSearchMatchIsBracketedWithoutColour(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := typeText(press(searchModel(), "/"), "canary")
	m, _ = key(m, tea.KeyEnter, "")
	got := m.memory(60, 24)
	if !strings.Contains(got, "[Canary]") || !strings.Contains(got, "[canary]") {
		t.Fatalf("matches not bracketed with original case:\n%s", got)
	}
	m = press(m, "j")
	if got := m.memory(60, 24); !strings.Contains(got, "[canary] replied") {
		t.Fatalf("reply match not bracketed:\n%s", got)
	}
}

func TestSearchBracketsStayInsideNarrowPane(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := searchModel()
	m.width, m.height = 80, 24
	m.state.Threads[0].Root.Body = strings.Repeat("canary ", 30)
	m = typeText(press(m, "/"), "canary")
	m, _ = key(m, tea.KeyEnter, "")
	for _, line := range strings.Split(m.View().Content, "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("line is %d cells wide: %q", w, line)
		}
	}
}

func TestSearchFooterLinesDiffer(t *testing.T) {
	m := searchModel()
	m.state.IRCOnline, m.state.NNTPOnline = true, true
	m = press(m, "/")
	rows := m.footerRows()
	if len(rows) < 2 {
		t.Fatalf("footer rows = %v", rows)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		plain := strings.TrimSpace(ansi.Strip(row))
		if seen[plain] {
			t.Fatalf("footer repeats %q in %v", plain, rows)
		}
		seen[plain] = true
	}
	joined := ansi.Strip(strings.Join(rows, "\n"))
	if strings.Count(joined, "Ctrl+C exits") > 1 {
		t.Fatalf("footer says Ctrl+C twice:\n%s", joined)
	}
}

// Review fix for K2: wrap strips control characters, so colour must be added
// after wrapping. Before the fix every decision title showed escape residue
// such as "[38;2;195;245;138m" in colour mode, with or without a search.
func TestColourHighlightLeavesNoEscapeResidue(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("SPINDLE_ASCII", "")
	for _, filter := range []string{"", "canary"} {
		m := searchModel()
		m.pane, m.filter = 1, filter
		raw := m.memory(60, 24)
		plain := ansi.Strip(raw)
		if strings.Contains(plain, "38;2") || strings.Contains(plain, "[1;") || strings.Contains(plain, "[m") {
			t.Fatalf("filter %q: escape residue on screen:\n%s", filter, plain)
		}
		if filter != "" && (!strings.Contains(raw, "\x1b[1;") || strings.Contains(plain, "[Canary]")) {
			t.Fatalf("filter %q: match not highlighted in colour:\n%q", filter, raw)
		}
	}
}
