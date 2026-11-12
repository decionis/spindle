package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/client"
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
	drafts                                         map[string]inputDraft
	draftKey, replyTarget                          string
	pendingActive                                  string
	sourceIDs                                      []string
	showSources                                    bool
	draftPath                                      string
	draftWriter                                    *draftWriter
	draftLoadErr                                   error
	draftRevision                                  uint64
	frozen                                         bool
	unread                                         int
	detailOffset                                   int
}
type inputDraft struct {
	mode, buffer, title, requestID, target string
	sources                                []string
	frozen                                 bool
}
type stateMsg struct {
	state workspace.Snapshot
	err   error
}
type actionMsg struct {
	mode      string
	body      []byte
	err       error
	ambiguous bool
}
type tickMsg struct{}

func Run(url string) error {
	return RunWithDrafts(url, "")
}
func RunWithDrafts(url, path string) error {
	httpClient, err := client.New(url)
	if err != nil {
		return err
	}
	m := model{url: strings.TrimRight(url, "/"), client: httpClient, selected: map[string]bool{}, width: 110, height: 32, draftPath: path}
	final, err := tea.NewProgram(m).Run()
	if last, ok := final.(model); ok && last.draftWriter != nil {
		last.keepDraft()
		if saveErr := last.draftWriter.save(last.draftRevision+1, last.diskDrafts()); saveErr != nil && err == nil {
			err = saveErr
		}
	}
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
			return actionMsg{mode: mode, err: err, ambiguous: true}
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
		if err == nil && (len(raw) > 1<<20 || !json.Valid(raw)) {
			err = fmt.Errorf("gateway response could not be read; retry the unchanged draft")
		}
		if res.StatusCode >= 400 {
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(raw, &failure)
			if failure.Error == "" {
				failure.Error = "Workspace returned " + res.Status
			}
			err = fmt.Errorf("%s", failure.Error)
		}
		return actionMsg{mode: mode, body: raw, err: err, ambiguous: err != nil && res.StatusCode < 400}
	}
}

func (m model) active() *domain.Thread {
	threads := m.filteredThreads()
	if len(threads) == 0 {
		return nil
	}
	i := max(0, min(m.threadCursor, len(threads)-1))
	return &threads[i]
}

func (m model) filteredThreads() []domain.Thread {
	threads := make([]domain.Thread, 0, len(m.state.Threads))
	query := strings.ToLower(strings.TrimSpace(m.filter))
	for _, thread := range m.state.Threads {
		text := thread.Root.Subject + "\n" + thread.Root.Body
		for _, reply := range thread.Replies {
			text += "\n" + reply.Body
		}
		if strings.Contains(strings.ToLower(text), query) {
			threads = append(threads, thread)
		}
	}
	return threads
}

func (m *model) keepDraft() {
	if m.mode == "" || m.mode == "search" {
		return
	}
	if m.drafts == nil {
		m.drafts = map[string]inputDraft{}
	}
	m.drafts[m.draftKey] = inputDraft{m.mode, m.buffer, m.title, m.requestID, m.replyTarget, append([]string(nil), m.sourceIDs...), m.frozen}
}

func (m *model) input(mode string) {
	m.draftKey = mode
	m.replyTarget = ""
	if mode == "reply" {
		if thread := m.active(); thread != nil {
			m.replyTarget = thread.Root.ID
			m.draftKey += ":" + m.replyTarget
		}
	}
	if mode == "phone" {
		m.replyTarget = m.ticket
		m.draftKey += ":" + m.ticket
	}
	if mode == "title" {
		m.draftKey = "decision"
	}
	if draft, ok := m.drafts[m.draftKey]; ok {
		m.mode, m.buffer, m.title = draft.mode, draft.buffer, draft.title
		m.requestID, m.replyTarget, m.sourceIDs = draft.requestID, draft.target, draft.sources
		m.frozen = draft.frozen
		m.notice = "Draft restored."
		return
	}
	m.mode = mode
	m.frozen = false
	m.buffer = ""
	m.requestID = domain.NewID()
	m.notice = ""
	if mode == "title" {
		m.sourceIDs = nil
		for _, message := range m.state.Messages {
			if m.selected[message.ID] {
				m.sourceIDs = append(m.sourceIDs, message.ID)
			}
		}
	}
}

