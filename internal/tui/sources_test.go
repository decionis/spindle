package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
)

// plusOne fixes the local zone so these tests do not depend on the machine.
func plusOne(t *testing.T) {
	t.Helper()
	old := time.Local
	time.Local = time.FixedZone("UTC+1", 3600)
	t.Cleanup(func() { time.Local = old })
}

const sourcesDecision = "Use one retry key.\n\n--- Context from #build-room ---\n"

func sourcesModel(body string, structured bool) model {
	at := time.Date(2026, 11, 22, 18, 10, 57, 0, time.UTC)
	root := domain.Article{ID: "<s@spindle.local>", Subject: "Retry key", Time: at.Add(time.Hour), Body: body}
	msg := domain.Message{ID: "m1", Author: "ana", Channel: "#build-room", Text: "Keep the same key on retry.", Time: at}
	if structured {
		root.Sources = []domain.Message{msg}
	}
	m := baseModel()
	m.state.Messages = []domain.Message{msg}
	m.state.Threads = []domain.Thread{{Root: root}}
	m.pane, m.showSources = 1, true
	return m
}

func structuredBody() string {
	return sourcesDecision + "\n[18:10:57 UTC] ana: Keep the same key on retry.\n"
}

func sourcesRows(m model) []string { return strings.Split(ansi.Strip(m.memory(60, 30)), "\n") }

func TestSourcesViewHasNoDelimiter(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	for _, structured := range []bool{true, false} {
		out := ansi.Strip(sourcesModel(structuredBody(), structured).memory(60, 30))
		if strings.Contains(out, "---") {
			t.Errorf("structured=%v: leftover delimiter:\n%s", structured, out)
		}
		if !strings.Contains(out, "ORIGINAL CONVERSATION · #build-room") {
			t.Errorf("structured=%v: heading missing:\n%s", structured, out)
		}
	}
}

func TestSourcesTimeMatchesLiveRoom(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	for _, structured := range []bool{true, false} {
		m := sourcesModel(structuredBody(), structured)
		out := ansi.Strip(m.memory(60, 30))
		if !strings.Contains(out, "ana  19:10") {
			t.Errorf("structured=%v: want head %q in local time:\n%s", structured, "ana  19:10", out)
		}
		if strings.Contains(out, "UTC]") || strings.Contains(out, "18:10") {
			t.Errorf("structured=%v: UTC time still shown:\n%s", structured, out)
		}
		live := m
		live.pane, live.showSources = 0, false
		if rows := live.View().Content; !strings.Contains(ansi.Strip(rows), "ana  19:10") {
			t.Fatalf("live room does not show 19:10:\n%s", ansi.Strip(rows))
		}
	}
}

func TestSourcesStructuredBeatsBody(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	m := sourcesModel(structuredBody(), true)
	m.state.Threads[0].Root.Sources[0].Time = time.Date(2026, 11, 22, 20, 5, 0, 0, time.UTC)
	out := ansi.Strip(m.memory(60, 30))
	if !strings.Contains(out, "ana  21:05") || strings.Contains(out, "19:10") {
		t.Errorf("structured time should win over the body line:\n%s", out)
	}
}

func TestSourcesUnparseableLineIsKept(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	body := sourcesDecision + "\n[18:10:57 UTC] ana: first\n\nfree text with no stamp\n"
	out := ansi.Strip(sourcesModel(body, false).memory(60, 30))
	if !strings.Contains(out, "free text with no stamp") || !strings.Contains(out, "ana  19:10") {
		t.Errorf("unparseable line lost or parseable one not converted:\n%s", out)
	}
}

func TestSourcesBlankLineBetweenAndWrapped(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	body := sourcesDecision + "\n[18:10:57 UTC] ana: one\n\n[18:11:00 UTC] bo: two\n"
	rows := sourcesRows(sourcesModel(body, false))
	for i, r := range rows {
		if strings.Contains(r, "ana  19:10") {
			if !strings.Contains(rows[i+1], "one") || strings.TrimSpace(rows[i+2]) != "" || !strings.Contains(rows[i+3], "bo  19:11") {
				t.Errorf("sources not laid out like the live room:\n%s", strings.Join(rows, "\n"))
			}
			return
		}
	}
	t.Errorf("no source head:\n%s", strings.Join(rows, "\n"))
}

func TestSourcesWithoutContextKeepsNotice(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	out := ansi.Strip(sourcesModel("Just a decision.", false).memory(60, 30))
	if !strings.Contains(out, "No original source text is attached to this article.") {
		t.Errorf("notice missing:\n%s", out)
	}
}

func TestSourcesSearchHighlights(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	m := sourcesModel(structuredBody(), true)
	m.filter = "retry"
	out := ansi.Strip(m.memory(60, 30))
	if !strings.Contains(out, "on [retry].") {
		t.Errorf("match not bracketed in the sources text:\n%s", out)
	}
}

func TestSourcesColourLeavesNoEscapeResidue(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "")
	for _, filter := range []string{"", "retry"} {
		m := sourcesModel(structuredBody(), true)
		m.filter = filter
		raw := m.memory(60, 30)
		if !strings.Contains(raw, "\x1b[") {
			t.Fatal("colour is not on; this test would prove nothing")
		}
		plain := ansi.Strip(raw)
		for _, residue := range []string{"\x1b", "38;2", "[1;", "[0m"} {
			if strings.Contains(plain, residue) {
				t.Errorf("filter %q: escape residue %q:\n%s", filter, residue, plain)
			}
		}
		if !strings.Contains(plain, "ORIGINAL CONVERSATION · #build-room") || !strings.Contains(plain, "ana  19:10") {
			t.Errorf("filter %q: content wrong in colour:\n%s", filter, plain)
		}
	}
}

func TestSourcesFitSupportedSizes(t *testing.T) {
	plusOne(t)
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m := sourcesModel(structuredBody(), true)
		m.width, m.height = size[0], size[1]
		view := ansi.Strip(m.View().Content)
		lines := strings.Split(view, "\n")
		if len(lines) > size[1] {
			t.Errorf("%dx%d: view is %d rows", size[0], size[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > size[0] {
				t.Errorf("%dx%d: row too wide: %q", size[0], size[1], l)
			}
		}
		if !strings.Contains(view, "ORIGINAL CONVERSATION · #build-room") {
			t.Errorf("%dx%d: heading not visible:\n%s", size[0], size[1], view)
		}
	}
}
