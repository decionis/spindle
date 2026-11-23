package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
)

// visualModes runs fn once with NO_COLOR and once in colour. In colour mode the
// raw view must carry escapes, and nothing may be left once they are stripped.
func visualModes(t *testing.T, fn func(t *testing.T, colour bool, strip func(string) string)) {
	t.Helper()
	for _, colour := range []bool{false, true} {
		name := "nocolor"
		if colour {
			name = "colour"
		}
		t.Run(name, func(t *testing.T) {
			if colour {
				t.Setenv("NO_COLOR", "")
			} else {
				t.Setenv("NO_COLOR", "1")
			}
			t.Setenv("SPINDLE_ASCII", "")
			t.Setenv("SPINDLE_DEBUG", "")
			fn(t, colour, func(view string) string {
				t.Helper()
				if colour != strings.Contains(view, "\x1b[") {
					t.Fatalf("colour=%t but escapes present=%t", colour, !colour)
				}
				plain := ansi.Strip(view)
				if strings.ContainsAny(plain, "\x1b") || strings.Contains(plain, "[38;") || strings.Contains(plain, "[0m") {
					t.Fatalf("escape residue after strip:\n%q", plain)
				}
				return plain
			})
		})
	}
}

var visualSizes = [][2]int{{80, 24}, {120, 36}}

func TestHeaderHasNoTerminalSizeUnlessDebug(t *testing.T) {
	visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
		for _, size := range visualSizes {
			m := baseModel()
			m.width, m.height = size[0], size[1]
			want := fmt.Sprintf("%d × %d", size[0], size[1])
			rows := strings.Split(strip(m.View().Content), "\n")
			if strings.Contains(strings.Join(rows[:3], "\n"), "×") {
				t.Errorf("%dx%d: header shows the size:\n%s", size[0], size[1], strings.Join(rows[:3], "\n"))
			}
			if got := ansi.StringWidth(rows[0]); got != size[0] {
				t.Errorf("%dx%d: first header row is %d cells wide", size[0], size[1], got)
			}
			t.Setenv("SPINDLE_DEBUG", "1")
			rows = strings.Split(strip(m.View().Content), "\n")
			if !strings.Contains(rows[0], want) || ansi.StringWidth(rows[0]) != size[0] {
				t.Errorf("%dx%d: SPINDLE_DEBUG should show %q on a full-width first row: %q", size[0], size[1], want, rows[0])
			}
			t.Setenv("SPINDLE_DEBUG", "")
		}
	})
}

func hintModel(width, height int, body string) model {
	m := baseModel()
	m.width, m.height = width, height
	m.pane = 1
	m.state.Threads = []domain.Thread{{Root: domain.Article{ID: "<t@spindle.local>", Subject: "Retry key", Body: body}}}
	return m
}

// hintRow finds the hint line and the row of the pane's bottom border.
func hintRow(t *testing.T, m model, view, hint string) (rows []string, at, border int) {
	t.Helper()
	rows = strings.Split(view, "\n")
	at = -1
	for i, row := range rows {
		if strings.Contains(row, hint) {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("hint %q not shown:\n%s", hint, view)
	}
	return rows, at, m.height - len(m.footerRows()) - 1
}

func TestThreadHintSitsOnBottomContentRow(t *testing.T) {
	long := strings.Repeat("A long decision line that wraps over the pane. ", 60)
	visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
		for _, size := range visualSizes {
			for _, c := range []struct {
				name, body, hint string
				offset           int
				sources, missing bool
			}{
				{"short", "Use one key.", "a reply · h handoff · s sources · e export", 0, false, false},
				{"scrolled", long, "a reply · h handoff · s sources · e export", 4, false, false},
				{"full", long, "a reply · h handoff · s sources · e export", 0, false, false},
				{"sources", "Use one key.", "s returns · PgUp/PgDn reads sources", 0, true, false},
				{"missing", "Use one key.", "Waiting for the original article", 0, false, true},
			} {
				m := hintModel(size[0], size[1], c.body)
				m.detailOffset, m.showSources = c.offset, c.sources
				m.state.Threads[0].MissingRoot = c.missing
				rows, at, border := hintRow(t, m, strip(m.View().Content), c.hint)
				if at != border-2 {
					t.Errorf("%dx%d %s: hint on row %d, want %d (bottom content row)", size[0], size[1], c.name, at, border-2)
				}
				if c.name == "short" && strings.TrimSpace(strings.Trim(rows[at-1], "│| ")) != "" {
					t.Errorf("%dx%d short: the row above the hint should be blank: %q", size[0], size[1], rows[at-1])
				}
				if c.name == "full" || c.name == "scrolled" {
					if above := strings.Trim(rows[at-1], "│| "); strings.TrimSpace(above) == "" {
						t.Errorf("%dx%d %s: the row above the hint is blank, content lost a row", size[0], size[1], c.name)
					}
				}
			}
		}
	})
}