func (m model) Update(message tea.Msg) (next tea.Model, command tea.Cmd) {
	defer func() {
		switch message.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, actionMsg:
			if updated, ok := next.(model); ok {
				command = updated.persistDraftCommand(command)
				next = updated
			}
		}
	}()
	switch msg := message.(type) {
	case draftSaved:
		if msg.err != nil && msg.revision == m.draftRevision {
			m.notice = "Draft could not be saved on this device: " + msg.err.Error()
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		return m, m.fetch()
	case stateMsg:
		if msg.err != nil {
			m.notice = "Workspace offline. Reconnecting; your unsent text is retained."
		} else {
			focusedSource := ""
			if m.cursor >= 0 && m.cursor < len(m.state.Messages) {
				focusedSource = m.state.Messages[m.cursor].ID
			}
			if m.pane == 1 {
				known := map[string]bool{}
				for _, item := range m.state.Messages {
					known[item.ID] = true
				}
				for _, item := range msg.state.Messages {
					if !known[item.ID] {
						m.unread++
					}
				}
			}
			activeID := ""
			if thread := m.active(); thread != nil {
				activeID = thread.Root.ID
			}
			if m.pendingActive != "" {
				activeID = m.pendingActive
			}
			if strings.HasPrefix(m.notice, "Queued on this device.") || strings.HasPrefix(m.notice, "Workspace offline.") {
				m.notice = ""
			}
			if m.pendingActive != "" {
				found := false
				for _, thread := range msg.state.Threads {
					if thread.Root.ID == m.pendingActive {
						found = true
					}
				}
				if !found {
					for _, thread := range m.state.Threads {
						if thread.Root.ID == m.pendingActive {
							msg.state.Threads = append(append([]domain.Thread{}, msg.state.Threads...), thread)
							break
						}
					}
				}
			}
			m.state = msg.state
			if err := m.loadDraftFile(); err != nil {
				m.notice = "Draft storage unavailable: " + err.Error()
			}
			m.cursor = min(m.cursor, max(0, len(m.state.Messages)-1))
			for i, item := range m.state.Messages {
				if item.ID == focusedSource {
					m.cursor = i
					break
				}
			}
			m.threadCursor = min(m.threadCursor, max(0, len(m.filteredThreads())-1))
			for i, thread := range m.filteredThreads() {
				if thread.Root.ID == activeID {
					m.threadCursor = i
					m.pendingActive = ""
				}
			}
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
			m.frozen = msg.ambiguous
			m.notice = msg.err.Error()
			m.keepDraft()
			return m, nil
		}
		if msg.mode != "handoff" && msg.mode != "device-link" {
			delete(m.drafts, m.draftKey)
		}
		m.mode, m.buffer = "", ""
		m.frozen = false
		m.notice = "Saved. Protocol acknowledgement received."
		if msg.mode == "resurrect" {
			m.selected = map[string]bool{}
			m.threadCursor = 0
			m.filter = ""
			var article domain.Article
			_ = json.Unmarshal(msg.body, &article)
			m.pendingActive = article.ID
			if domain.ValidMessageID(article.ID) {
				threads := []domain.Thread{{Root: article, Replies: []domain.Article{}}}
				for _, thread := range m.state.Threads {
					if thread.Root.ID != article.ID {
						threads = append(threads, thread)
					}
				}
				m.state.Threads = threads
				m.detailOffset = 0
			}
			m.pane = 1
			m.notice = "Decision resurrected. Original source messages are attached."
		}
		if msg.mode == "handoff" {
			var h domain.Handoff
			_ = json.Unmarshal(msg.body, &h)
			m.ticket = h.ID
			if m.state.Hosted {
				m.busy = true
				return m, m.post("/api/device-links", map[string]string{"ticket_id": h.ID}, "device-link")
			}
			m.notice = "Phone simulator: " + m.url + "/phone?ticket=" + h.ID + " | p to reply here"
		}
		if msg.mode == "device-link" {
			var link struct {
				URL string `json:"url"`
			}
			_ = json.Unmarshal(msg.body, &link)
			m.notice = "One-use phone link (10 minutes): " + link.URL
		}
		var result struct {
			State string `json:"state"`
		}
		_ = json.Unmarshal(msg.body, &result)
		if result.State == "queued" {
			m.notice = "Queued on this device. Saving will resume when the archive connects."
		}
		return m, nil
	case tea.PasteMsg:
		if m.mode != "" && !m.busy && !m.frozen {
			paste := strings.ReplaceAll(domain.Clean(msg.Content), "\n", " ")
			if len(m.buffer)+len(paste) <= 4000 {
				m.buffer += paste
			}
		}
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.busy {
			switch key {
			case "tab":
				m.pane = 1 - m.pane
				if m.pane == 0 {
					m.unread = 0
				}
			case "pgdown":
				m.detailOffset += max(1, m.height-16)
			case "pgup":
				m.detailOffset = max(0, m.detailOffset-max(1, m.height-16))
			case "esc":
				m.keepDraft()
				m.mode, m.buffer = "", ""
			case "down", "j":
				if m.mode == "" {
					if m.pane == 0 {
						m.cursor = min(m.cursor+1, max(0, len(m.state.Messages)-1))
					} else {
						m.threadCursor = min(m.threadCursor+1, max(0, len(m.filteredThreads())-1))
					}
				}
			case "up", "k":
				if m.mode == "" {
					if m.pane == 0 {
						m.cursor = max(0, m.cursor-1)
					} else {
						m.threadCursor = max(0, m.threadCursor-1)
					}
				}
			}
			return m, nil
		}
		if m.mode != "" {
			if m.frozen && key != "enter" && key != "esc" && key != "ctrl+x" {
				m.notice = "The submitted draft is unchanged. Enter checks its receipt; Ctrl+X starts over."
				return m, nil
			}
			switch key {
			case "esc":
				m.keepDraft()
				m.mode, m.buffer = "", ""
				m.notice = "Draft kept. Open the same composer to continue."
			case "ctrl+x":
				delete(m.drafts, m.draftKey)
				m.mode, m.buffer = "", ""
				m.notice = "Draft discarded."
			case "backspace":
				r := []rune(m.buffer)
				if len(r) > 0 {
					m.buffer = string(r[:len(r)-1])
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
					m.threadCursor, m.pane = 0, 1
					m.mode, m.buffer = "", ""
					return m, nil
				case "title":
					m.title = m.buffer
					m.mode, m.buffer = "summary", ""
					return m, nil
				case "summary":
					m.busy = true
					m.frozen = true
					return m, m.post("/api/resurrect", map[string]any{"operation_id": m.requestID, "message_ids": m.sourceIDs, "title": m.title, "summary": m.buffer}, "resurrect")
				case "chat":
					m.busy = true
					m.frozen = true
					return m, m.post("/api/messages", map[string]string{"text": m.buffer, "request_id": m.requestID}, "chat")
				case "reply":
					if m.replyTarget != "" {
						m.busy = true
						m.frozen = true
						return m, m.post("/api/replies", map[string]string{"thread_id": m.replyTarget, "text": m.buffer, "request_id": m.requestID}, "reply")
					}
				case "phone":
					m.busy = true
					m.frozen = true
					return m, m.post("/api/handoff/reply", map[string]string{"ticket_id": m.replyTarget, "text": m.buffer, "request_id": m.requestID}, "phone")
				}
			default:
				if text := msg.Key().Text; text != "" && len(m.buffer)+len(text) <= 4000 {
					m.buffer += domain.Clean(text)
				}
			}
			return m, nil
		}
		switch key {
		case "q":
			return m, tea.Quit
		case "tab":
			m.pane = 1 - m.pane
			if m.pane == 0 {
				m.unread = 0
			}
		case "down", "j":
			if m.pane == 0 {
				m.cursor = min(m.cursor+1, max(0, len(m.state.Messages)-1))
			} else {
				m.threadCursor = min(m.threadCursor+1, max(0, len(m.filteredThreads())-1))
				m.detailOffset = 0
			}
		case "up", "k":
			if m.pane == 0 {
				m.cursor = max(0, m.cursor-1)
			} else {
				m.threadCursor = max(0, m.threadCursor-1)
				m.detailOffset = 0
			}
		case "pgdown":
			m.detailOffset += max(1, m.height-16)
		case "pgup":
			m.detailOffset = max(0, m.detailOffset-max(1, m.height-16))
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
			if len(m.selected) == 0 && m.drafts["decision"].mode == "" {
				m.notice = "Select 1-12 messages with Space, then press r."
			} else {
				m.input("title")
			}
		case "a":
			if m.active() != nil && !m.active().MissingRoot {
				m.input("reply")
			}
		case "h":
			if t := m.active(); t != nil && !t.MissingRoot {
				m.busy = true
				return m, m.post("/api/handoff", map[string]string{"thread_id": t.Root.ID}, "handoff")
			}
		case "p":
			if m.ticket != "" && !m.state.Hosted {
				m.input("phone")
			} else {
				m.notice = "Press h on a decision to create a local phone handoff."
			}
		case "s":
			m.showSources = !m.showSources
		case "e":
			if thread := m.active(); thread != nil {
				m.notice = "Export: " + m.url + "/api/export?id=" + url.QueryEscape(thread.Root.ID)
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

func box(content string, width, height int, active bool, padding ...int) string {
	border := lipgloss.RoundedBorder()
	if asciiMode() {
		border = lipgloss.ASCIIBorder()
	}
	horizontal := 2
	if len(padding) > 0 {
		horizontal = padding[0]
	}
	s := lipgloss.NewStyle().Border(border).Padding(1, horizontal).Width(width - 2).Height(height - 2).MaxHeight(height).MaxWidth(width)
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
	focus := ""
	if m.pane == 0 {
		focus = "* "
	}
	b.WriteString(green.Render(focus+"# build-room") + muted.Render(" / LIVE") + "\n\n")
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
		head := prefix + domain.Clean(msg.Author) + "  " + msg.Time.Local().Format("15:04")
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
	focus := ""
	if m.pane == 1 {
		focus = "* "
	}
	b.WriteString(violet.Render(focus+"DECISIONS") + muted.Render(fmt.Sprintf("  /  NNTP · %d%s", len(m.state.Threads), filterLabel)) + "\n\n")

	threads := m.filteredThreads()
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
		b.WriteString("\n" + violet.Render(domain.Clean(reply.Author+" / "+reply.Origin)) + "\n" + wrap(reply.Body, width-8) + "\n")
	}
	if m.showSources {
		parts := strings.SplitN(t.Root.Body, "\n\n--- Context from ", 2)
		if len(parts) == 2 {
			b.WriteString("\n" + muted.Render("ORIGINAL CONVERSATION") + "\n" + wrap(parts[1], width-8))
		}
	}
	if t.MissingRoot {
		b.WriteString("\n" + muted.Render("Original article unavailable; replies retained."))
	} else {
		b.WriteString("\n" + muted.Render("a reply   h handoff   s sources   e export"))
	}
	lines := strings.Split(b.String(), "\n")
	offset := min(m.detailOffset, max(0, len(lines)-max(1, height-5)))
	return strings.Join(lines[offset:], "\n")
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
		label = "LAB / fictional team"
	}
	header += muted.Render(label+" | live "+live+" | archive "+news) + "\n"
	switcher := "View: [LIVE]  decisions"
	if m.pane == 1 {
		switcher = fmt.Sprintf("View: live (%d unread)  [DECISIONS]", m.unread)
	}
	header += switcher + "  | Tab switches view\n\n"
	height := max(8, m.height-7)
	var panels string
	if m.width >= 110 {
		rail := 18
		left := (m.width - rail - 2) / 2
		right := m.width - rail - left - 2
		liveMark, archiveMark := " > ", "   "
		if m.pane == 1 {
			liveMark, archiveMark = "   ", " > "
		}
		navigation := "WORKSPACE\n\n#build-room\n\nVIEWS\n" + liveMark + "Live\n" + archiveMark + "Decisions"
		panels = lipgloss.JoinHorizontal(lipgloss.Top, box(navigation, rail, height, false, 1), " ", box(m.live(left, height), left, height, m.pane == 0), " ", box(m.memory(right, height), right, height, m.pane == 1))
	} else {
		if m.pane == 0 {
			panels = box(m.live(m.width-2, height), m.width-2, height, true)
		} else {
			panels = box(m.memory(m.width-2, height), m.width-2, height, true)
		}
	}
	footer := fmt.Sprintf("%d selected | j/k move · Space select · c chat · r save · a reply · / search · Ctrl+C exit", len(m.selected))
	if m.mode != "" {
		labels := map[string]string{"chat": "Message", "title": "Decision title", "summary": "Decision and why", "reply": "Reply to decision", "phone": "Phone simulator reply", "search": "Filter decisions"}
		preview := ansi.TruncateLeft(m.buffer, max(0, lipgloss.Width(m.buffer)-m.width+28), "…")
		hint := "Enter to continue · Esc keep draft · Ctrl+X discard"
		if m.frozen {
			hint = "Unconfirmed: Enter checks receipt · Esc keep · Ctrl+X discard"
		}
		footer = green.Render(labels[m.mode]+" > ") + preview + "█\n" + muted.Render(hint)
	}
	if m.busy {
		footer = muted.Render("Waiting for protocol acknowledgement…")
	}
	notice := m.notice
	if notice == "" {
		notice = m.state.Notice
	}
	if notice == "" && (len(m.state.Pending) > 0 || m.state.PendingDeliveries > 0) {
		failed, original := 0, 0
		for _, operation := range m.state.Pending {
			if operation.NeedsOriginal {
				original++
			} else if operation.State == "failed" {
				failed++
			}
		}
		notice = fmt.Sprintf("%d queued · %d need original · %d failed · %d announcements pending", len(m.state.Pending)-failed-original, original, failed, m.state.PendingDeliveries)
	}
	if notice == "" {
		notice = "Browser workspace: " + m.url + "/app"
	}
	noticeLines := strings.Split(wrap(notice, m.width-2), "\n")
	if len(noticeLines) > 2 {
		noticeLines = append(noticeLines[:1], ansi.Truncate(noticeLines[1], m.width-5, "...")+"...")
	}
	content := header + panels + "\n" + wrap(footer, m.width-2) + "\n" + muted.Render(strings.Join(noticeLines, "\n"))
	if asciiMode() {
		content = strings.NewReplacer("·", "|", "×", "x", "…", "...", "█", "_", "↗", "^", "→", ">", "↵", "<").Replace(content)
	}
	if os.Getenv("NO_COLOR") != "" {
		content = ansi.Strip(content)
	}
	view := tea.NewView(content)
	view.AltScreen = true
	return view
}

func asciiMode() bool { return os.Getenv("SPINDLE_ASCII") == "1" || os.Getenv("TERM") == "dumb" }
