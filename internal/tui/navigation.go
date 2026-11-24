package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
)

func (m *model) navigate(key string) {
	switch key {
	case "tab":
		m.pane = 1 - m.pane
		if m.pane == 0 && m.liveFollow {
			m.cursor = max(0, len(m.state.Messages)-1)
			m.unread = 0
			m.unreadItems = nil
		}
	case "d":
		// Focus Decisions. Unlike Tab this never goes back, and it changes
		// nothing else: selection, filter, live-follow and unread stay.
		m.pane = 1
	case "down", "j", "up", "k", "home", "end":
		delta := 1
		if key == "up" || key == "k" {
			delta = -1
		}
		if m.pane == 0 {
			index := m.cursor + delta
			if key == "home" {
				index = 0
			}
			if key == "end" {
				index = len(m.state.Messages) - 1
			}
			m.positionLive(index)
			m.liveFollow = m.cursor == len(m.state.Messages)-1
			if m.liveFollow {
				m.clearUnread()
			}
		} else {
			m.threadCursor = max(0, min(m.threadCursor+delta, len(m.filteredThreads())-1))
			if key == "home" {
				m.threadCursor = 0
			}
			if key == "end" {
				m.threadCursor = max(0, len(m.filteredThreads())-1)
			}
			m.detailOffset = 0
			m.replyPick = ""
		}
	case "pgdown", "pgup":
		step := m.liveCapacity()
		switch {
		case m.decisionInput():
			step = m.paneRows(2)
		case m.pane == 1:
			step = m.paneRows(4) // heading, meta, blank above; hint below
		}
		if key == "pgup" {
			step = -step
		}
		if m.decisionInput() {
			m.contextOffset = max(0, m.contextOffset+step)
		} else if m.pane == 1 {
			m.detailOffset = max(0, m.detailOffset+step)
		} else {
			m.scrollLive(step)
		}
	}
}

// clearUnread drops the unread count and the per-message [new] cues.
func (m *model) clearUnread() {
	m.unread = 0
	m.unreadItems = nil
}

// followLatest turns live-follow on, points the cursor at the newest message
// and clears the unread cues. It leaves the selection alone.
func (m *model) followLatest() {
	m.liveFollow, m.liveOffset = true, 0
	m.cursor = max(0, len(m.state.Messages)-1)
	m.clearUnread()
}

func (m model) navigationKey(key string) (tea.Model, tea.Cmd) {
	// A confirmation belongs to the action that produced it; the next key
	// moves on. Errors stay until they are resolved.
	if m.isFlash() {
		m.notice = ""
	}
	m.navigate(key)
	switch key {
	case "q":
		m.cancelMedia()
		return m, tea.Quit
	case "space", " ":
		if m.pane == 0 && m.cursor >= 0 && m.cursor < len(m.state.Messages) {
			item := m.state.Messages[m.cursor]
			if m.selected[item.Key()] {
				delete(m.selected, item.Key())
				m.selectedContext = slices.DeleteFunc(m.selectedContext, func(old domain.Message) bool { return old.Key() == item.Key() })
			} else if len(m.selected) < 12 {
				_, offsets, _, start := m.liveViewport()
				if m.liveFollow && m.cursor < len(offsets) {
					m.liveOffset = start - offsets[m.cursor]
				}
				if m.selected == nil {
					m.selected = map[string]bool{}
				}
				m.selected[item.Key()] = true
				m.selectedContext = append(m.selectedContext, item)
				m.liveFollow = false
			} else {
				m.notice = "12 sources selected. Clear one with Space before adding another."
			}
		}
	case "c":
		// Answer the latest messages: follow the room, keep the selection.
		m.followLatest()
		m.input("chat")
	case "r":
		if len(m.selected) == 0 && m.drafts["decision"].mode == "" {
			m.notice = "Select 1–12 messages with Space, then press r."
		} else {
			m.input("title")
		}
	case "a":
		if t := m.active(); t != nil && !t.MissingRoot {
			m.input("reply")
		} else {
			m.notice = "Select an available decision before replying."
		}
	case "[", "]":
		m.markReply(key == "]")
	case "h":
		if t := m.active(); t != nil && !t.MissingRoot {
			m.overlay, m.overlayTarget, m.overlayTitle, m.overlayOffset = "handoff", t.Root.ID, t.Root.Subject, 0
			m.notice = ""
		} else {
			m.notice = "Select an available decision before creating a handoff."
		}
	case "p":
		if m.ticket != "" && !m.state.Hosted {
			m.input("phone")
		} else {
			m.notice = "Press h on a decision to create a local phone handoff."
		}
	case "m":
		m.cancelMedia()
		m.mediaIndex = 0
		m.mediaError = ""
		refs := m.threadAttachments()
		images, _ := recordingCount(attachmentRefs(refs))
		if len(refs) > 0 && images == 0 {
			// Only recordings: play the first one without an extra step.
			return m.openThreadRecording(refs, 0)
		}
		m.overlay = "media"
	case "s":
		m.showSources = !m.showSources
		m.detailOffset = 0
	case "e":
		if t := m.active(); t != nil && !t.MissingRoot {
			m.overlay, m.overlayTarget, m.overlayTitle, m.exportPath, m.overlayOffset = "export", t.Root.ID, t.Root.Subject, "", 0
			m.busy, m.busyMode = true, "export"
			return m, m.exportThread(t.Root.ID)
		}
		m.notice = "Select an available decision before exporting."
	case "D":
		if t := m.active(); t != nil && !t.MissingRoot {
			m.overlay, m.overlayTarget, m.overlayTitle, m.overlayOffset = "forget", t.Root.ID, t.Root.Subject, 0
			m.notice = ""
		} else {
			m.notice = "Select an available decision before removing it from the workspace."
		}
	case "/":
		m.input("search")
	case "?":
		m.overlay, m.overlayOffset = "help", 0
	case "esc":
		hadSelection, hadFilter := len(m.selected) > 0, m.filter != ""
		m.selected, m.selectedContext = map[string]bool{}, nil
		m.filter = ""
		m.detailOffset, m.liveOffset = 0, 0
		switch {
		case hadSelection && hadFilter:
			m.flash("Selection and search cleared.")
		case hadSelection:
			m.flash("Selection cleared.")
		case hadFilter:
			m.flash("Search cleared.")
		}
	}
	return m, nil
}

