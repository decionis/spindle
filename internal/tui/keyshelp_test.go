package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
)

// helpText renders the whole help overlay, unwrapped and unscrolled.
func helpText(t *testing.T, m model) string {
	t.Helper()
	m = press(m, "?")
	if m.overlay != "help" {
		t.Fatalf("? did not open the help screen; overlay = %q", m.overlay)
	}
	return ansi.Strip(m.overlayContent(204, 200))
}

// handledKeys lists the key strings the TUI compares in the four key
// handlers: switch cases on the key, and key == "x" comparisons.
func handledKeys(t *testing.T) map[string]string {
	t.Helper()
	wanted := map[string]string{"navigate": "navigation.go", "navigationKey": "navigation.go", "overlayKey": "navigation.go", "editKey": "editor.go"}
	keys := map[string]string{}
	add := func(expr ast.Expr, fn string) {
		if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				keys[s] = fn
			}
		}
	}
	isKey := func(e ast.Expr) bool {
		switch v := e.(type) {
		case *ast.Ident:
			return v.Name == "key"
		case *ast.CallExpr: // msg.String()
			sel, ok := v.Fun.(*ast.SelectorExpr)
			return ok && sel.Sel.Name == "String"
		}
		return false
	}
	found := map[string]bool{}
	for fn, file := range wanted {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			d, ok := decl.(*ast.FuncDecl)
			if !ok || d.Name.Name != fn {
				continue
			}
			found[fn] = true
			ast.Inspect(d.Body, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.SwitchStmt:
					if v.Tag != nil && isKey(v.Tag) {
						for _, c := range v.Body.List {
							for _, e := range c.(*ast.CaseClause).List {
								add(e, fn)
							}
						}
					}
				case *ast.BinaryExpr:
					if v.Op == token.EQL && isKey(v.X) {
						add(v.Y, fn)
					}
				}
				return true
			})
		}
	}
	for fn := range wanted {
		if !found[fn] {
			t.Fatalf("function %s not found; the key scan is stale", fn)
		}
	}
	if len(keys) < 40 {
		t.Fatalf("only %d keys found in the handlers; the scan is broken: %v", len(keys), keys)
	}
	return keys
}

// Pure aliases: another key already listed in help covers them.
var helpAliases = map[string]string{
	"up": "arrows", "down": "arrows", "left": "arrows", "right": "arrows",
	"space": "Space", " ": "Space",
	"pgup": "PgUp / PgDn", "pgdown": "PgUp / PgDn",
	"esc":       "Esc is listed, and closes every screen",
	"shift+tab": "same as Tab",
	"alt+enter": "same as Shift+Enter, sent by terminals that cannot report Shift+Enter",
}

var (
	modifierKey = regexp.MustCompile(`^(ctrl|alt|shift)\+(.+)$`)
	separators  = strings.NewReplacer(" or ", "|", ",", "|", " / ", "|")
)

// helpKeyTokens returns the keys named in the key column of each help row,
// and the whole text lowercased for modifier keys such as "Alt+Left/Right".
func helpKeyTokens(text string) map[string]bool {
	tokens := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		col, _, ok := strings.Cut(line, "  ")
		col = strings.TrimSpace(col)
		if !ok || col == "" {
			continue
		}
		if col == "/" {
			tokens["/"] = true
			continue
		}
		for _, part := range strings.Split(separators.Replace(col), "|") {
			for _, token := range strings.Split(strings.TrimSpace(part), "/") {
				tokens[strings.ToLower(strings.TrimSpace(token))] = true
			}
		}
	}
	return tokens
}

// modifierListed reports whether help names modifier+base, allowing the forms
// "Alt+Left/Right" and "Alt+B/F".
func modifierListed(text, modifier, base string) bool {
	run := regexp.MustCompile(regexp.QuoteMeta(modifier) + `\+([a-z]+(?:/[a-z]+)*)`)
	for _, match := range run.FindAllStringSubmatch(strings.ToLower(text), -1) {
		for _, part := range strings.Split(match[1], "/") {
			if strings.TrimSpace(part) == base {
				return true
			}
		}
	}
	return false
}