func TestCheckboxesAppearOnlyWithASelection(t *testing.T) {
	visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
		for _, size := range visualSizes {
			m := jumpModel(size[0], size[1])
			last := m.state.Messages[len(m.state.Messages)-1]
			clock := last.Time.Local().Format("15:04")
			view := strip(m.View().Content)
			if strings.Contains(view, "[ ]") || strings.Contains(view, "[x]") {
				t.Errorf("%dx%d: checkboxes shown with no selection:\n%s", size[0], size[1], view)
			}
			before := m.state.Messages[len(m.state.Messages)-2].Time.Local().Format("15:04")
			if !strings.Contains(view, "> dev  "+clock) || !strings.Contains(view, "  dev  "+before) {
				t.Errorf("%dx%d: head rows should read \"> dev  %s\" and \"  dev  %s\":\n%s", size[0], size[1], clock, before, view)
			}
			if !strings.Contains(view, "  message 15 last line") {
				t.Errorf("%dx%d: body text lost its two-space indent", size[0], size[1])
			}
			m.unreadItems = map[string]bool{last.Key(): true}
			if v := strip(m.View().Content); !strings.Contains(v, "> [new] dev  "+clock) {
				t.Errorf("%dx%d: [new] tag missing:\n%s", size[0], size[1], v)
			}
			m.unreadItems = nil
			m = press(m, " ")
			view = strip(m.View().Content)
			if !strings.Contains(view, "> [x] dev  "+clock) || !strings.Contains(view, "[ ] dev  ") {
				t.Errorf("%dx%d: with a selection every row needs its box:\n%s", size[0], size[1], view)
			}
			m = press(m, "r")
			if v := strip(m.View().Content); !strings.Contains(v, "[x] dev  "+clock) {
				t.Errorf("%dx%d: selected-context list lost its [x]:\n%s", size[0], size[1], v)
			}
		}
	})
}

func TestSavedTagStaysWithoutCheckboxes(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := jumpModel(120, 36)
	last := m.state.Messages[len(m.state.Messages)-1]
	m.state.Threads = []domain.Thread{{Root: domain.Article{ID: "<s@spindle.local>", Subject: "S", Sources: []domain.Message{last}}}}
	view := ansi.Strip(m.View().Content)
	want := "> dev  " + last.Time.Local().Format("15:04") + " [saved]"
	if !strings.Contains(view, want) || strings.Contains(view, "[ ]") {
		t.Errorf("want %q without boxes:\n%s", want, view)
	}
}

func TestASCIIHeaderUsesDashForLabelDot(t *testing.T) {
	t.Setenv("SPINDLE_ASCII", "1")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("SPINDLE_DEBUG", "")
	m := baseModel()
	m.state.Lab, m.state.IRCOnline, m.state.NNTPOnline = true, true, true
	view := m.View().Content
	if !strings.Contains(view, "SYSTEMS LAB - demo  |  IRC connected  |  NNTP connected") {
		t.Errorf("120x36 ascii header:\n%s", strings.Join(strings.Split(view, "\n")[:4], "\n"))
	}
	if strings.Contains(view, "SYSTEMS LAB | demo") {
		t.Error("in-label dot became a column separator")
	}
	if !strings.Contains(view, "j/k move | Space select") {
		t.Errorf("footer separators must still map to |:\n%s", view)
	}
	m.width, m.height = 80, 24
	m = press(m, "c")
	m = press(m, "hello")
	m, _ = key(m, tea.KeyEscape, "")
	view = m.View().Content
	if !strings.Contains(view, "View: [LIVE]  Decisions - * chat  | Tab or d switches pane") {
		t.Errorf("80x24 ascii switcher with a draft:\n%s", strings.Join(strings.Split(view, "\n")[:5], "\n"))
	}
}

