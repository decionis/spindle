package tui

import (
	"sort"
	"strings"
)

// keptDraft is one entry of the "drafts kept" list shown while the editor is
// closed.
type keptDraft struct {
	kind   string // chat, decision, reply, phone
	title  string // decision title, for replies
	frozen bool
}

// keptDrafts lists the drafts in m.drafts: chat, decision, replies (in the
// order of the decisions list), then phone replies. Nothing while an editor
// is open, because the draft in the editor is shown by the editor itself.
func (m model) keptDrafts() []keptDraft {
	if m.mode != "" {
		return nil
	}
	var chat, decision, replies, phones []keptDraft
	for key, d := range m.drafts {
		if d.mode == "" {
			continue
		}
		switch {
		case key == "chat":
			chat = append(chat, keptDraft{kind: "chat", frozen: d.frozen})
		case key == "decision":
			decision = append(decision, keptDraft{kind: "decision", frozen: d.frozen})
		case strings.HasPrefix(key, "reply:"):
			replies = append(replies, keptDraft{kind: "reply", title: m.threadTitle(draftRoot(key)), frozen: d.frozen})
		case strings.HasPrefix(key, "phone:"):
			phones = append(phones, keptDraft{kind: "phone", title: key, frozen: d.frozen})
		}
	}
	sort.SliceStable(replies, func(i, j int) bool { return m.threadIndex(replies[i].title) < m.threadIndex(replies[j].title) })
	sort.Slice(phones, func(i, j int) bool { return phones[i].title < phones[j].title })
	return append(append(append(chat, decision...), replies...), phones...)
}

func (m model) threadTitle(id string) string {
	for _, t := range m.state.Threads {
		if t.Root.ID == id {
			return t.Root.Subject
		}
	}
	return ""
}

func (m model) threadIndex(title string) int {
	for i, t := range m.state.Threads {
		if t.Root.Subject == title {
			return i
		}
	}
	return len(m.state.Threads)
}

// hasReplyDraft reports whether the decision with this root ID has a kept
// reply draft.
func (m model) hasReplyDraft(id string) bool {
	if m.mode != "" {
		return false
	}
	for key, d := range m.drafts {
		if d.mode != "" && strings.HasPrefix(key, "reply:") && draftRoot(key) == id {
			return true
		}
	}
	return false
}

// draftRoot is the decision a reply draft belongs to. A reply to a reply
// keeps its own draft under "reply:<root>#<parent>".
func draftRoot(key string) string {
	root, _, _ := strings.Cut(strings.TrimPrefix(key, "reply:"), "#")
	return root
}

// label is the short name used in the header and in notices.
func (d keptDraft) label(titleWidth int) string {
	switch d.kind {
	case "phone":
		return "phone reply"
	case "reply":
		if d.title == "" || titleWidth < 1 {
			return "reply"
		}
		return "reply: " + plainClip(d.title, titleWidth)
	}
	return d.kind
}

// railRows are the DRAFTS rows of the wide layout's left rail, already
// clipped to inner cells. Colour is applied after clipping.
func (m model) railRows(inner int) []string {
	drafts := m.keptDrafts()
	if len(drafts) == 0 {
		return nil
	}
	rows := []string{tone("DRAFTS", mutedColor)}
	for _, d := range drafts {
		prefix := "✎ "
		name := d.label(0)
		if d.kind == "reply" && d.title != "" {
			name = "reply: "
		}
		suffix := ""
		if d.frozen {
			for _, option := range []string{" (unconfirmed)", " (unconf.)", " !"} {
				if len([]rune(prefix+name+option)) <= inner {
					suffix = option
					break
				}
			}
			if suffix == "" {
				suffix = " !"
			}
		}
		if d.kind == "reply" && d.title != "" {
			name += plainClip(d.title, max(1, inner-len([]rune(prefix+name+suffix))))
		}
		rows = append(rows, tone(plainClip(prefix+name+suffix, inner), amber))
	}
	return rows
}

// headerDrafts is the drafts part of the narrow header, clipped to width.
func (m model) headerDrafts(width int) string {
	drafts := m.keptDrafts()
	if len(drafts) == 0 || width < 8 {
		return ""
	}
	names := make([]string, len(drafts))
	for i, d := range drafts {
		names[i] = d.label(16)
		if d.frozen {
			names[i] += " (unconfirmed)"
		}
	}
	return plainClip(" "+dot()+" ✎ "+strings.Join(names, ", "), width)
}

// restoredNotice names the kinds of draft that were loaded from disk.
func (m model) restoredNotice() string {
	var names []string
	for _, d := range m.keptDrafts() {
		name := d.label(0)
		if len(names) == 0 || names[len(names)-1] != name {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "Drafts restored: " + strings.Join(names, ", ") + "."
}

// draftKeptNotice tells the user which key reopens the draft just kept.
func draftKeptNotice(draftKey string) string {
	switch {
	case draftKey == "decision":
		return "Decision draft kept. Press r to continue it."
	case strings.HasPrefix(draftKey, "reply:"):
		return "Reply draft kept. Press a on this decision to continue it."
	case strings.HasPrefix(draftKey, "phone:"):
		return "Phone reply kept. Press p to continue it."
	}
	return "Draft kept. Press c to continue it."
}