func TestHelpListsEveryHandledKey(t *testing.T) {
	text := helpText(t, baseModel())
	tokens := helpKeyTokens(text)
	for key, fn := range handledKeys(t) {
		if _, alias := helpAliases[key]; alias {
			continue
		}
		if match := modifierKey.FindStringSubmatch(key); match != nil {
			if !modifierListed(text, match[1], match[2]) {
				t.Errorf("%s handles %q but the help screen does not list it", fn, key)
			}
			continue
		}
		if !tokens[strings.ToLower(key)] {
			t.Errorf("%s handles %q but the help screen does not list it", fn, key)
		}
	}
}

func TestQuestionMarkAndQCloseHelpWithoutQuitting(t *testing.T) {
	for _, closer := range []string{"?", "q"} {
		m := press(baseModel(), "?")
		if m.overlay != "help" {
			t.Fatalf("help did not open")
		}
		m, cmd := key(m, []rune(closer)[0], closer)
		if m.overlay != "" {
			t.Errorf("%q left the help screen open (overlay = %q)", closer, m.overlay)
		}
		if cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Errorf("%q quit the program while help was open", closer)
			}
		}
	}
	// Outside help, q still quits.
	_, cmd := key(baseModel(), 'q', "q")
	if cmd == nil {
		t.Fatalf("q outside help returned no command")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Errorf("q outside help no longer quits")
	}
}

func TestHelpDescriptionsShareOneColumn(t *testing.T) {
	text := helpText(t, baseModel())
	column, rows := -1, 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " ")
		if strings.TrimSpace(line) == "" || !strings.Contains(line, "  ") || strings.HasPrefix(line, " ") {
			continue
		}
		at := strings.Index(line, "  ")
		for at < len(line) && line[at] == ' ' {
			at++
		}
		rows++
		if column < 0 {
			column = at
		} else if at != column {
			t.Errorf("description starts at column %d, others at %d: %q", at, column, line)
		}
	}
	if rows < 25 {
		t.Errorf("only %d key rows found in help", rows)
	}
}

func TestHelpRowsFitAt80Columns(t *testing.T) {
	m := baseModel()
	m.width, m.height = 80, 24
	m = press(m, "?")
	wide := strings.Split(ansi.Strip(m.overlayContent(204, 200)), "\n")
	narrow := strings.Split(ansi.Strip(m.overlayContent(m.width-2, 200)), "\n")
	if len(wide) != len(narrow) {
		t.Errorf("help wraps at 80 columns: %d rows unwrapped, %d wrapped", len(wide), len(narrow))
	}
}

func footerLine(t *testing.T, m model, want string) string {
	t.Helper()
	for _, line := range strings.Split(viewText(m), "\n") {
		if strings.Contains(line, want) {
			return line
		}
	}
	t.Fatalf("%dx%d: %q not on screen:\n%s", m.width, m.height, want, viewText(m))
	return ""
}

func TestFooterNamesQAndFits(t *testing.T) {
	for _, colour := range []bool{false, true} {
		for _, size := range [][2]int{{80, 24}, {120, 36}} {
			if colour {
				t.Setenv("NO_COLOR", "")
			} else {
				t.Setenv("NO_COLOR", "1")
			}
			m := baseModel()
			m.width, m.height = size[0], size[1]
			m.state.IRCOnline, m.state.NNTPOnline = true, true
			raw := m.View().Content
			if colour && !strings.Contains(raw, "\x1b[") {
				t.Fatalf("colour mode is not on; this test would prove nothing")
			}
			plain := ansi.Strip(raw)
			if strings.Contains(plain, "\x1b") || strings.Contains(plain, "38;2") || strings.Contains(plain, "[1;") {
				t.Errorf("escape residue after ansi.Strip at %dx%d", size[0], size[1])
			}
			line := footerLine(t, m, "all keys")
			if !strings.Contains(line, "q or Ctrl+C exits") {
				t.Errorf("colour=%v %dx%d: footer does not name q: %q", colour, size[0], size[1], line)
			}
			for _, row := range strings.Split(plain, "\n") {
				if w := ansi.StringWidth(row); w > size[0] {
					t.Errorf("colour=%v %dx%d: row is %d cells wide: %q", colour, size[0], size[1], w, row)
				}
			}
		}
	}
}

