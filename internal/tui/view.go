package tui

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
)

// D07/D12 roles from assets/brand/tokens.json. NO_COLOR keeps terminal defaults.
const (
	ink         = "#0E171A"
	bone        = "#E8EEE5"
	living      = "#C3F58A"
	memoryColor = "#C8B8EE"
	mutedColor  = "#A0AEAA"
	amber       = "#F0BD89"
	borderColor = "#2B393A"
)

func asciiMode() bool { return os.Getenv("SPINDLE_ASCII") == "1" || os.Getenv("TERM") == "dumb" }
func tone(text, color string) string {
	if os.Getenv("NO_COLOR") != "" {
		return text
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(text)
}

// dot is the separator inside a header label. ASCII mode uses "-" because the
// global "·" to "|" mapping would make it look like a column separator.
func dot() string {
	if asciiMode() {
		return "-"
	}
	return "·"
}
func asciiText(text string) string {
	if !asciiMode() {
		return text
	}
	return strings.NewReplacer("·", "|", "×", "x", "…", "...", "↗", "^", "→", ">", "↵", "<", "–", "-", "“", "\"", "”", "\"", "✎", "*", "↳", ">").Replace(text)
}
func wrap(text string, width int) string {
	return lipgloss.NewStyle().Width(max(1, width)).Render(asciiText(strings.ReplaceAll(domain.Clean(text), "\t", "  ")))
}
func plainClip(text string, width int) string {
	return ansi.Truncate(asciiText(strings.ReplaceAll(domain.Clean(text), "\n", " ")), max(1, width), asciiText("…"))
}
func plural(count int, word string) string {
	if count == 1 {
		return "1 " + word
	}
	if word == "reply" {
		return fmt.Sprintf("%d replies", count)
	}
	return fmt.Sprintf("%d %ss", count, word)
}

func frame(content string, width, height int, active bool, vertical int) string {
	border := lipgloss.RoundedBorder()
	if asciiMode() {
		border = lipgloss.ASCIIBorder()
	}
	style := lipgloss.NewStyle().Border(border).Padding(vertical, 1).Width(width).Height(height).MaxWidth(width).MaxHeight(height)
	if os.Getenv("NO_COLOR") == "" {
		color := borderColor
		if active {
			color = "#879F68"
		}
		style = style.Foreground(lipgloss.Color(bone)).Background(lipgloss.Color(ink)).BorderForeground(lipgloss.Color(color))
	}
	return style.Render(content)
}

func (m model) wide() bool { return m.width >= 110 }
func (m model) paneWidths() (rail, live, archive int) {
	width := m.width - 2
	if !m.wide() {
		return 0, width, width
	}
	rail = 18
	live = (width - rail - 2) * 54 / 100
	return rail, live, width - rail - live - 2
}
func (m model) headerRows() []string {
	width := m.width - 2
	left := tone("Spindle", living) + "  " + tone("A room with a memory.", mutedColor)
	first := left + strings.Repeat(" ", max(0, width-lipgloss.Width(left)))
	if os.Getenv("SPINDLE_DEBUG") != "" {
		size := fmt.Sprintf("%d × %d", m.width, m.height)
		first = left + strings.Repeat(" ", max(1, width-lipgloss.Width(left)-len([]rune(size)))) + tone(size, mutedColor)
	}
	rows := []string{first}
	label := "WORKSPACE"
	if m.state.Lab {
		label = "SYSTEMS LAB " + dot() + " demo"
	}
	live, news := "offline; retrying", "offline; retrying"
	if m.state.IRCOnline {
		live = "connected"
	}
	if m.state.NNTPOnline {
		news = "connected"
	}
	line := label + "  |  IRC " + live + "  |  NNTP " + news
	if m.gatewayOffline && !m.reached && m.state.WorkspaceID == "" && len(m.state.Messages) == 0 && len(m.state.Threads) == 0 {
		line = "CONNECTING  |  No workspace yet; retrying every second"
	} else if m.gatewayOffline {
		line = "WORKSPACE OFFLINE  |  Showing the last confirmed conversation"
	} else if m.state.WorkspaceID == "" && len(m.state.Messages) == 0 && len(m.state.Threads) == 0 {
		line = "Connecting to the workspace… Your local drafts are kept."
	}
	rows = append(rows, tone(plainClip(line, width), mutedColor))
	if !m.wide() {
		switcher := "View: [LIVE]  Decisions"
		if m.pane == 1 {
			switcher = "View: Live  [DECISIONS]"
		}
		if m.unread > 0 {
			switcher += fmt.Sprintf(" %s %d unread", dot(), m.unread)
		}
		const hint = "  | Tab or d switches pane"
		switcher += m.headerDrafts(max(0, width-lipgloss.Width(switcher)-len(hint)))
		rows = append(rows, switcher+hint)
	}
	return append(rows, "")
}

// textOverlay reports whether the open overlay is one of the text overlays
// whose lines scroll with PgUp/PgDn.
func (m model) textOverlay() bool {
	switch m.overlay {
	case "help", "handoff", "handoff-link", "forget", "handoff-ended", "export":
		return true
	}
	return false
}

// overlayFits reports whether a text overlay's wrapped lines fit its pane
// without scrolling. It sizes the pane with the shorter footer, which is the
// one shown when the overlay fits.
func (m model) overlayFits() bool {
	if !m.textOverlay() {
		return false
	}
	height := max(6, m.height-len(m.headerRows())-len(m.footerRowsWith(false)))
	_, lines := m.overlayLines(m.width - 6)
	return len(lines) <= max(1, height-6)
}

func (m model) footerRows() []string { return m.footerRowsWith(!m.overlayFits()) }

func (m model) footerRowsWith(scroll bool) []string {
	width := m.width - 2
	selected := len(m.selected)
	if m.decisionInput() {
		selected = len(m.sourceIDs)
	}
	nav := fmt.Sprintf("%d selected | j/k move · Space select · Tab pane · c chat · r resurrect", selected)
	if m.wide() {
		nav += " · a reply · h handoff · / search · d decisions"
	}
	if m.mode != "" {
		nav = "Draft on this device · PgUp/PgDn scroll context · ? help after closing"
		if m.decisionInput() || m.mode == "reply" {
			nav = "Draft kept here · Ctrl+R recording · PgUp/PgDn scroll · ? help after closing"
		}
	}
	if m.mode == "search" {
		nav = "Search saved titles, decisions and replies · Ctrl+U clears the query"
	}
	if m.overlay != "" {
		more := " · PgUp/PgDn scroll"
		if !scroll {
			more = ""
		}
		switch m.overlay {
		case "handoff":
			nav = "Enter creates this handoff · Esc cancels" + more
		case "handoff-link":
			nav = "x ends this handoff · Esc returns" + more
			if !m.state.Hosted {
				nav = "p replies in simulator · " + nav
			}
		case "export":
			nav = "Esc returns to the thread" + more
			if m.exportPath == "" {
				nav = "Enter retries export · " + nav
			}
		case "recording":
			nav = "Playback is private; nothing attaches without your confirmation"
		default:
			// Non-text overlays never "fit", so more always names PgUp/PgDn once.
			nav = "Esc returns to the conversation" + more
		}
	}
	rows := strings.Split(wrap(nav, width), "\n")
	notice := m.statusNotice()
	if m.busy {
		notice = m.busyLabel()
		if m.mode != "" {
			notice += " Your draft stays visible and unchanged."
		}
	}
	if notice == "Space selects context · ? all keys · q or Ctrl+C exits" {
		if m.mode != "" {
			notice = "Typing mode · Ordinary letters enter text · Ctrl+C exits"
		} else if !m.wide() {
			notice = "a reply · h handoff · / search · d decisions · ? all keys · q or Ctrl+C exits"
		}
	}
	lines := strings.Split(wrap(notice, width), "\n")
	if len(lines) > 2 {
		lines = append(lines[:1], ansi.Truncate(lines[1], width-3, "")+"...")
	}
	for _, line := range lines {
		rows = append(rows, tone(line, mutedColor))
	}
	return rows
}

func (m model) editorRows() []string {
	width := m.width - 6
	labels := map[string]string{"chat": "Message #build-room", "title": "Decision title", "summary": "Decision and why", "reply": "Reply to this thread", "phone": "Phone simulator reply", "search": "Search decisions"}
	label := labels[m.mode]
	state := "DRAFT"
	if m.busy {
		state = m.busyLabel()
	} else if m.frozen {
		state = "UNCONFIRMED · Ctrl+X discards"
	}
	heading := label + "  /  " + state
	if m.mode == "search" {
		heading = label
	}
	rows := []string{tone(plainClip(heading, width), living)}
	if m.decisionInput() {
		other := "Title: " + m.title
		if m.mode == "title" {
			other = "Decision: " + m.summary
		}
		if (m.mode == "title" && strings.TrimSpace(m.summary) == "") || (m.mode == "summary" && strings.TrimSpace(m.title) == "") {
			other += " (not written yet)"
		}
		rows = append(rows, tone(plainClip(other, width), mutedColor))
	}
	if m.mode == "reply" || m.mode == "phone" {
		title := m.replyTarget
		for _, thread := range m.state.Threads {
			if thread.Root.ID == m.replyTarget {
				title = thread.Root.Subject
			}
		}
		if m.mode == "phone" && m.overlayTitle != "" {
			title = m.overlayTitle
		}
		to := "To: " + title
		if m.mode == "reply" && m.replyParent != "" {
			for _, thread := range m.state.Threads {
				for _, reply := range thread.Replies {
					if thread.Root.ID == m.replyTarget && reply.ID == m.replyParent {
						to = "Reply to " + domain.Clean(reply.Author) + ": " + firstWords(reply.Body, 8)
					}
				}
			}
		}
		rows = append(rows, tone(plainClip(to, width), memoryColor))
	}
	value := domain.Clean(m.buffer)
	position := max(0, min(m.inputCursor, len(value)))
	before := value[:position]
	input := " > " + before + "_" + value[position:]
	lines := strings.Split(wrap(input, width), "\n")
	caretRow := strings.Count(wrap(" > "+before+"_", width), "\n")
	visible := min(4, len(lines))
	if m.height < 28 {
		visible = min(3, visible)
	}
	start := max(0, min(caretRow-visible+1, len(lines)-visible))
	rows = append(rows, lines[start:start+visible]...)
	hint := "Enter sends · Shift+Enter / Ctrl+J newline · Esc keeps · Ctrl+X discards"
	if m.mode == "title" {
		hint = "Enter continues · Tab changes field · Esc keeps · Ctrl+X discards"
	}
	if m.mode == "summary" {
		hint = "Enter saves the decision · Tab changes field · Ctrl+J newline · Esc keeps"
	}
	if m.mode == "search" {
		hint = "Enter keeps the filter · Esc restores the previous one"
	}
	if m.mode == "chat" && strings.Contains(m.buffer, "\n") {
		hint = "Enter sends each non-empty line · Ctrl+J newline · Esc keeps"
	}
	if m.frozen {
		hint = "Spindle isn't sure this was saved · Enter checks, never resends · Esc keeps"
	}
	if m.gatewayOffline && m.mode != "search" {
		hint = "Offline · Enter sends once the workspace reconnects · Esc keeps"
		if m.frozen {
			hint = "Offline · Enter checks once the workspace reconnects · Esc keeps"
		}
	}
	if m.busy {
		hint = "Sending once. Esc keeps the draft; view navigation stays available."
	}
	if m.decisionInput() || m.mode == "reply" {
		images, recordings := recordingCount(m.attachments)
		label := "Ctrl+O attach image · Ctrl+R attach recording · Ctrl+K remove last"
		if images > 0 {
			label = fmt.Sprintf("%d image(s) attached · Ctrl+O image · Ctrl+R recording · Ctrl+K remove last", images)
		} else if recordings > 0 {
			label = "Ctrl+O image · Ctrl+R recording · Ctrl+K remove last"
		}
		rows = append(rows, tone(plainClip(label, width), mutedColor))
		listed := 0
		for _, ref := range m.attachments {
			if !ref.IsRecording() {
				continue
			}
			if listed == 2 {
				rows = append(rows, tone(plainClip(fmt.Sprintf("Recording: %d more attached", recordings-listed), width), memoryColor))
				break
			}
			rows = append(rows, tone(plainClip(fmt.Sprintf("Recording attached: %s · %s · %s", domain.Clean(ref.AltText), recordingClockText(time.Duration(ref.DurationMS)*time.Millisecond), recordingCells(ref)), width), memoryColor))
			listed++
		}
	}
	rows = append(rows, tone(plainClip(hint, width), mutedColor))
	return rows
}
func (m model) editorHeight() int {
	if m.mode == "" || m.overlay != "" {
		return 0
	}
	return len(m.editorRows()) + 2
}

// paneRows is the number of content rows a framed pane has after its border
// (2 rows), its vertical padding (2 rows) and the given heading rows.
func (m model) paneRows(headings int) int {
	return max(1, m.panelHeight()-4-headings)
}

// liveCapacity is the number of message rows the live pane shows: the pane's
// content rows minus its two heading rows (name and message count).
func (m model) liveCapacity() int { return m.paneRows(2) }

func (m model) panelHeight() int {
	return max(6, m.height-len(m.headerRows())-len(m.footerRows())-m.editorHeight())
}
func (m model) busyLabel() string {
	switch m.busyMode {
	case "chat":
		return "Sending message…"
	case "title", "summary", "resurrect":
		return "Saving decision…"
	case "reply", "phone":
		return "Saving reply…"
	case "handoff":
		return "Creating the scoped phone link…"
	case "revoke":
		return "Ending this handoff…"
	case "export":
		return "Saving Markdown on this device…"
	default:
		return "Waiting for acknowledgement…"
	}
}

func (m model) remembered() map[string]bool {
	result := map[string]bool{}
	// Older articles only stored a raw msgid. Match it to a current event only
	// when there is one identity, rather than marking a second network saved.
	legacy := map[string]string{}
	for _, item := range append(append([]domain.Message(nil), m.state.Messages...), m.selectedContext...) {
		if key, exists := legacy[item.ID]; !exists {
			legacy[item.ID] = item.Key()
		} else if key != item.Key() {
			legacy[item.ID] = ""
		}
	}
	for _, thread := range m.state.Threads {
		if !thread.MissingRoot {
			if len(thread.Root.Sources) > 0 {
				for _, source := range thread.Root.Sources {
					result[source.Key()] = true
				}
			} else {
				for _, id := range thread.Root.SourceIDs {
					if key := legacy[id]; key != "" {
						result[key] = true
					}
				}
			}
		}
	}
	return result
}
func (m model) messageRows(width int, messages []domain.Message, pinned bool) ([]string, []int) {
	rows := []string{}
	offsets := []int{}
	saved := m.remembered()
	for i, item := range messages {
		offsets = append(offsets, len(rows))
		boxes := pinned || len(m.selected) > 0
		prefix := "  "
		if boxes {
			prefix = "  [ ] "
			if pinned || m.selected[item.Key()] {
				prefix = "  [x] "
			}
		}
		if !pinned && i == m.cursor && m.pane == 0 && m.mode == "" {
			prefix = "> " + prefix[2:]
		}
		if m.unreadItems[item.Key()] {
			prefix += "[new] "
		}
		head := prefix + domain.Clean(item.Author) + "  " + item.Time.Local().Format("15:04")
		if saved[item.Key()] {
			head += " [saved]"
		}
		color := mutedColor
		if pinned || m.selected[item.Key()] || i == m.cursor {
			color = living
		}
		rows = append(rows, tone(plainClip(head, width), color))
		for _, line := range strings.Split(wrap(item.Text, width-2), "\n") {
			rows = append(rows, "  "+line)
		}
		rows = append(rows, "")
	}
	return rows, offsets
}
func (m model) liveViewport() (rows []string, offsets []int, capacity, start int) {
	_, width, _ := m.paneWidths()
	rows, offsets = m.messageRows(width-4, m.state.Messages, false)
	capacity = m.liveCapacity()
	if m.cursor >= 0 && m.cursor < len(offsets) {
		start = offsets[m.cursor] + m.liveOffset
	}
	if m.liveFollow && m.pane == 0 {
		start = len(rows) - capacity
	}
	start = max(0, min(start, max(0, len(rows)-capacity)))
	return
}
func (m *model) scrollLive(step int) {
	rows, offsets, capacity, start := m.liveViewport()
	start = max(0, min(start+step, max(0, len(rows)-capacity)))
	for i, at := range offsets {
		if at <= start {
			m.cursor = i
		}
	}
	if len(offsets) > 0 {
		m.liveOffset = start - offsets[m.cursor]
	}
	m.liveFollow = step > 0 && start == max(0, len(rows)-capacity)
	if m.liveFollow {
		m.cursor = max(0, len(m.state.Messages)-1)
		m.unread = 0
		m.unreadItems = nil
	}
}
func (m *model) positionLive(index int) {
	_, offsets, capacity, start := m.liveViewport()
	m.cursor = max(0, min(index, len(m.state.Messages)-1))
	if len(offsets) == 0 {
		return
	}
	at := offsets[m.cursor]
	if at < start {
		start = at
	} else if at >= start+capacity {
		start = at - capacity + 1
	}
	m.liveOffset = start - at
}

func pageRows(rows []string, offset, capacity int) []string {
	capacity = max(1, capacity)
	start := max(0, min(offset, max(0, len(rows)-capacity)))
	end := min(len(rows), start+capacity)
	return rows[start:end]
}
func (m model) live(width, height int) string {
	inner := width - 4
	if m.decisionInput() {
		rows, _ := m.messageRows(inner, m.sourceContext, true)
		head := tone(plainClip(fmt.Sprintf("SELECTED CONTEXT · %s", plural(len(m.sourceIDs), "source")), inner), living)
		if len(rows) == 0 {
			rows = []string{"The gateway has the original source IDs.", "This older draft has no local source preview."}
		}
		body := append([]string{head, tone("Kept with this draft · PgUp/PgDn", mutedColor)}, pageRows(rows, m.contextOffset, height-6)...)
		return strings.Join(body, "\n")
	}
	mark := ""
	if m.pane == 0 && m.mode == "" {
		mark = "* "
	}
	head := tone(mark+"#build-room", living) + tone(" / LIVE", mutedColor)
	if len(m.state.Messages) == 0 {
		switch {
		case m.gatewayOffline && !m.reached:
			return head + "\n\nWaiting for the workspace.\nYou can write a draft now; Enter sends it once connected."
		case m.gatewayOffline:
			return head + "\n\nThe room is offline.\nYou can write a draft; Enter sends it once the workspace reconnects."
		}
		return head + "\n\nThe room is ready.\nPress c to start the conversation."
	}
	meta := plural(len(m.state.Messages), "message") + " · End latest"
	if m.unread > 0 {
		meta = fmt.Sprintf("%d unread · End jumps to latest", m.unread)
	}
	rows, _, capacity, start := m.liveViewport()
	body := []string{ansi.Truncate(head, inner, asciiText("…")), tone(plainClip(meta, inner), mutedColor)}
	body = append(body, pageRows(rows, start, capacity)...)
	return strings.Join(body, "\n")
}

// highlight wraps text to width and marks case-insensitive matches of the
// active filter. Without colour (NO_COLOR or ASCII mode) a match is wrapped in
// square brackets before wrapping, so the brackets count towards the width.
// With colour, the text is wrapped first and each line is coloured after:
// wrap strips control characters, so colour applied earlier would leave
// escape residue on screen. A match split across a line break is not marked.
// base colours the text around matches ("" for none).
func (m model) highlight(text string, width int, base string) string {
	query := strings.ToLower(strings.TrimSpace(m.filter))
	brackets := os.Getenv("NO_COLOR") != "" || asciiMode()
	if query != "" && brackets {
		text = markMatches(domain.Clean(text), query, func(hit string) string { return "[" + hit + "]" }, nil)
	}
	wrapped := wrap(text, width)
	if query == "" || brackets {
		if base == "" {
			return wrapped
		}
		return tone(wrapped, base)
	}
	hit := lipgloss.NewStyle().Foreground(lipgloss.Color(living)).Bold(true)
	rest := func(s string) string {
		if base == "" {
			return s
		}
		return tone(s, base)
	}
	lines := strings.Split(wrapped, "\n")
	for i, line := range lines {
		lines[i] = markMatches(line, query, func(s string) string { return hit.Render(s) }, rest)
	}
	return strings.Join(lines, "\n")
}

// markMatches rewrites each case-insensitive match of query in text with
// onHit, and the text between matches with onRest (unchanged when nil).
func markMatches(text, query string, onHit, onRest func(string) string) string {
	if onRest == nil {
		onRest = func(s string) string { return s }
	}
	needle := []rune(query)
	runes := []rune(text)
	lower := make([]rune, len(runes))
	for i, r := range runes {
		lower[i] = unicode.ToLower(r)
	}
	var out strings.Builder
	last := 0
	for i := 0; len(needle) > 0 && i+len(needle) <= len(runes); {
		if string(lower[i:i+len(needle)]) != string(needle) {
			i++
			continue
		}
		if i > last {
			out.WriteString(onRest(string(runes[last:i])))
		}
		out.WriteString(onHit(string(runes[i : i+len(needle)])))
		i += len(needle)
		last = i
	}
	if last < len(runes) {
		out.WriteString(onRest(string(runes[last:])))
	}
	return out.String()
}

func (m model) memory(width, height int) string {
	inner := width - 4
	mark := ""
	if m.pane == 1 && m.mode == "" {
		mark = "* "
	}
	head := tone(mark+"DECISIONS", memoryColor) + tone(" / NNTP", mutedColor)
	threads := m.filteredThreads()
	if len(threads) == 0 {
		body := "Good conversations\ndeserve a second life.\n\nSelect messages in the live room.\nPress r to write the decision."
		if m.filter != "" {
			body = "No decisions match “" + m.filter + "”.\n\nEsc clears the search. / searches again."
		}
		return strings.Join(append([]string{head, ""}, pageRows(strings.Split(wrap(body, inner), "\n"), m.detailOffset, height-6)...), "\n")
	}
	thread := threads[max(0, min(m.threadCursor, len(threads)-1))]
	meta := fmt.Sprintf("%d of %d · j/k changes decision", m.threadCursor+1, len(threads))
	if m.filter != "" {
		meta = fmt.Sprintf("Search: %s · %d of %d", m.filter, m.threadCursor+1, len(threads))
	}
	rows := []string{m.highlight(thread.Root.Subject, inner, living)}
	if m.hasReplyDraft(thread.Root.ID) {
		rows = append(rows, tone(plainClip("✎ Reply draft kept · a continues", inner), amber))
	}
	rows = append(rows, "")
	if m.showSources {
		rows = append(rows, m.sourceRows(thread.Root, inner)...)
	} else {
		var body []string
		body, _ = m.threadRows(thread, inner, len(rows))
		rows = append(rows, body...)
	}
	if thread.MissingRoot {
		rows = append(rows, "", tone("Original not received. Replies are kept.", amber))
	}
	flat := strings.Split(strings.Join(rows, "\n"), "\n")
	heading := []string{ansi.Truncate(head, inner, asciiText("…")), tone(plainClip(meta, inner), mutedColor), ""}
	capacity := max(1, height-8)
	body := pageRows(flat, m.detailOffset, capacity)
	heading = append(heading, body...)
	for i := len(body); i < capacity; i++ {
		heading = append(heading, "")
	}
	hint := "a reply · h handoff · s sources · e export"
	if len(thread.Replies) > 0 {
		hint = "a reply · [ and ] pick one · h handoff"
	}
	if picked, ok := m.pickedReply(&thread); ok {
		hint = "a answers " + domain.Clean(picked.Author) + " · [ and ] move"
	}
	if m.showSources {
		hint = "s returns · PgUp/PgDn reads sources"
	}
	if thread.MissingRoot {
		hint = "Waiting for the original article"
	}
	heading = append(heading, tone(plainClip(hint, inner), mutedColor))
	return strings.Join(heading, "\n")
}

// threadRows lays out the decision body and its replies. replyRow[i] is the
// row, counted from the first of all memory rows (offset is the number of rows
// already above these), where reply i starts.
func (m model) threadRows(thread domain.Thread, inner, offset int) (rows []string, replyRow []int) {
	decision, _, _ := strings.Cut(thread.Root.Body, "\n\n--- Context from ")
	rows = append(rows, m.highlight(decision, inner, ""), "", tone(plural(len(thread.Root.SourceIDs), "source")+" · "+plural(len(thread.Replies), "reply"), mutedColor))
	rows = append(rows, attachmentRows(thread.Root.Attachments, inner)...)
	if thread.Root.MediaWarning {
		rows = append(rows, "Attachment metadata unavailable; text kept.")
	}
	picked, _ := m.pickedReply(&thread)
	for _, reply := range thread.Replies {
		rows = append(rows, "")
		replyRow = append(replyRow, offset+len(rows))
		name := domain.Clean(reply.Author + " / " + reply.Origin)
		if picked.ID != "" && reply.ID == picked.ID {
			rows = append(rows, tone(asciiText("> ")+name, living))
		} else {
			rows = append(rows, tone(name, memoryColor))
		}
		if parent, ok := answeredReply(thread, reply); ok {
			rows = append(rows, tone(plainClip(asciiText("↳ to "+domain.Clean(parent.Author)), inner), mutedColor))
		}
		rows = append(rows, m.highlight(reply.Body, inner, ""))
		rows = append(rows, attachmentRows(reply.Attachments, inner)...)
	}
	return rows, replyRow
}

// answeredReply returns the reply that `reply` answers, when that is another
// reply in the thread. Replies to the decision, and orphans whose parent was
// never received, have none.
func answeredReply(thread domain.Thread, reply domain.Article) (domain.Article, bool) {
	parent := reply.Parent
	if parent == "" {
		parent = reply.ParentID()
	}
	if parent == "" || parent == thread.Root.ID || parent == reply.ID {
		return domain.Article{}, false
	}
	for _, other := range thread.Replies {
		if other.ID == parent {
			return other, true
		}
	}
	return domain.Article{}, false
}

// pickedReply is the reply marked with [ and ] in this thread, if any.
func (m model) pickedReply(thread *domain.Thread) (domain.Article, bool) {
	if m.replyPick == "" || thread == nil {
		return domain.Article{}, false
	}
	for _, reply := range thread.Replies {
		if reply.ID == m.replyPick {
			return reply, true
		}
	}
	return domain.Article{}, false
}

// helpRow is one line of the keyboard guide. A row with no keys is a heading
// or a blank line, and prints its action as is.
type helpRow struct{ keys, action string }

var helpRows = []helpRow{
	{"j / k, arrows", "Move between messages or decisions"},
	{"Home / End", "First message / latest messages"},
	{"Space", "Select up to 12 sources"},
	{"Tab", "Switch live / decisions"},
	{"d", "Go to the decisions pane"},
	{"PgUp / PgDn", "Scroll the focused pane"},
	{"c", "Write a chat message"},
	{"r", "Resurrect selected messages into a decision"},
	{"a", "Reply to the decision, or to the marked reply"},
	{"[ / ]", "Mark the previous / next reply to answer"},
	{"/", "Search titles, text and replies"},
	{"s / e", "Read sources / export Markdown"},
	{"m", "Inspect images, play terminal recordings"},
	{"Enter / o", "In attachments: preview or play / save original"},
	{"h", "Review and create a phone handoff"},
	{"p / x", "In a handoff link: simulator reply / end it"},
	{"D", "Remove a decision from this workspace (asks first)"},
	{"Esc", "Clear selection or keep an open draft"},
	{"?", "Open this guide; ?, q or Esc closes it"},
	{"q / Ctrl+C", "Exit; drafts stay on this device"},
	{"", ""},
	{"", "While typing:"},
	{"Arrows, Home / End", "Edit at the cursor"},
	{"Enter", "Submit the current field"},
	{"Backspace / Delete", "Delete before / after the cursor"},
	{"Ctrl+A / Ctrl+E", "Start / end of the line"},
	{"Ctrl+Home/End", "Start / end of the draft"},
	{"Alt+Left/Right", "Move one word (Ctrl+Left/Right, Alt+B/F too)"},
	{"Ctrl+W", "Delete the previous word (Alt+Backspace too)"},
	{"Ctrl+U", "Delete to the start of the line"},
	{"Shift+Enter", "Newline (when supported)"},
	{"Ctrl+J", "Newline in every terminal"},
	{"Tab", "Switch decision title / body"},
	{"Ctrl+O", "Attach an image to a decision or reply"},
	{"Ctrl+R", "Attach a terminal recording (plays privately first)"},
	{"Ctrl+K", "Remove the last attachment, not text"},
	{"Ctrl+X", "Discard the current draft"},
}

// helpLines pads every key column to the widest key so descriptions line up.
func helpLines(url string) []string {
	widest := 0
	for _, row := range helpRows {
		widest = max(widest, lipgloss.Width(row.keys))
	}
	lines := make([]string, 0, len(helpRows)+2)
	for _, row := range helpRows {
		if row.keys == "" {
			lines = append(lines, row.action)
			continue
		}
		lines = append(lines, row.keys+strings.Repeat(" ", widest-lipgloss.Width(row.keys))+"  "+row.action)
	}
	return append(lines, "", "Browser workspace: "+url+"/app")
}

func (m model) overlayContent(width, height int) string {
	if m.overlay == "media" {
		return m.mediaView(width, height)
	}
	if m.overlay == "attach-input" {
		return m.attachmentInputView(width, height)
	}
	if m.overlay == "recording" {
		return m.recordingView(width, height)
	}
	title, flat := m.overlayLines(width - 4)
	return strings.Join(append([]string{tone(title, living), ""}, pageRows(flat, m.overlayOffset, height-6)...), "\n")
}

// overlayLines is the title and the wrapped lines of a text overlay.
func (m model) overlayLines(inner int) (string, []string) {
	title := ""
	lines := []string{}
	switch m.overlay {
	case "handoff":
		title = "CONTINUE THIS DECISION"
		destination := "Phone browser · one-use HTTPS link"
		if !m.state.Hosted {
			destination = "Local phone simulator"
		}
		lines = []string{m.overlayTitle, "", "Destination: " + destination, "", "Only this decision and its replies are included.", "Your live-room history is not shared.", "", "Enter creates the scoped link. Esc cancels."}
	case "handoff-link":
		title = "PHONE LINK READY"
		if !m.state.Hosted {
			title = "LOCAL PHONE SIMULATOR"
		}
		lines = []string{m.overlayTitle, "", "Only this decision and its replies are shared.", "", m.linkURL, "", "x ends this handoff. The archive stays readable."}
		if m.state.Hosted {
			lines = append(lines, "Open this link once within 10 minutes.")
		}
	case "forget":
		title = "REMOVE FROM THIS WORKSPACE"
		lines = []string{m.overlayTitle, "", "It disappears from this workspace, search and export.", "Its images are deleted here and cannot be restored.", "Any phone handoff for it ends.", "", "It STAYS on the NNTP server, with its replies.", "Copies sent to a phone or Telegram stay there.", "Restore the text from the browser: Workspace data.", "", "Enter removes it. Esc keeps it."}
	case "handoff-ended":
		title = "HANDOFF ENDED"
		lines = []string{m.overlayTitle, "", "New replies through this link are blocked.", "The saved archive remains available.", "Previously delivered copies may remain on other devices."}
	case "export":
		title = "EXPORT MARKDOWN"
		lines = []string{m.overlayTitle, "", "The decision, original context and replies stay together."}
		if m.exportPath != "" {
			lines = append(lines, "", "Saved on this device:", m.exportPath)
		}
	case "help":
		title = "KEYBOARD GUIDE"
		lines = helpLines(m.url)
	}
	return title, strings.Split(wrap(strings.Join(lines, "\n"), inner), "\n")
}

func (m model) View() tea.View {
	if m.width < 80 || m.height < 24 {
		view := tea.NewView(asciiText("Spindle needs at least 80 × 24 cells.\nResize the terminal to continue.\nCtrl+C exits and keeps your draft."))
		view.AltScreen = true
		return view
	}
	width, height := m.width-2, m.panelHeight()
	rows := m.headerRows()
	var panels string
	if m.overlay != "" {
		panels = frame(m.overlayContent(width, height), width, height, true, 1)
	} else if m.wide() {
		rail, live, archive := m.paneWidths()
		liveMark, archiveMark := "> ", "  "
		if m.pane == 1 {
			liveMark, archiveMark = "  ", "> "
		}
		navigation := tone("ROOMS", mutedColor) + "\n\n" + tone(liveMark+"#build-room", living) + "\n\n\n" + tone("MEMORY", mutedColor) + "\n\n" + tone(archiveMark+"decisions", memoryColor) + "\n" + tone(fmt.Sprintf("  %d saved", len(m.state.Threads)), mutedColor)
		if drafts := m.railRows(rail - 4); len(drafts) > 0 {
			navigation += "\n\n" + strings.Join(drafts, "\n")
		}
		if m.unread > 0 {
			navigation += "\n\n" + tone(fmt.Sprintf("%d unread", m.unread), amber)
		}
		panels = lipgloss.JoinHorizontal(lipgloss.Top, frame(navigation, rail, height, false, 1), " ", frame(m.live(live, height), live, height, m.pane == 0 && m.mode == "", 1), " ", frame(m.memory(archive, height), archive, height, m.pane == 1 && m.mode == "", 1))
	} else if m.pane == 0 {
		panels = frame(m.live(width, height), width, height, m.mode == "", 1)
	} else {
		panels = frame(m.memory(width, height), width, height, m.mode == "", 1)
	}
	rows = append(rows, strings.Split(panels, "\n")...)
	if m.editorHeight() > 0 {
		rows = append(rows, strings.Split(frame(strings.Join(m.editorRows(), "\n"), width, m.editorHeight(), true, 0), "\n")...)
	}
	rows = append(rows, m.footerRows()...)
	// Layout reserves composer and feedback rows before sizing the panes.
	// A resize must never push the current draft or its actions off screen.
	rows = rows[:min(len(rows), m.height)]
	for i, row := range rows {
		rows[i] = " " + row + strings.Repeat(" ", max(0, m.width-1-lipgloss.Width(row)))
	}
	content := strings.Join(rows, "\n")
	content = asciiText(content)
	if os.Getenv("NO_COLOR") != "" {
		content = ansi.Strip(content)
	}
	view := tea.NewView(content)
	view.AltScreen = true
	if os.Getenv("NO_COLOR") == "" {
		view.BackgroundColor = lipgloss.Color(ink)
		view.ForegroundColor = lipgloss.Color(bone)
	}
	return view
}

// attachmentRows is the thread view's line for images and the card of each
// terminal recording. A recording whose bytes are gone keeps its caption and
// hash.
func attachmentRows(refs []domain.MediaRef, inner int) []string {
	var rows []string
	images, _ := recordingCount(refs)
	if images > 0 {
		rows = append(rows, tone(fmt.Sprintf("%d image(s) · m opens attachments", images), memoryColor))
	}
	for _, ref := range refs {
		switch {
		case !ref.IsRecording():
		case ref.Unavailable:
			for _, row := range recordingGoneRows(ref) {
				rows = append(rows, tone(wrap(row, inner), amber))
			}
		default:
			rows = append(rows, tone(wrap(recordingCard(ref), inner), memoryColor), tone("m plays it privately", mutedColor))
		}
	}
	return rows
}

// firstWords is the start of text on one line: at most n words, marked with an
// ellipsis when cut.
func firstWords(text string, n int) string {
	words := strings.Fields(domain.Clean(text))
	if len(words) <= n {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:n], " ") + asciiText("…")
}