func TestUnicodeHeaderKeepsMiddleDot(t *testing.T) {
	visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
		m := baseModel()
		m.state.Lab, m.state.IRCOnline, m.state.NNTPOnline = true, true, true
		if v := strip(m.View().Content); !strings.Contains(v, "SYSTEMS LAB · demo  |  IRC connected") {
			t.Errorf("unicode header changed:\n%s", v)
		}
	})
}

func TestExportWithoutDecisionExplains(t *testing.T) {
	visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
		for _, size := range visualSizes {
			for _, missing := range []bool{false, true} {
				m := baseModel()
				m.width, m.height = size[0], size[1]
				m.pane = 1
				m.state.Threads = nil
				if missing {
					m.state.Threads = []domain.Thread{{Root: domain.Article{ID: "<r@spindle.local>"}, MissingRoot: true}}
				}
				m = press(m, "e")
				const want = "Select an available decision before exporting."
				if m.overlay != "" || m.notice != want {
					t.Errorf("%dx%d missing=%t: overlay=%q notice=%q", size[0], size[1], missing, m.overlay, m.notice)
				}
				if v := strip(m.View().Content); !strings.Contains(v, want) {
					t.Errorf("%dx%d missing=%t: notice not on screen:\n%s", size[0], size[1], missing, v)
				}
			}
		}
	})
}

func overlayModel(width, height int, overlay string) model {
	m := baseModel()
	m.width, m.height = width, height
	m.overlay, m.overlayTitle = overlay, "Retry key"
	m.linkURL, m.url = "https://example.test/h/abc", "http://127.0.0.1:8080"
	m.exportPath = "/tmp/retry-key.md"
	return m
}

func TestOverlayFooterShowsScrollOnlyWhenItScrolls(t *testing.T) {
	visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
		for _, size := range visualSizes {
			for _, name := range []string{"help", "handoff", "handoff-link", "forget", "handoff-ended", "export"} {
				m := overlayModel(size[0], size[1], name)
				_, lines := m.overlayLines(m.width - 6)
				scrolls := len(lines) > m.paneRows(2)
				view := strip(m.View().Content)
				rows := strings.Split(view, "\n")
				footer := strings.Join(rows[len(rows)-len(m.footerRows()):], "\n")
				if got := strings.Contains(footer, "PgUp/PgDn scroll"); got != scrolls {
					t.Errorf("%dx%d %s: %d lines in %d rows, footer scroll hint=%t:\n%s", size[0], size[1], name, len(lines), m.paneRows(2), got, footer)
				}
				if !scrolls && !strings.Contains(view, strings.TrimSpace(lines[len(lines)-1])) {
					t.Errorf("%dx%d %s: last line missing from a fitting overlay:\n%s", size[0], size[1], name, view)
				}
			}
		}
		// The two cases the task names.
		if f := strings.Join(footerOf(strip, overlayModel(120, 36, "handoff")), "\n"); strings.Contains(f, "PgUp") || !strings.Contains(f, "Enter creates this handoff · Esc cancels") {
			t.Errorf("handoff at 120x36 should fit: %q", f)
		}
		if f := strings.Join(footerOf(strip, overlayModel(80, 24, "help")), "\n"); !strings.Contains(f, "PgUp/PgDn scroll") {
			t.Errorf("help at 80x24 must keep the scroll hint: %q", f)
		}
	})
}

func footerOf(strip func(string) string, m model) []string {
	rows := strings.Split(strip(m.View().Content), "\n")
	return rows[len(rows)-len(m.footerRows()):]
}

func TestMediaOverlayFooterIsUnchanged(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	// Review fix: compare exactly. A Contains check missed a doubled
	// "PgUp/PgDn scroll · PgUp/PgDn scroll" on the media and attach footers.
	for _, overlay := range []string{"media", "attach-input"} {
		m := overlayModel(120, 36, overlay)
		if f := strings.TrimSpace(m.footerRows()[0]); f != "Esc returns to the conversation · PgUp/PgDn scroll" {
			t.Errorf("%s footer changed: %q", overlay, f)
		}
	}
}

// The header wordmark is the product name, capitalised.
func TestHeaderWordmarkIsCapitalised(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m := baseModel()
		m.width, m.height = size[0], size[1]
		first := strings.Split(m.View().Content, "\n")[0]
		if !strings.HasPrefix(strings.TrimSpace(first), "Spindle  A room with a memory.") {
			t.Errorf("%dx%d header starts %q, want \"Spindle  A room with a memory.\"", size[0], size[1], strings.TrimSpace(first))
		}
	}
}
