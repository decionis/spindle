package tui

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
)

func (m *model) applyState(msg stateMsg) {
	if msg.err != nil {
		m.gatewayOffline = true
		m.cancelMedia()
		return
	}
	m.gatewayOffline = false
	m.reached = true
	focused := ""
	if m.cursor >= 0 && m.cursor < len(m.state.Messages) {
		focused = m.state.Messages[m.cursor].Key()
	}
	known := map[string]bool{}
	for _, item := range m.state.Messages {
		known[item.Key()] = true
	}
	if len(known) > 0 && (m.pane != 0 || !m.liveFollow || m.decisionInput() || m.overlay != "") {
		for _, item := range msg.state.Messages {
			// Your own messages, including the gateway's echoes of decisions
			// and replies saved here, are never unread.
			own := msg.state.Nick != "" && strings.EqualFold(item.Author, msg.state.Nick)
			if !known[item.Key()] && !own {
				m.unread++
				if m.unreadItems == nil {
					m.unreadItems = map[string]bool{}
				}
				m.unreadItems[item.Key()] = true
			}
		}
	}
	// A response may race a snapshot that was requested before the send. Keep
	// confirmed receipts visible until a current snapshot includes them.
	unseen := []domain.Message{}
	for _, item := range m.confirmedMessages {
		if !slices.ContainsFunc(msg.state.Messages, func(other domain.Message) bool { return other.Key() == item.Key() }) {
			unseen = append(unseen, item)
			msg.state.Messages = append(append([]domain.Message(nil), msg.state.Messages...), item)
		}
	}
	m.confirmedMessages = unseen
	replies := []domain.Article{}
	for _, reply := range m.confirmedReplies {
		if snapshotHasArticle(msg.state.Threads, reply.ID) {
			continue
		}
		replies = append(replies, reply)
		for i, thread := range msg.state.Threads {
			if len(reply.References) > 0 && thread.Root.ID == reply.References[0] {
				msg.state.Threads = append([]domain.Thread(nil), msg.state.Threads...)
				msg.state.Threads[i].Replies = append(append([]domain.Article(nil), thread.Replies...), reply)
				break
			}
		}
	}
	m.confirmedReplies = replies
	if m.queuedID != "" && snapshotHasArticle(msg.state.Threads, m.queuedID) {
		if strings.HasPrefix(m.notice, "Queued for this workspace.") {
			m.flash("Reply saved on the original decision.")
			if m.queuedMode == "resurrect" {
				m.flash("Decision saved. Original context attached.")
			}
		}
		m.queuedID, m.queuedMode = "", ""
	}
	activeID := ""
	if thread := m.active(); thread != nil {
		activeID = thread.Root.ID
	}
	if m.mode == "reply" && m.replyTarget != "" {
		activeID = m.replyTarget
	}
	if m.pendingActive != "" {
		activeID = m.pendingActive
		if slices.ContainsFunc(msg.state.Threads, func(t domain.Thread) bool { return t.Root.ID == m.pendingActive }) {
			m.pendingActive = ""
		} else {
			for _, thread := range m.state.Threads {
				if thread.Root.ID == m.pendingActive {
					msg.state.Threads = append(append([]domain.Thread(nil), msg.state.Threads...), thread)
					break
				}
			}
		}
	}
	m.state = msg.state
	for _, handoff := range m.state.Handoffs {
		if handoff.ID == m.ticket && (handoff.Status == "revoked" || (!handoff.Time.IsZero() && time.Since(handoff.Time) >= 24*time.Hour)) {
			m.ticket, m.linkURL = "", ""
			m.flash("This handoff has ended. The saved decision is unchanged.")
			if m.overlay == "handoff-link" {
				m.overlay, m.overlayOffset = "handoff-ended", 0
			}
		}
	}
	if err := m.loadDraftFile(); err != nil {
		m.notice = "Draft storage unavailable: " + err.Error()
	}
	m.cursor = max(0, min(m.cursor, len(m.state.Messages)-1))
	if m.liveFollow && m.pane == 0 && !m.decisionInput() {
		m.cursor, m.liveOffset, m.unread = max(0, len(m.state.Messages)-1), 0, 0
		m.unreadItems = nil
	} else {
		for i, item := range m.state.Messages {
			if item.Key() == focused {
				m.cursor = i
				break
			}
		}
	}
	m.threadCursor = max(0, min(m.threadCursor, len(m.filteredThreads())-1))
	for i, thread := range m.filteredThreads() {
		if thread.Root.ID == activeID {
			m.threadCursor = i
			break
		}
	}
	if m.overlay == "media" && m.mediaSource != "" {
		refs := m.threadAttachments()
		if m.mediaIndex >= len(refs) || refs[m.mediaIndex].article+"\x00"+refs[m.mediaIndex].ref.AssetID+"\x00"+refs[m.mediaIndex].ref.Hash != m.mediaSource {
			m.cancelMedia()
			m.mediaSource = ""
			m.mediaError = "Attachment changed. Choose an image and preview it again."
		}
	}
}

