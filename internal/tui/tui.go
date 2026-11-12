package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/workspace"
)

type model struct {
	url                                            string
	client                                         *http.Client
	state                                          workspace.Snapshot
	width, height, cursor, pane, threadCursor      int
	selected                                       map[string]bool
	mode, buffer, title, notice, requestID, ticket string
	filter                                         string // live-search filter for decisions pane
	busy                                           bool
}
type stateMsg struct {
	state workspace.Snapshot
	err   error
}
type actionMsg struct {
	mode string
	body []byte
	err  error
}
type tickMsg struct{}

func Run(url string) error {
	m := model{url: strings.TrimRight(url, "/"), client: &http.Client{Timeout: 15 * time.Second}, selected: map[string]bool{}, width: 110, height: 32}
	_, err := tea.NewProgram(m).Run()
	return err
}
func (m model) Init() tea.Cmd { return m.fetch() }
func (m model) fetch() tea.Cmd {
	return func() tea.Msg {
		var s workspace.Snapshot
		r, err := m.client.Get(m.url + "/api/state")
		if err != nil {
			return stateMsg{err: err}
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return stateMsg{err: fmt.Errorf("workspace returned %s", r.Status)}
		}
		err = json.NewDecoder(r.Body).Decode(&s)
		return stateMsg{state: s, err: err}
	}
}
func (m model) post(path string, body any, mode string) tea.Cmd {
	return func() tea.Msg {
		b, err := json.Marshal(body)
		if err != nil {
			return actionMsg{mode: mode, err: err}
		}
		r, err := http.NewRequest("POST", m.url+path, bytes.NewReader(b))
		if err != nil {
			return actionMsg{mode: mode, err: err}
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Spindle-Client", "1")
		res, err := m.client.Do(r)
		if err != nil {
			return actionMsg{mode: mode, err: err}
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if res.StatusCode >= 400 {
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(raw, &failure)
			err = fmt.Errorf("%s", failure.Error)
		}
		return actionMsg{mode: mode, body: raw, err: err}
	}
}

func (m model) active() *domain.Thread {
	if len(m.state.Threads) == 0 {
		return nil
	}
	i := min(m.threadCursor, len(m.state.Threads)-1)
	return &m.state.Threads[i]
}
func (m *model) input(mode string) {
	m.mode = mode
	m.buffer = ""
	m.requestID = domain.NewID()
	m.notice = ""
}

func (m model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		return m, m.fetch()
	case stateMsg:
		if msg.err != nil {
			m.notice = "Workspace offline. Reconnecting; your unsent text is retained."
		} else {
			m.state = msg.state
			m.cursor = min(m.cursor, max(0, len(m.state.Messages)-1))
			m.threadCursor = min(m.threadCursor, max(0, len(m.state.Threads)-1))
			for id := range m.selected {
				exists := false
				for _, item := range m.state.Messages {
					if item.ID == id {
						exists = true
					}
				}
				if !exists {
					delete(m.selected, id)
				}
			}
		}
		return m, tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
	case actionMsg:
		m.busy = false
		if msg.err != nil {
			m.notice = msg.err.Error()
			return m, nil
		}
		m.mode, m.buffer = "", ""
		m.notice = "Saved. Protocol acknowledgement received."
		if msg.mode == "resurrect" {
			m.selected = map[string]bool{}
			m.threadCursor = 0
			m.pane = 1
			m.notice = "Decision resurrected. Original source messages are attached."
		}
		if msg.mode == "handoff" {
			var h domain.Handoff
			_ = json.Unmarshal(msg.body, &h)
			m.ticket = h.ID
			m.notice = "Phone simulator: " + m.url + "/phone?ticket=" + h.ID + " | p to reply here"
		}
		return m, nil
	case tea.PasteMsg:
		if m.mode != "" && !m.busy {
			paste := strings.ReplaceAll(domain.Clean(msg.Content), "\n", " ")
			if len(m.buffer)+len(paste) <= 4000 {
				m.buffer += paste
				m.requestID = domain.NewID()
			}
		}
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.busy {
			return m, nil
		}
		if m.mode != "" {
			switch key {
			case "esc":
				m.mode, m.buffer = "", ""
			case "backspace":
				r := []rune(m.buffer)
				if len(r) > 0 {
					m.buffer = string(r[:len(r)-1])
					m.requestID = domain.NewID()
				}
			case "enter":
				if strings.TrimSpace(m.buffer) == "" {
					if m.mode == "search" {
						m.filter = ""
						m.mode, m.buffer = "", ""
						return m, nil
					}
					return m, nil
				}
				switch m.mode {
				case "search":
					m.filter = m.buffer
					m.mode, m.buffer = "", ""
					return m, nil
				case "title":
					m.title = m.buffer
					m.input("summary")
					return m, nil
				case "summary":
					ids := []string{}
					for id := range m.selected {
						ids = append(ids, id)
					}
					m.busy = true
					return m, m.post("/api/resurrect", map[string]any{"operation_id": m.requestID, "message_ids": ids, "title": m.title, "summary": m.buffer}, "resurrect")
				case "chat":
					m.busy = true
					return m, m.post("/api/messages", map[string]string{"text": m.buffer, "request_id": m.requestID}, "chat")
				case "reply":
					if t := m.active(); t != nil {
						m.busy = true
						return m, m.post("/api/replies", map[string]string{"thread_id": t.Root.ID, "text": m.buffer, "request_id": m.requestID}, "reply")
					}
				case "phone":
					m.busy = true
					return m, m.post("/api/handoff/reply", map[string]string{"ticket_id": m.ticket, "text": m.buffer, "request_id": m.requestID}, "phone")
				}
			default:
				if text := msg.Key().Text; text != "" && len(m.buffer)+len(text) <= 4000 {
					m.buffer += domain.Clean(text)
					m.requestID = domain.NewID()
				}
			}
			return m, nil
		}
		switch key {
		case "q":
			return m, tea.Quit
		case "tab":
			m.pane = 1 - m.pane
		case "down", "j":
			if m.pane == 0 {
				m.cursor = min(m.cursor+1, len(m.state.Messages)-1)
			} else {
				m.threadCursor = min(m.threadCursor+1, max(0, len(m.state.Threads)-1))
			}
		case "up", "k":
			if m.pane == 0 {
				m.cursor = max(0, m.cursor-1)
			} else {
				m.threadCursor = max(0, m.threadCursor-1)
			}
		case "space", " ":
			if m.pane == 0 && m.cursor >= 0 && m.cursor < len(m.state.Messages) {
				id := m.state.Messages[m.cursor].ID
				if m.selected[id] {
					delete(m.selected, id)
				} else if len(m.selected) < 12 {
					m.selected[id] = true
				}
			}
		case "c":
			m.input("chat")
		case "r":
			if len(m.selected) == 0 {
				m.notice = "Select 1-12 messages with Space, then press r."
			} else {
				m.input("title")
			}
		case "a":
			if m.active() != nil {
				m.input("reply")
			}
		case "h":
			if t := m.active(); t != nil {
				m.busy = true
				return m, m.post("/api/handoff", map[string]string{"thread_id": t.Root.ID}, "handoff")
			}
		case "p":
			if m.ticket != "" {
				m.input("phone")
			} else {
				m.notice = "Press h on a decision to create a local phone handoff."
			}
		case "esc":
			m.selected = map[string]bool{}
			m.filter = ""
		case "/":
			m.input("search")
		}
	}
	return m, nil
}

func color(hex string) lipgloss.Style {
	s := lipgloss.NewStyle()
	if os.Getenv("NO_COLOR") == "" {
		s = s.Foreground(lipgloss.Color(hex))
	}
	return s
}

var green = color("#c3f58a")
var muted = color("#a0aeaa")
var violet = color("#c8b8ee")

func box(content string, width, height int, active bool) string {
	s := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2).Width(width - 2).Height(height - 2).MaxHeight(height)
	if os.Getenv("NO_COLOR") == "" {
		if active {
			s = s.BorderForeground(lipgloss.Color("#9ab476"))
		} else {
			s = s.BorderForeground(lipgloss.Color("#344747"))
		}
	}
	return s.Render(content)
}
func wrap(text string, width int) string {
	return lipgloss.NewStyle().Width(max(10, width)).Render(domain.Clean(text))
}

