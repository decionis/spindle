package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"
	"spindle.local/spindle/internal/domain"
)

func (m *model) insertText(text string) {
	text = domain.Clean(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\t", "  "))
	if m.mode == "title" || m.mode == "search" {
		text = strings.ReplaceAll(text, "\n", " ")
	}
	if len(m.buffer)+len(text) > 4000 {
		m.notice = "This draft is full. Shorten it before adding more text."
		return
	}
	m.inputCursor = max(0, min(m.inputCursor, len(m.buffer)))
	m.buffer = m.buffer[:m.inputCursor] + text + m.buffer[m.inputCursor:]
	m.inputCursor += len(text)
	m.notice = ""
}

func (m *model) moveInput(direction int) {
	boundaries := []int{0}
	graphemes := uniseg.NewGraphemes(m.buffer)
	for graphemes.Next() {
		_, end := graphemes.Positions()
		boundaries = append(boundaries, end)
	}
	if direction < 0 {
		for i := len(boundaries) - 1; i >= 0; i-- {
			if boundaries[i] < m.inputCursor {
				m.inputCursor = boundaries[i]
				return
			}
		}
	} else {
		for _, at := range boundaries {
			if at > m.inputCursor {
				m.inputCursor = at
				return
			}
		}
	}
}

// wordEdge returns the nearest word boundary before (direction < 0) or after
// the cursor. Words are runs of grapheme clusters that do not start with a
// Unicode space; the scan skips spaces first, then the word.
func (m *model) wordEdge(direction int) int {
	type cluster struct {
		start, end int
		space      bool
	}
	clusters := []cluster{}
	graphemes := uniseg.NewGraphemes(m.buffer)
	for graphemes.Next() {
		start, end := graphemes.Positions()
		r := []rune(graphemes.Str())[0]
		clusters = append(clusters, cluster{start, end, unicode.IsSpace(r)})
	}
	at := max(0, min(m.inputCursor, len(m.buffer)))
	edge := at
	inWord := false
	if direction < 0 {
		for i := len(clusters) - 1; i >= 0; i-- {
			c := clusters[i]
			if c.end > at {
				continue
			}
			if c.space && inWord {
				break
			}
			inWord = inWord || !c.space
			edge = c.start
		}
		return edge
	}
	for _, c := range clusters {
		if c.start < at {
			continue
		}
		if c.space && inWord {
			break
		}
		inWord = inWord || !c.space
		edge = c.end
	}
	return edge
}

func (m *model) moveInputLine(direction int) {
	at := max(0, min(m.inputCursor, len(m.buffer)))
	start := strings.LastIndex(m.buffer[:at], "\n") + 1
	column := uniseg.GraphemeClusterCount(m.buffer[start:at])
	lineEnd := len(m.buffer)
	if direction < 0 {
		if start == 0 {
			return
		}
		end := start - 1
		start = strings.LastIndex(m.buffer[:end], "\n") + 1
		lineEnd = end
	} else {
		next := strings.Index(m.buffer[at:], "\n")
		if next < 0 {
			return
		}
		start = at + next + 1
		lineEnd = start + len(strings.SplitN(m.buffer[start:], "\n", 2)[0])
	}
	m.inputCursor = start
	graphemes := uniseg.NewGraphemes(m.buffer[start:lineEnd])
	for i := 0; i < column && graphemes.Next(); i++ {
		_, end := graphemes.Positions()
		m.inputCursor = start + end
	}
}

func (m *model) switchDecisionField() {
	if m.mode == "title" {
		m.title = m.buffer
		m.mode, m.buffer = "summary", m.summary
	} else {
		m.summary = m.buffer
		m.mode, m.buffer = "title", m.title
	}
	m.inputCursor = len(m.buffer)
}

func (m model) editKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.frozen {
		switch key {
		case "enter", "esc", "ctrl+x", "left", "right", "home", "end", "ctrl+a", "ctrl+e", "alt+left", "alt+right", "alt+b", "alt+f", "ctrl+left", "ctrl+right", "ctrl+home", "ctrl+end", "up", "down", "pgup", "pgdown":
		default:
			m.notice = "The submitted draft is unchanged. Enter checks its receipt; Esc keeps it."
			return m, nil
		}
	}
	switch key {
	case "esc":
		if m.mode == "search" {
			m.filter, m.notice = m.prevFilter, ""
			m.threadCursor, m.detailOffset = 0, 0
		} else {
			m.keepDraft()
			m.flash(draftKeptNotice(m.draftKey))
		}
		m.mode, m.buffer, m.pane = "", "", m.returnPane
	case "ctrl+o":
		if m.decisionInput() || m.mode == "reply" {
			if len(m.attachments) >= domain.MaxAttachments {
				m.notice = "Attach at most 10 images."
				return m, nil
			}
			m.overlay = "attach-input"
			m.attachPath = ""
			m.attachAlt = ""
			m.attachAltField = false
			m.mediaError = ""
		}
	case "ctrl+r":
		if m.decisionInput() || m.mode == "reply" {
			if len(m.attachments) >= domain.MaxAttachments {
				m.notice = "Attach at most 10 images or recordings."
				return m, nil
			}
			return m.openRecordingList()
		}
	case "ctrl+k":
		if len(m.attachments) > 0 {
			last := m.attachments[len(m.attachments)-1]
			m.attachments = m.attachments[:len(m.attachments)-1]
			m.flash("Last image removed from this draft.")
			if last.IsRecording() {
				m.flash("Last recording removed from this draft.")
			}
		}
	case "ctrl+x":
		delete(m.drafts, m.draftKey)
		m.mode, m.buffer, m.pane = "", "", m.returnPane
		m.flash("Draft discarded.")
	case "left":
		m.moveInput(-1)
	case "right":
		m.moveInput(1)
	case "up":
		m.moveInputLine(-1)
	case "down":
		m.moveInputLine(1)
	case "home":
		m.inputCursor = strings.LastIndex(m.buffer[:m.inputCursor], "\n") + 1
	case "end":
		if end := strings.Index(m.buffer[m.inputCursor:], "\n"); end >= 0 {
			m.inputCursor += end
		} else {
			m.inputCursor = len(m.buffer)
		}
	case "ctrl+a":
		m.inputCursor = strings.LastIndex(m.buffer[:m.inputCursor], "\n") + 1
	case "ctrl+e":
		if end := strings.Index(m.buffer[m.inputCursor:], "\n"); end >= 0 {
			m.inputCursor += end
		} else {
			m.inputCursor = len(m.buffer)
		}
	case "alt+left", "ctrl+left", "alt+b":
		m.inputCursor = m.wordEdge(-1)
	case "alt+right", "ctrl+right", "alt+f":
		m.inputCursor = m.wordEdge(1)
	case "ctrl+w", "alt+backspace":
		start := m.wordEdge(-1)
		m.buffer = m.buffer[:start] + m.buffer[m.inputCursor:]
		m.inputCursor = start
	case "ctrl+u":
		start := strings.LastIndex(m.buffer[:m.inputCursor], "\n") + 1
		m.buffer = m.buffer[:start] + m.buffer[m.inputCursor:]
		m.inputCursor = start
	case "ctrl+home":
		m.inputCursor = 0
	case "ctrl+end":
		m.inputCursor = len(m.buffer)
	case "backspace":
		end := m.inputCursor
		m.moveInput(-1)
		m.buffer = m.buffer[:m.inputCursor] + m.buffer[end:]
	case "delete":
		start := m.inputCursor
		m.moveInput(1)
		m.buffer = m.buffer[:start] + m.buffer[m.inputCursor:]
		m.inputCursor = start
	case "tab", "shift+tab":
		if m.decisionInput() {
			m.switchDecisionField()
		}
	case "pgup", "pgdown":
		m.navigate(key)
	case "shift+enter", "alt+enter", "ctrl+j":
		if m.mode != "title" && m.mode != "search" {
			m.insertText("\n")
		}
	case "enter":
		return m.submitInput()
	default:
		if text := msg.Key().Text; text != "" {
			m.insertText(text)
		}
	}
	m.liveFilter()
	return m, nil
}