func (m model) applyAction(msg actionMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyMode = false, ""
	// A draft that was already unconfirmed may have been saved by an earlier
	// attempt, so it stays frozen whatever this attempt reports.
	retrying := m.retrying
	m.retrying = false
	if msg.err == nil && (msg.mode == "resurrect" || msg.mode == "reply" || msg.mode == "phone") {
		var article domain.Article
		if err := json.Unmarshal(msg.body, &article); err != nil || !domain.ValidMessageID(article.ID) {
			msg.err = fmt.Errorf("The archive receipt was incomplete. Retry the unchanged draft.")
			msg.ambiguous = true
		}
	}
	if msg.err == nil && msg.mode == "handoff" {
		var handoff domain.Handoff
		if err := json.Unmarshal(msg.body, &handoff); err != nil || !domain.ValidRequestID(handoff.ID) || handoff.ThreadID != m.overlayTarget {
			msg.err = fmt.Errorf("The handoff receipt was incomplete. Enter retries; Esc returns to the thread.")
		}
	}
	if msg.err == nil && msg.mode == "device-link" {
		var link struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(msg.body, &link)
		parsed, err := url.ParseRequestURI(link.URL)
		if err != nil || parsed.Host == "" || parsed.Scheme != "https" {
			msg.err = fmt.Errorf("The secure phone link was incomplete. Enter retries; Esc returns to the thread.")
		}
	}
	if msg.err != nil {
		if msg.mode == "chat" || msg.mode == "resurrect" || msg.mode == "reply" || msg.mode == "phone" || m.mode != "" {
			m.frozen = msg.ambiguous || retrying
			m.keepDraft()
			if m.mode == "" {
				if draft, ok := m.drafts[m.draftKey]; ok {
					draft.frozen = msg.ambiguous || retrying
					m.drafts[m.draftKey] = draft
				}
			}
		}
		m.notice = msg.err.Error()
		return m, nil
	}
	switch msg.mode {
	case "handoff":
		var h domain.Handoff
		_ = json.Unmarshal(msg.body, &h)
		m.ticket = h.ID
		if m.state.Hosted {
			m.busy, m.busyMode = true, "handoff"
			return m, m.post("/api/device-links", map[string]string{"ticket_id": h.ID}, "device-link")
		}
		m.linkURL = m.url + "/phone?ticket=" + url.QueryEscape(h.ID)
		m.overlay, m.overlayOffset = "handoff-link", 0
		m.flash("Phone simulator ready. Only this decision is shared.")
		return m, nil
	case "device-link":
		var link struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(msg.body, &link)
		m.linkURL = link.URL
		m.overlay, m.overlayOffset, m.notice = "handoff-link", 0, "One-use phone link ready; it expires in 10 minutes."
		return m, nil
	case "forget":
		var result struct {
			Notice  string `json:"notice"`
			Warning string `json:"warning"`
		}
		_ = json.Unmarshal(msg.body, &result)
		m.overlay, m.overlayOffset = "", 0
		m.notice = strings.TrimSpace(result.Notice + " " + result.Warning)
		return m, nil
	case "revoke":
		m.ticket, m.linkURL = "", ""
		m.overlay, m.overlayOffset = "handoff-ended", 0
		m.flash("This handoff has ended. The saved decision is unchanged.")
		return m, nil
	case "export":
		var result struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(msg.body, &result)
		m.exportPath = result.Path
		m.overlay, m.overlayOffset = "export", 0
		m.flash("Exported Markdown on this device.")
		return m, nil
	}
	delete(m.drafts, m.draftKey)
	m.mode, m.buffer, m.frozen = "", "", false
	var result struct {
		State string `json:"state"`
		ID    string `json:"id"`
	}
	_ = json.Unmarshal(msg.body, &result)
	if result.State == "queued" {
		m.queuedID, m.queuedMode = result.ID, msg.mode
		if msg.mode == "resurrect" {
			m.selected, m.selectedContext = map[string]bool{}, nil
		}
		m.notice = "Queued for this workspace. Saving will resume when the archive connects."
		return m, nil
	}
	switch msg.mode {
	case "chat":
		var batch struct {
			Messages []domain.Message `json:"messages"`
		}
		_ = json.Unmarshal(msg.body, &batch)
		if len(batch.Messages) == 0 {
			var item domain.Message
			_ = json.Unmarshal(msg.body, &item)
			if item.ID != "" {
				batch.Messages = []domain.Message{item}
			}
		}
		for _, item := range batch.Messages {
			if !slices.ContainsFunc(m.state.Messages, func(old domain.Message) bool { return old.Key() == item.Key() }) {
				m.state.Messages = append(append([]domain.Message(nil), m.state.Messages...), item)
			}
			m.confirmedMessages = append(m.confirmedMessages, item)
		}
		m.cursor, m.liveFollow, m.liveOffset, m.pane, m.unread = max(0, len(m.state.Messages)-1), true, 0, 0, 0
		m.unreadItems = nil
		m.flash("Message delivered to the live room.")
		if len(batch.Messages) > 1 {
			m.flash(fmt.Sprintf("%d message lines delivered to the live room.", len(batch.Messages)))
		}
	case "resurrect":
		m.selected, m.selectedContext = map[string]bool{}, nil
		m.threadCursor, m.filter, m.detailOffset, m.pane = 0, "", 0, 1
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
		}
		m.flash("Decision saved. Original context attached.")
	case "reply", "phone":
		var reply domain.Article
		_ = json.Unmarshal(msg.body, &reply)
		if domain.ValidMessageID(reply.ID) && len(reply.References) > 0 {
			m.confirmedReplies = append(m.confirmedReplies, reply)
			m.state.Threads = append([]domain.Thread(nil), m.state.Threads...)
			for i, thread := range m.state.Threads {
				if thread.Root.ID == reply.References[0] && !slices.ContainsFunc(thread.Replies, func(a domain.Article) bool { return a.ID == reply.ID }) {
					m.state.Threads[i].Replies = append(append([]domain.Article(nil), thread.Replies...), reply)
				}
			}
		}
		m.flash("Reply saved on the original decision.")
	default:
		m.flash("Saved.")
	}
	return m, nil
}