func (m model) live(width, height int) string {
	var b strings.Builder
	b.WriteString(green.Render("# build-room") + muted.Render("  /  LIVE IRC") + "\n\n")
	if len(m.state.Messages) == 0 {
		b.WriteString(muted.Render("The room is ready. Press c to start."))
		return b.String()
	}
	// Select a window ending just after the focused message, so navigation keeps
	// the current source in view even on a small SSH terminal.
	start := max(0, m.cursor-2)
	rows := 2
	for i := start; i < len(m.state.Messages); i++ {
		msg := m.state.Messages[i]
		prefix := "  [ ] "
		if m.selected[msg.ID] {
			prefix = "  [x] "
		}
		if i == m.cursor {
			prefix = "> " + prefix[2:]
		}
		head := prefix + msg.Author + "  " + msg.Time.Local().Format("15:04")
		text := wrap(msg.Text, width-10)
		needed := strings.Count(text, "\n") + 4
		if rows+needed > height-3 && i > m.cursor {
			break
		}
		if i == m.cursor {
			b.WriteString(green.Render(head))
		} else {
			b.WriteString(muted.Render(head))
		}
		b.WriteString("\n" + text + "\n\n")
		rows += needed
	}
	return b.String()
}

func (m model) memory(width, height int) string {
	var b strings.Builder
	filterLabel := ""
	if m.filter != "" {
		filterLabel = "  /  filter: " + m.filter
	}
	b.WriteString(violet.Render("DECISIONS") + muted.Render(fmt.Sprintf("  /  NNTP · %d%s", len(m.state.Threads), filterLabel)) + "\n\n")

	// Apply filter to decide which thread to show.
	threads := m.state.Threads
	if m.filter != "" {
		low := strings.ToLower(m.filter)
		filtered := make([]domain.Thread, 0, len(threads))
		for _, th := range threads {
			if strings.Contains(strings.ToLower(th.Root.Subject), low) ||
				strings.Contains(strings.ToLower(th.Root.Body), low) {
				filtered = append(filtered, th)
			}
		}
		threads = filtered
	}
	if len(threads) == 0 {
		if m.filter != "" {
			b.WriteString(muted.Render("No decisions match \"" + m.filter + "\".\nPress Esc to clear the filter."))
		} else {
			b.WriteString("Good conversations\ndeserve a second life.\n\n" + muted.Render("Select a few messages in the live room.\nPress r to write the decision.\n\nThe original context stays attached."))
		}
		return b.String()
	}
	idx := min(m.threadCursor, len(threads)-1)
	t := &threads[idx]
	b.WriteString(green.Bold(true).Render(wrap(t.Root.Subject, width-8)) + "\n\n")
	decision := strings.Split(t.Root.Body, "\n\n--- Context from ")[0]
	b.WriteString(wrap(decision, width-8) + "\n\n")
	b.WriteString(muted.Render(fmt.Sprintf("%d original messages · %d replies", len(t.Root.SourceIDs), len(t.Replies))) + "\n")
	for _, reply := range t.Replies {
		b.WriteString("\n" + violet.Render(reply.Author+" / "+reply.Origin) + "\n" + wrap(reply.Body, width-8) + "\n")
	}
	b.WriteString("\n" + muted.Render("a reply   h handoff   p phone simulator"))
	return b.String()
}