func (m model) submitInput() (tea.Model, tea.Cmd) {
	if m.mode == "search" {
		m.filter = strings.TrimSpace(m.buffer)
		m.threadCursor, m.pane, m.mode, m.buffer = 0, 1, "", ""
		m.detailOffset = 0
		return m, nil
	}
	if m.gatewayOffline {
		// Nothing can reach the gateway; keep the draft editable instead of
		// sending a request that would freeze it as unconfirmed.
		m.notice = "Offline. Your draft is kept; Enter sends it once the workspace reconnects."
		return m, nil
	}
	limit := 4000
	if m.mode == "title" {
		limit = 120
	}
	if err := domain.ValidateText(m.buffer, limit, m.mode != "title"); err != nil {
		m.notice = "Add valid text before continuing."
		if len(m.buffer) > limit {
			m.notice = "This " + map[bool]string{true: "title", false: "draft"}[m.mode == "title"] + " is too long; shorten it before saving."
		}
		return m, nil
	}
	if m.mode == "title" {
		m.switchDecisionField()
		return m, nil
	}
	var command tea.Cmd
	switch m.mode {
	case "summary":
		if err := domain.ValidateText(m.title, 120, false); err != nil {
			m.notice = "Add a short title before saving. Tab returns to the title."
			return m, nil
		}
		body := map[string]any{"operation_id": m.requestID, "title": m.title, "summary": m.buffer}
		if m.sourceEvents {
			body["source_event_ids"] = m.sourceIDs
		} else {
			body["message_ids"] = m.sourceIDs
		}
		if len(m.attachments) > 0 {
			body["attachment_ids"] = m.attachmentIDs()
		}
		command = m.post("/api/resurrect", body, "resurrect")
	case "chat":
		lines, err := chatLines(m.buffer)
		if err != nil {
			m.notice = err.Error()
			return m, nil
		}
		command = m.sendChat(lines)
	case "reply":
		if m.replyTarget == "" {
			m.notice = "Choose a decision before replying."
			return m, nil
		}
		body := map[string]any{"thread_id": m.replyTarget, "text": m.buffer, "request_id": m.requestID}
		if m.replyParent != "" && m.replyParent != m.replyTarget {
			body["parent"] = m.replyParent
		}
		if len(m.attachments) > 0 {
			body["attachment_ids"] = m.attachmentIDs()
		}
		command = m.post("/api/replies", body, "reply")
	case "phone":
		if m.ticket == "" || m.replyTarget != m.ticket {
			m.notice = "This handoff has ended. Esc keeps your draft; a replies on the saved decision."
			return m, nil
		}
		command = m.post("/api/handoff/reply", map[string]string{"ticket_id": m.replyTarget, "text": m.buffer, "request_id": m.requestID}, "phone")
	}
	m.retrying = m.frozen
	m.busy, m.frozen, m.busyMode = true, true, m.mode
	m.notice = ""
	return m, command
}