func TestResurrectNameIsUsedEverywhere(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	help := helpText(t, baseModel())
	if !strings.Contains(help, "Resurrect selected messages into a decision") {
		t.Errorf("help does not describe r as resurrect:\n%s", help)
	}
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m := baseModel()
		m.width, m.height = size[0], size[1]
		m.state.IRCOnline, m.state.NNTPOnline = true, true
		if v := viewText(m); !strings.Contains(v, "r resurrect") {
			t.Errorf("%dx%d: footer does not say \"r resurrect\":\n%s", size[0], size[1], v)
		}
	}
	m := press(press(baseModel(), " "), "r")
	m = press(m, "t")
	m, _ = key(m, tea.KeyEnter, "")
	if m.mode != "summary" {
		t.Fatalf("setup: mode = %q, want summary", m.mode)
	}
	if v := viewText(m); !strings.Contains(v, "Enter saves the decision") {
		t.Errorf("decision body hint does not say \"Enter saves the decision\":\n%s", v)
	}
	for name, text := range map[string]string{"help": help, "footer": viewText(baseModel()), "editor": viewText(m)} {
		if strings.Contains(strings.ToLower(text), "save decision") {
			t.Errorf("%s still says \"save decision\"", name)
		}
	}
}

// dModel is a Live-focused model with state that d must not disturb.
func dModel(width, height int) model {
	m := baseModel()
	m.width, m.height = width, height
	m.state.IRCOnline, m.state.NNTPOnline = true, true
	m.state.Messages = append(m.state.Messages, domain.Message{ID: "source-two", Author: "dev", Text: "Second."})
	m.cursor, m.liveFollow = 0, false
	m.selected = map[string]bool{m.state.Messages[0].Key(): true}
	m.selectedContext = []domain.Message{m.state.Messages[0]}
	m.filter = "needle"
	m.threadCursor = 0
	m.unread, m.unreadItems = 2, map[string]bool{m.state.Messages[1].Key(): true}
	return m
}

func TestDGoesToDecisionsAndChangesNothingElse(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		m := dModel(size[0], size[1])
		before := m
		m = press(m, "d")
		if m.pane != 1 {
			t.Errorf("%dx%d: d left pane = %d, want 1 (Decisions)", size[0], size[1], m.pane)
		}
		if m.cursor != before.cursor || m.threadCursor != before.threadCursor || m.filter != before.filter ||
			m.liveFollow != before.liveFollow || m.unread != before.unread ||
			len(m.unreadItems) != len(before.unreadItems) || len(m.selected) != len(before.selected) ||
			len(m.selectedContext) != len(before.selectedContext) || m.mode != "" || m.overlay != "" {
			t.Errorf("%dx%d: d changed more than the pane:\nbefore %+v\nafter  %+v", size[0], size[1], before, m)
		}
		// Same effect as Tab from Live.
		tabbed, _ := key(before, tea.KeyTab, "")
		if tabbed.pane != m.pane || tabbed.unread != m.unread || tabbed.liveFollow != m.liveFollow || tabbed.cursor != m.cursor {
			t.Errorf("%dx%d: d and Tab from Live differ", size[0], size[1])
		}
	}
	t.Setenv("NO_COLOR", "1")
	if v := viewText(press(dModel(80, 24), "d")); !strings.Contains(v, "[DECISIONS]") {
		t.Errorf("80x24: d did not switch the view to Decisions:\n%s", v)
	}
}