func (m model) overlayKey(key string) (tea.Model, tea.Cmd) {
	if key == "esc" || (m.overlay == "help" && (key == "?" || key == "q")) {
		m.cancelMedia()
		m.overlay = ""
		return m, nil
	}
	if key == "pgup" {
		m.overlayOffset = max(0, m.overlayOffset-m.paneRows(2))
	}
	if key == "pgdown" {
		m.overlayOffset += m.paneRows(2)
	}
	if m.busy {
		return m, nil
	}
	switch m.overlay {
	case "media":
		if key == "j" || key == "down" || key == "k" || key == "up" {
			m.cancelMedia()
			delta := 1
			if key == "k" || key == "up" {
				delta = -1
			}
			m.mediaIndex = max(0, min(m.mediaIndex+delta, len(m.threadAttachments())-1))
			m.mediaError = ""
		}
		if key == "enter" {
			if refs := m.threadAttachments(); len(refs) > 0 && refs[max(0, min(m.mediaIndex, len(refs)-1))].ref.IsRecording() {
				return m.openThreadRecording(refs, max(0, min(m.mediaIndex, len(refs)-1)))
			}
			command := m.requestMedia(false)
			return m, command
		}
		if key == "o" {
			if refs := m.threadAttachments(); len(refs) > 0 && refs[max(0, min(m.mediaIndex, len(refs)-1))].ref.IsRecording() {
				m.mediaError = "A terminal recording has no original file to save. Enter plays it privately."
				return m, nil
			}
			command := m.requestMedia(true)
			return m, command
		}
	case "handoff":
		if key == "enter" {
			m.busy, m.busyMode = true, "handoff"
			return m, m.post("/api/handoff", map[string]string{"thread_id": m.overlayTarget}, "handoff")
		}
	case "handoff-link":
		if key == "p" && !m.state.Hosted {
			m.overlay = ""
			m.input("phone")
		}
		if key == "x" && m.ticket != "" {
			m.busy, m.busyMode = true, "revoke"
			return m, m.post("/api/handoff/revoke", map[string]string{"ticket_id": m.ticket}, "revoke")
		}
	case "forget":
		if key == "enter" {
			m.busy, m.busyMode = true, "forget"
			return m, m.post("/api/decisions/forget", map[string]string{"id": m.overlayTarget}, "forget")
		}
	case "export":
		if key == "enter" && m.exportPath == "" {
			m.busy, m.busyMode = true, "export"
			return m, m.exportThread(m.overlayTarget)
		}
	}
	return m, nil
}

// markReply moves the reply mark inside the open thread. "a" then answers the
// marked reply. Before the first reply the mark returns to the decision.
func (m *model) markReply(next bool) {
	thread := m.active()
	if m.pane != 1 || thread == nil || m.showSources || len(thread.Replies) == 0 {
		return
	}
	at := -1
	for i, reply := range thread.Replies {
		if reply.ID == m.replyPick {
			at = i
		}
	}
	if next {
		at = min(at+1, len(thread.Replies)-1)
	} else {
		at--
	}
	m.replyPick = ""
	if at >= 0 {
		m.replyPick = thread.Replies[at].ID
	}
	// Scroll so the marked reply is on screen.
	_, _, archive := m.paneWidths()
	rows := 3 // heading rows above the thread body in memory()
	if m.hasReplyDraft(thread.Root.ID) {
		rows++
	}
	_, starts := m.threadRows(*thread, archive-4, rows)
	capacity := max(1, m.panelHeight()-8)
	switch {
	case at < 0:
		m.detailOffset = 0
	case starts[at] < m.detailOffset || starts[at] >= m.detailOffset+capacity-2:
		m.detailOffset = max(0, starts[at]-1)
	}
}