func (m model) View() tea.View {
	if m.width < 64 || m.height < 18 {
		v := tea.NewView("Spindle needs at least 64 × 18 cells.\nResize the terminal or open " + m.url + "/app\nCtrl+C to exit.")
		v.AltScreen = true
		return v
	}
	header := green.Bold(true).Render("spindle") + "  " + muted.Render("A room with a memory.") + "\n"
	live, news := "offline", "offline"
	if m.state.IRCOnline {
		live = "connected"
	}
	if m.state.NNTPOnline {
		news = "connected"
	}
	label := "EXTERNAL ENDPOINTS"
	if m.state.Lab {
		label = "LOCAL PROTOCOL LAB · fictional sample team"
	}
	header += muted.Render(label+"  |  IRC "+live+"  NNTP "+news) + "\n\n"
	height := max(8, m.height-10)
	var panels string
	if m.width >= 110 {
		left := (m.width - 3) / 2
		right := m.width - left - 3
		panels = lipgloss.JoinHorizontal(lipgloss.Top, box(m.live(left, height), left, height, m.pane == 0), " ", box(m.memory(right, height), right, height, m.pane == 1))
	} else {
		if m.pane == 0 {
			panels = box(m.live(m.width-2, height), m.width-2, height, true)
		} else {
			panels = box(m.memory(m.width-2, height), m.width-2, height, true)
		}
	}
	footer := fmt.Sprintf("%d selected  |  j/k move · Space select · Tab pane · c chat · r resurrect · a reply · / search · q quit", len(m.selected))
	if m.mode != "" {
		labels := map[string]string{"chat": "Message", "title": "Decision title", "summary": "Decision and why", "reply": "Reply to decision", "phone": "Phone simulator reply", "search": "Filter decisions"}
		footer = green.Render(labels[m.mode]+" > ") + m.buffer + "█\n" + muted.Render("Enter to continue · Esc to cancel")
	}
	if m.busy {
		footer = muted.Render("Waiting for protocol acknowledgement…")
	}
	notice := m.notice
	if notice == "" {
		notice = m.state.Notice
	}
	if notice == "" {
		notice = "Browser workspace: " + m.url + "/app"
	}
	view := tea.NewView(header + panels + "\n" + wrap(footer, m.width-2) + "\n" + muted.Render(wrap(notice, m.width-2)))
	view.AltScreen = true
	return view
}