func snapshotHasArticle(threads []domain.Thread, id string) bool {
	for _, thread := range threads {
		if !thread.MissingRoot && thread.Root.ID == id {
			return true
		}
		for _, reply := range thread.Replies {
			if reply.ID == id {
				return true
			}
		}
	}
	return false
}

func (m model) decisionInput() bool { return m.mode == "title" || m.mode == "summary" }

func (m model) selectionContext() []domain.Message {
	result := []domain.Message{}
	for _, item := range append(append([]domain.Message(nil), m.selectedContext...), m.state.Messages...) {
		if m.selected[item.Key()] && !slices.ContainsFunc(result, func(old domain.Message) bool { return old.Key() == item.Key() }) {
			result = append(result, item)
		}
	}
	slices.SortStableFunc(result, func(a, b domain.Message) int { return a.Time.Compare(b.Time) })
	return result
}

func (m model) statusNotice() string {
	if m.gatewayOffline && !m.reached && m.state.WorkspaceID == "" && len(m.state.Messages) == 0 && len(m.state.Threads) == 0 {
		return "No Spindle gateway at " + m.url + " yet. Start one with `spindle demo` in another terminal. Retrying."
	}
	if m.gatewayOffline {
		return "Workspace offline. Reconnecting; cached messages and your draft are kept."
	}
	notice := m.notice
	if m.flashExpired() {
		notice = ""
	}
	if notice != "" && !strings.HasPrefix(notice, "Decision saved.") && !strings.HasPrefix(notice, "Reply saved") && !strings.HasPrefix(notice, "Queued for this workspace.") {
		return notice
	}
	if len(m.state.Pending) > 0 {
		queued, checking, failed, original := 0, 0, 0, 0
		for _, op := range m.state.Pending {
			if op.NeedsOriginal {
				original++
			} else if op.State == "failed" {
				failed++
			} else if op.State == "uncertain" || op.State == "posting" {
				checking++
			} else {
				queued++
			}
		}
		parts := []string{}
		for _, part := range []struct {
			count int
			label string
		}{{queued, "queued"}, {checking, "checking whether saved"}, {failed, "failed"}, {original, "need the original article"}} {
			if part.count > 0 {
				parts = append(parts, fmt.Sprintf("%d %s", part.count, part.label))
			}
		}
		return "Drafts kept: " + strings.Join(parts, " · ") + ". Recovery: /app"
	}
	if m.state.PendingDeliveries > 0 {
		return fmt.Sprintf("Saved; room update pending (%d). The archive has your decision.", m.state.PendingDeliveries)
	}
	if notice != "" {
		return notice
	}
	if !m.state.IRCOnline {
		return "Live room offline; reconnecting. You can keep writing a draft."
	}
	if !m.state.NNTPOnline {
		return "Archive offline. Submitted decisions stay queued for this workspace."
	}
	return "Space selects context · ? all keys · q or Ctrl+C exits"
}