func TestDOnDecisionsDoesNothing(t *testing.T) {
	m := dModel(80, 24)
	m.pane = 1
	m.threadCursor = 1
	after := press(m, "d")
	if after.pane != 1 || after.threadCursor != 1 || after.filter != m.filter || after.unread != m.unread {
		t.Errorf("d on Decisions changed state: pane %d cursor %d", after.pane, after.threadCursor)
	}
}

func TestDIsTextInAnEditorAndNothingInOverlays(t *testing.T) {
	m := press(dModel(80, 24), "c")
	if m.mode != "chat" {
		t.Fatalf("setup: mode = %q", m.mode)
	}
	m = press(m, "d")
	if m.buffer != "d" || m.pane != 0 {
		t.Errorf("d in the chat editor: buffer %q pane %d, want \"d\" and 0", m.buffer, m.pane)
	}
	o := dModel(80, 24)
	o.overlay = "help"
	o = press(o, "d")
	if o.overlay != "help" || o.pane != 0 {
		t.Errorf("d with an overlay open: overlay %q pane %d, want help and 0", o.overlay, o.pane)
	}
}

func TestHelpKeepsLowerAndUpperDApart(t *testing.T) {
	help := helpText(t, baseModel())
	var lower, upper string
	for _, line := range strings.Split(help, "\n") {
		switch {
		case strings.HasPrefix(line, "d "):
			lower = line
		case strings.HasPrefix(line, "D "):
			upper = line
		}
	}
	lower, upper = strings.TrimRight(lower, " "), strings.TrimRight(upper, " ")
	if !strings.HasSuffix(lower, "  Go to the decisions pane") {
		t.Errorf("help row for d = %q", lower)
	}
	if !strings.HasSuffix(upper, "  Remove a decision from this workspace (asks first)") {
		t.Errorf("help row for D = %q", upper)
	}
}

func TestDInFooterAndHeaderFitsInBothColourModes(t *testing.T) {
	for _, colour := range []bool{false, true} {
		for _, size := range [][2]int{{80, 24}, {120, 36}} {
			if colour {
				t.Setenv("NO_COLOR", "")
			} else {
				t.Setenv("NO_COLOR", "1")
			}
			// Footer: no notice, so the key list is on screen. Header: the
			// worst case, an unread count plus kept drafts.
			footer := dModel(size[0], size[1])
			footer.unread, footer.unreadItems = 0, nil
			m := typeText(press(dModel(size[0], size[1]), "c"), "hi")
			m, _ = key(m, tea.KeyEscape, "")
			m.unread = 12
			raw := m.View().Content
			if colour && !strings.Contains(raw, "\x1b[") {
				t.Fatalf("colour mode is not on; this test would prove nothing")
			}
			plain := ansi.Strip(raw)
			if strings.Contains(plain, "\x1b") || strings.Contains(plain, "38;2") || strings.Contains(plain, "[1;") {
				t.Errorf("escape residue after ansi.Strip at %dx%d", size[0], size[1])
			}
			if foot := ansi.Strip(footer.View().Content); !strings.Contains(foot, "d decisions") {
				t.Errorf("colour=%v %dx%d: footer does not list \"d decisions\":\n%s", colour, size[0], size[1], foot)
			}
			if size[0] == 80 && !strings.Contains(plain, "Tab or d") {
				t.Errorf("colour=%v 80x24: header does not mention d:\n%s", colour, plain)
			}
			for _, view := range []string{plain, ansi.Strip(footer.View().Content)} {
				rows := strings.Split(view, "\n")
				if len(rows) > size[1] {
					t.Errorf("colour=%v %dx%d: view is %d rows", colour, size[0], size[1], len(rows))
				}
				for _, row := range rows {
					if w := ansi.StringWidth(row); w > size[0] {
						t.Errorf("colour=%v %dx%d: row is %d cells wide: %q", colour, size[0], size[1], w, row)
					}
				}
			}
		}
	}
}
