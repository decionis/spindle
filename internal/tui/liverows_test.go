package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// paneBody returns the content rows of the live pane as rendered by View(),
// without the border, the vertical padding and the two heading rows. The pane
// is found by its border, so the result is what a person sees on screen.
func paneBody(t *testing.T, m model) (body []string, heading []string) {
	t.Helper()
	left, right := 1, m.width-1
	if m.wide() {
		rail, live, _ := m.paneWidths()
		left, right = 2+rail, 2+rail+live
	}
	var lines []string
	for _, line := range strings.Split(m.View().Content, "\n") {
		lines = append(lines, strings.TrimRight(ansi.Strip(ansi.Cut(line, left, right)), " "))
	}
	top, bottom := -1, -1
	for i, line := range lines {
		if top < 0 && strings.HasPrefix(line, "╭") {
			top = i
		} else if top >= 0 && strings.HasPrefix(line, "╰") {
			bottom = i
			break
		}
	}
	if top < 0 || bottom < 0 {
		t.Fatalf("live pane borders not found:\n%s", viewText(m))
	}
	// Strip the border and one cell of padding on each side, then the padding row
	// above and below the content.
	var inner []string
	for _, line := range lines[top+1 : bottom] {
		line = strings.TrimPrefix(line, "│")
		line = strings.TrimSuffix(line, "│")
		inner = append(inner, strings.TrimRight(strings.TrimPrefix(line, " "), " "))
	}
	if len(inner) < 4 || inner[0] != "" || inner[len(inner)-1] != "" {
		t.Fatalf("expected a padding row above and below the content, got %q", inner)
	}
	inner = inner[1 : len(inner)-1]
	return inner[2:], inner[:2]
}

func trailingBlanks(rows []string) int {
	n := 0
	for i := len(rows) - 1; i >= 0 && rows[i] == ""; i-- {
		n++
	}
	return n
}

func liveRowsAt(t *testing.T, m model, label string, wantFromEnd bool) {
	t.Helper()
	body, heading := paneBody(t, m)
	if !strings.Contains(heading[0], "#build-room") {
		t.Fatalf("%s: heading = %q", label, heading)
	}
	rows, _, _, start := m.liveViewport()
	avail := len(body) // every row between the headings and the bottom padding
	want := rows[start:min(len(rows), start+avail)]
	if wantFromEnd {
		want = rows[len(rows)-avail:]
	}
	for i := range want {
		want[i] = strings.TrimRight(ansi.Strip(want[i]), " ")
	}
	if got, exp := strings.Join(body, "\n"), strings.Join(want, "\n"); got != exp {
		t.Errorf("%s: the live pane has %d content rows but shows other rows than the %d it could.\nshown:\n%s\nexpected:\n%s", label, avail, len(want), got, exp)
	}
	if n := trailingBlanks(body); n > 1 {
		t.Errorf("%s: %d blank rows at the bottom of the pane; at most the message separator is allowed:\n%s", label, n, strings.Join(body, "\n"))
	}
	if !wantFromEnd {
		// A blank last row is only fine as the separator after a whole message.
		last := ""
		for i := len(body) - 1; i >= 0; i-- {
			if body[i] != "" {
				last = body[i]
				break
			}
		}
		if trailingBlanks(body) > 0 && !strings.HasSuffix(last, "last line") {
			t.Errorf("%s: last visible message is cut (%q) while a blank row follows", label, last)
		}
	}
}

func liveCases(width, height int, open bool) model {
	m := jumpModel(width, height)
	if open {
		m = press(m, "c")
		m.liveFollow, m.cursor, m.liveOffset = false, 0, 0
		return m
	}
	nm, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyHome}))
	return nm.(model)
}