func chatLines(text string) ([]string, error) {
	lines := []string{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err := domain.ValidateText(line, 360, false); err != nil {
			return nil, fmt.Errorf("Message line %d is too long or contains unsupported text. Shorten that line before sending.", len(lines)+1)
		}
		lines = append(lines, line)
	}
	if len(lines) > 12 {
		return nil, fmt.Errorf("Send at most 12 non-empty lines at a time.")
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("Write a message before sending.")
	}
	return lines, nil
}

func chatLineID(request string, index int) string {
	if index == 0 {
		return request
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00chat-line\x00%d", request, index)))
	return hex.EncodeToString(sum[:16])
}

// IRC has one PRIVMSG per line. Keep every line's retry identity and the full
// composer until the entire explicit multiline send has been acknowledged.
func (m model) sendChat(lines []string) tea.Cmd {
	return func() tea.Msg {
		messages := []domain.Message{}
		for i, line := range lines {
			result := m.post("/api/messages", map[string]string{"text": line, "request_id": chatLineID(m.requestID, i)}, "chat")().(actionMsg)
			if i == 0 && errors.Is(result.err, errNotSent) {
				return result
			}
			if result.err != nil {
				result.ambiguous = result.ambiguous || i > 0
				result.err = fmt.Errorf("Line %d was not confirmed: %w. Your full draft is kept.", i+1, result.err)
				return result
			}
			var item domain.Message
			if err := json.Unmarshal(result.body, &item); err != nil || item.ID == "" {
				return actionMsg{mode: "chat", ambiguous: true, err: fmt.Errorf("The message receipt was incomplete. Retry the unchanged draft.")}
			}
			messages = append(messages, item)
		}
		body, _ := json.Marshal(struct {
			Messages []domain.Message `json:"messages"`
		}{messages})
		return actionMsg{mode: "chat", body: body}
	}
}