func TestLivePaneUsesItsRealRows(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		for _, open := range []bool{false, true} {
			label := fmt.Sprintf("%dx%d editor open=%v", size[0], size[1], open)
			top := liveCases(size[0], size[1], open)
			if top.liveFollow || top.cursor != 0 {
				t.Fatalf("%s: setup: follow=%v cursor=%d", label, top.liveFollow, top.cursor)
			}
			liveRowsAt(t, top, label+" at top", false)

			end := jumpModel(size[0], size[1])
			if open {
				end = press(end, "c")
			}
			if !end.liveFollow {
				t.Fatalf("%s: setup: not following", label)
			}
			v := viewText(end)
			for _, want := range []string{"message 15 first line", "message 15 last line"} {
				if !strings.Contains(v, want) {
					t.Errorf("%s: following: %q not visible", label, want)
				}
			}
			liveRowsAt(t, end, label+" following", true)
		}
	}
}

func TestLivePageStepEqualsVisibleRows(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		label := fmt.Sprintf("%dx%d", size[0], size[1])
		m := liveCases(size[0], size[1], false)
		body, _ := paneBody(t, m)
		avail := len(body)
		nm, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyPgDown}))
		m = nm.(model)
		rows, _, _, start := m.liveViewport()
		if start != avail {
			t.Errorf("%s: PgDn moved the pane to row %d; one page is %d rows (%d are rendered)", label, start, avail, len(rows))
		}
		next, _ := paneBody(t, m)
		if strings.Join(next, "\n") == "" || len(next) != avail {
			t.Fatalf("%s: bad page %q", label, next)
		}
		if first := strings.TrimRight(ansi.Strip(rows[avail]), " "); next[0] != first {
			t.Errorf("%s: after PgDn the pane starts with %q, want the row after the previous page %q", label, next[0], first)
		}
	}
}

func TestDecisionsPagesDoNotSkipRows(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m := baseModel()
		m.width, m.height = size[0], size[1]
		m.pane = 1
		var lines []string
		for i := 1; i <= 80; i++ {
			lines = append(lines, fmt.Sprintf("decision line %02d", i))
		}
		m.state.Threads[0].Root.Body = strings.Join(lines, "\n")
		nm, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyPgDown}))
		m = nm.(model)
		// memory shows panelHeight-8 body rows; a page may not be longer, or rows
		// between two pages are never shown.
		if page := m.panelHeight() - 8; m.detailOffset > page {
			t.Errorf("%dx%d: PgDn moved %d rows but the decisions pane shows only %d", size[0], size[1], m.detailOffset, page)
		}
	}
}

func TestOverlayAndContextRowsAreFilled(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m := baseModel()
		m.width, m.height = size[0], size[1]
		m.overlay = "help"
		body := strings.Split(viewText(m), "\n")
		top, bottom := -1, -1
		for i, line := range body {
			if top < 0 && strings.Contains(line, "╭") {
				top = i
			} else if top >= 0 && strings.Contains(line, "╰") {
				bottom = i
				break
			}
		}
		// The help text is far longer than the pane, so the row just above the
		// bottom padding must hold text, not an unused row.
		if last := body[bottom-2]; strings.Trim(last, " │") == "" || strings.Trim(body[bottom-1], " │") != "" {
			t.Errorf("%dx%d: the help overlay leaves its last content row empty:\n%s", size[0], size[1], strings.Join(body, "\n"))
		}
	}
}

func TestLiveRowsInColourLeaveNoEscapeResidue(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		for _, open := range []bool{false, true} {
			label := fmt.Sprintf("%dx%d editor open=%v", size[0], size[1], open)
			m := liveCases(size[0], size[1], open)
			raw := m.View().Content
			if !strings.Contains(raw, "\x1b[") {
				t.Fatalf("%s: colour is not on; this test would prove nothing", label)
			}
			plain := ansi.Strip(raw)
			for _, residue := range []string{"\x1b", "38;2", "[1;", "[0m"} {
				if strings.Contains(plain, residue) {
					t.Errorf("%s: escape residue %q after stripping", label, residue)
				}
			}
			liveRowsAt(t, m, label+" colour at top", false)
		}
	}
}
