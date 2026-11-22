package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/termshare/play"
	"spindle.local/spindle/internal/termshare/scan"
)

// The terminal recording attach flow and private player (S6, S8, S9).
//
// One overlay, "recording", has three stages: the list of recordings that can
// be attached, the player, and the confirmation. The player is the one used
// by `spindle play`: play.State for the keys, play.DecodeFrames for what the
// gateway sends and play.Render for drawing. Captured bytes never reach the
// screen; only text and the player's own SGR sequences do.

// recordingTick is how often a playing recording is redrawn, and
// recordingClock tells how much real time has passed. Tests replace both.
var recordingTick = 100 * time.Millisecond
var recordingClock = time.Now

const (
	recordingWindowMS = 60_000 // the gateway's largest frame window
	maxTickStep       = 500 * time.Millisecond
)

type recordingItem struct {
	ID         string          `json:"id"`
	Caption    string          `json:"caption"`
	DurationMS int             `json:"duration_ms"`
	Cols       int             `json:"cols"`
	Rows       int             `json:"rows"`
	Created    time.Time       `json:"created"`
	Hits       []recordingHit  `json:"hits"`
	Ref        domain.MediaRef `json:"ref"`
}

type recordingHit struct {
	TimeMS int64  `json:"time_ms"`
	Line   int    `json:"line"`
	Rule   string `json:"rule"`
}

// recordingUI is the state of the overlay. It lives in the model by value;
// slices are only appended to or replaced, never edited in place.
type recordingUI struct {
	stage   string // "list", "play" or "confirm"
	attach  bool   // opened from the editor, so a recording can be attached
	loading bool   // the list is loading
	items   []recordingItem
	index   int
	message string

	// The recording being played.
	ref         domain.MediaRef
	article     string
	hits        scan.Hits
	thread      []threadAttachment // recordings of the thread, for j/k in view mode
	threadIndex int
	state       play.State
	frames      []play.Frame
	loadedUntil time.Duration
	complete    bool
	fetching    bool
	unavailable bool
	failed      string
	ticking     bool
	lastTick    time.Time
	confirm     string

	cancel     context.CancelFunc
	generation uint64
}

type recordingListMsg struct {
	generation uint64
	items      []recordingItem
	err        error
}

type recordingFramesMsg struct {
	generation  uint64
	frames      []play.Frame
	err         error
	unavailable bool
}

type recordingTickMsg struct {
	generation uint64
	at         time.Time
}

// cancelRecording stops any request and tick of the overlay. Results that
// arrive afterwards carry an old generation and are dropped.
func (m *model) cancelRecording() {
	if m.rec.cancel != nil {
		m.rec.cancel()
		m.rec.cancel = nil
	}
	m.rec.generation++
	m.rec.loading, m.rec.fetching, m.rec.ticking = false, false, false
}

func recordingClockText(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func recordingCells(ref domain.MediaRef) string { return fmt.Sprintf("%dx%d", ref.Cols, ref.Rows) }

// recordingCard is the one-line summary used by the thread card, the list and
// the editor.
func recordingCard(ref domain.MediaRef) string {
	return fmt.Sprintf("Terminal recording · %s · %s · %s", domain.Clean(ref.AltText), recordingClockText(time.Duration(ref.DurationMS)*time.Millisecond), recordingCells(ref))
}

func recordingGoneRows(ref domain.MediaRef) []string {
	return []string{"Terminal recording no longer available", "Caption: " + domain.Clean(ref.AltText), "SHA-256: " + ref.Hash}
}

func recordingCount(refs []domain.MediaRef) (images, recordings int) {
	for _, ref := range refs {
		if ref.IsRecording() {
			recordings++
		} else {
			images++
		}
	}
	return
}

func hitsOf(items []recordingHit) scan.Hits {
	hits := make(scan.Hits, 0, len(items))
	for _, h := range items {
		hits = append(hits, scan.Hit{TimeMS: h.TimeMS, Line: h.Line, Rule: h.Rule})
	}
	return hits
}

// openRecordingList starts the attach flow from the editor.
func (m model) openRecordingList() (tea.Model, tea.Cmd) {
	m.cancelRecording()
	m.rec = recordingUI{stage: "list", attach: true, loading: true, generation: m.rec.generation}
	m.overlay = "recording"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	m.rec.cancel = cancel
	generation, base, client := m.rec.generation, m.url, m.client
	return m, func() tea.Msg {
		defer cancel()
		fail := func(err error) tea.Msg { return recordingListMsg{generation: generation, err: err} }
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/recordings", nil)
		if err != nil {
			return fail(err)
		}
		response, err := client.Do(req)
		if err != nil {
			return fail(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20+1))
		if err != nil {
			return fail(err)
		}
		if len(data) > 4<<20 {
			return fail(errors.New("the recording list is too large"))
		}
		if response.StatusCode != http.StatusOK {
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(data, &failure)
			if failure.Error == "" {
				failure.Error = "Workspace returned " + response.Status
			}
			return fail(errors.New(domain.Clean(failure.Error)))
		}
		var list struct {
			Recordings []recordingItem `json:"recordings"`
		}
		if err := json.Unmarshal(data, &list); err != nil {
			return fail(errors.New("the recording list could not be read"))
		}
		items := list.Recordings[:0]
		for _, item := range list.Recordings {
			// Only a valid reference of this recording is ever attached.
			if domain.ValidateMediaRef(item.Ref) == nil && item.Ref.IsRecording() && item.Ref.AssetID == item.ID && domain.ValidAssetID(item.ID) && len(items) < 50 {
				items = append(items, item)
			}
		}
		return recordingListMsg{generation: generation, items: items}
	}
}

func (m model) applyRecordingList(msg recordingListMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.rec.generation || m.overlay != "recording" || m.rec.stage != "list" {
		return m, nil
	}
	m.rec.loading, m.rec.cancel = false, nil
	if msg.err != nil {
		m.rec.message = "Recordings could not be listed: " + domain.Clean(msg.err.Error())
		return m, nil
	}
	m.rec.items = m.rec.items[:0:0]
	for _, item := range msg.items {
		attached := false
		for _, ref := range m.attachments {
			attached = attached || ref.AssetID == item.ID
		}
		if !attached {
			m.rec.items = append(m.rec.items, item)
		}
	}
	m.rec.index = 0
	return m, nil
}

// startRecordingPlayer opens the player on one recording and asks for its
// first frames. article is empty for a recording that is not attached yet.
func (m model) startRecordingPlayer(ref domain.MediaRef, article string, hits scan.Hits, attach bool) (tea.Model, tea.Cmd) {
	m.cancelRecording()
	keep := m.rec
	m.rec = recordingUI{stage: "play", attach: attach, items: keep.items, index: keep.index, thread: keep.thread, threadIndex: keep.threadIndex,
		ref: ref, article: article, hits: hits, generation: keep.generation}
	m.overlay = "recording"
	if ref.Unavailable {
		m.rec.unavailable = true
		return m, nil
	}
	m.rec.state = play.NewState(time.Duration(ref.DurationMS)*time.Millisecond, 1)
	return m.fetchRecordingFrames(0)
}

func (m model) fetchRecordingFrames(from int64) (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	m.rec.cancel = cancel
	m.rec.fetching = true
	generation, base, client, ref, article := m.rec.generation, m.url, m.client, m.rec.ref, m.rec.article
	to := min(from+recordingWindowMS, int64(ref.DurationMS))
	query := url.Values{"asset": {ref.AssetID}, "from": {strconv.FormatInt(from, 10)}, "to": {strconv.FormatInt(to, 10)}}
	if article != "" {
		query.Set("article", article)
	}
	return m, func() tea.Msg {
		defer cancel()
		fail := func(err error) tea.Msg { return recordingFramesMsg{generation: generation, err: err} }
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/recordings/frames?"+query.Encode(), nil)
		if err != nil {
			return fail(err)
		}
		response, err := client.Do(req)
		if err != nil {
			return fail(err)
		}
		defer response.Body.Close()
		if response.StatusCode == http.StatusNotFound {
			return recordingFramesMsg{generation: generation, unavailable: true}
		}
		if response.StatusCode != http.StatusOK {
			data, _ := io.ReadAll(io.LimitReader(response.Body, 16384))
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(data, &failure)
			if failure.Error == "" {
				failure.Error = "Workspace returned " + response.Status
			}
			return fail(errors.New(domain.Clean(failure.Error)))
		}
		frames, err := play.DecodeFrames(response.Body)
		if err != nil {
			return recordingFramesMsg{generation: generation, err: errBadFrames}
		}
		return recordingFramesMsg{generation: generation, frames: frames}
	}
}

// errBadFrames hides what the gateway sent: a refused frame is never quoted.
var errBadFrames = errors.New("the gateway sent a frame outside the allowed text and attributes")

func (m model) applyRecordingFrames(msg recordingFramesMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.rec.generation || m.overlay != "recording" || (m.rec.stage != "play" && m.rec.stage != "confirm") {
		return m, nil
	}
	m.rec.fetching, m.rec.cancel = false, nil
	if msg.unavailable {
		m.rec.unavailable = true
		m.rec.state.Playing = false
		return m, nil
	}
	if msg.err != nil {
		if msg.err == errBadFrames {
			m.rec.failed = "This recording cannot be played: " + msg.err.Error() + "."
		} else {
			m.rec.failed = "This recording could not be loaded: " + domain.Clean(msg.err.Error())
		}
		m.rec.state.Playing = false
		return m, nil
	}
	last := time.Duration(-1)
	if n := len(m.rec.frames); n > 0 {
		last = m.rec.frames[n-1].At
	}
	progress := false
	frames := m.rec.frames[:len(m.rec.frames):len(m.rec.frames)]
	for _, f := range msg.frames {
		if f.At > last {
			frames = append(frames, f)
			last, progress = f.At, true
		}
	}
	m.rec.frames = frames
	switch {
	case len(frames) == 0:
		m.rec.failed = "This recording has no frames."
		m.rec.state.Playing = false
		return m, nil
	case !progress || last >= m.rec.state.Duration:
		m.rec.complete, m.rec.loadedUntil = true, m.rec.state.Duration
	default:
		m.rec.loadedUntil = last
	}
	var commands []tea.Cmd
	if !m.rec.complete {
		next, command := m.fetchRecordingFrames(int64(last / time.Millisecond))
		m = next.(model)
		commands = append(commands, command)
	}
	if command := m.scheduleRecordingTick(); command != nil {
		commands = append(commands, command)
	}
	return m, tea.Batch(commands...)
}

func (m *model) scheduleRecordingTick() tea.Cmd {
	if !m.rec.state.Playing || m.rec.ticking || m.rec.stage != "play" || len(m.rec.frames) == 0 {
		return nil
	}
	m.rec.ticking = true
	m.rec.lastTick = recordingClock()
	generation := m.rec.generation
	return tea.Tick(recordingTick, func(at time.Time) tea.Msg { return recordingTickMsg{generation, at} })
}

func (m model) applyRecordingTick(msg recordingTickMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.rec.generation || m.overlay != "recording" || m.rec.stage != "play" {
		return m, nil
	}
	m.rec.ticking = false
	if !m.rec.state.Playing {
		return m, nil
	}
	now := recordingClock()
	step := max(0, min(now.Sub(m.rec.lastTick), maxTickStep))
	m.rec.state.Advance(step)
	m.clampRecordingPosition()
	return m, m.scheduleRecordingTick()
}

// clampRecordingPosition keeps the position inside the frames fetched so far.
// The rest is still loading; playback waits for it instead of guessing.
func (m *model) clampRecordingPosition() {
	if !m.rec.complete && m.rec.state.Pos > m.rec.loadedUntil {
		m.rec.state.Pos = m.rec.loadedUntil
		m.rec.state.Playing = true // buffering, not paused by the person
	}
}

func (m model) recordingKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch m.rec.stage {
	case "list":
		switch key {
		case "esc":
			m.cancelRecording()
			m.overlay = ""
		case "j", "down", "k", "up":
			delta := 1
			if key == "k" || key == "up" {
				delta = -1
			}
			m.rec.index = max(0, min(m.rec.index+delta, len(m.rec.items)-1))
		case "enter":
			if m.rec.loading || len(m.rec.items) == 0 {
				return m, nil
			}
			item := m.rec.items[max(0, min(m.rec.index, len(m.rec.items)-1))]
			return m.startRecordingPlayer(item.Ref, "", hitsOf(item.Hits), true)
		}
	case "play":
		return m.recordingPlayKey(key)
	case "confirm":
		return m.recordingConfirmKey(msg)
	}
	return m, nil
}

func (m model) recordingPlayKey(key string) (tea.Model, tea.Cmd) {
	pressed := map[string]play.Key{" ": play.KeySpace, "space": play.KeySpace, "left": play.KeyLeft, "right": play.KeyRight, "1": play.KeySpeed1, "2": play.KeySpeed2}
	switch key {
	case "esc":
		m.cancelRecording()
		if m.rec.attach {
			m.rec.stage, m.rec.loading = "list", false
			m.rec.frames, m.rec.complete, m.rec.unavailable, m.rec.failed = nil, false, false, ""
			return m, nil
		}
		m.overlay = ""
		return m, nil
	case "enter":
		if !m.rec.attach || m.rec.unavailable || m.rec.failed != "" || len(m.rec.frames) == 0 {
			return m, nil
		}
		m.rec.state.Playing = false
		m.rec.stage, m.rec.confirm = "confirm", ""
		return m, nil
	case "j", "down", "k", "up":
		if m.rec.attach || len(m.rec.thread) < 2 {
			return m, nil
		}
		delta := 1
		if key == "k" || key == "up" {
			delta = -1
		}
		index := max(0, min(m.rec.threadIndex+delta, len(m.rec.thread)-1))
		if index == m.rec.threadIndex {
			return m, nil
		}
		item := m.rec.thread[index]
		m.rec.threadIndex = index
		return m.startRecordingPlayer(item.ref, item.article, nil, false)
	}
	k, ok := pressed[key]
	if !ok || m.rec.unavailable || m.rec.failed != "" || len(m.rec.frames) == 0 {
		return m, nil
	}
	m.rec.state.Press(k)
	m.clampRecordingPosition()
	return m, m.scheduleRecordingTick()
}

func (m model) recordingConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key := msg.String(); key {
	case "esc":
		m.rec.stage, m.rec.confirm = "play", ""
		return m, nil
	case "backspace":
		if m.rec.confirm != "" {
			m.rec.confirm = m.rec.confirm[:len(m.rec.confirm)-1]
		}
		return m, nil
	case "enter":
		if len(m.rec.hits) > 0 && m.rec.confirm != "a" {
			m.rec.message = "Nothing attached. Type a, then press Enter, to attach this recording."
			return m, nil
		}
		return m.attachRecording()
	default:
		if text := msg.Key().Text; len(m.rec.hits) > 0 && text != "" && len(m.rec.confirm)+len(text) <= 8 && !strings.ContainsAny(text, "\x00\n\r") {
			m.rec.confirm += text
			m.rec.message = ""
		}
	}
	return m, nil
}

// attachRecording is the only place a recording joins a draft. It is reached
// from the confirmation stage and nowhere else.
func (m model) attachRecording() (tea.Model, tea.Cmd) {
	ref := m.rec.ref
	m.cancelRecording()
	m.overlay = ""
	m.rec = recordingUI{generation: m.rec.generation}
	if len(m.attachments) >= domain.MaxAttachments {
		m.notice = "Attach at most 10 images or recordings."
		return m, nil
	}
	m.attachments = append(m.attachments, ref)
	m.notice = "Recording added to this draft. It will be archived when you save."
	return m, nil
}

// openThreadRecording plays a saved recording from the thread view. Nothing
// can be attached from there.
func (m model) openThreadRecording(refs []threadAttachment, index int) (tea.Model, tea.Cmd) {
	var recordings []threadAttachment
	chosen := 0
	for i, item := range refs {
		if item.ref.IsRecording() {
			if i == index {
				chosen = len(recordings)
			}
			recordings = append(recordings, item)
		}
	}
	if len(recordings) == 0 {
		return m, nil
	}
	m.rec.thread, m.rec.threadIndex = recordings, chosen
	return m.startRecordingPlayer(recordings[chosen].ref, recordings[chosen].article, nil, false)
}

func (m model) recordingView(width, height int) string {
	inner, rows := max(10, width-4), max(4, height-4)
	clip := func(s string) string { return plainClip(s, inner) }
	title := tone("Attach terminal recording", living)
	var body []string
	var hint string
	switch m.rec.stage {
	case "list":
		body, hint = m.recordingListRows(inner, rows-3), "j/k move · Enter plays it privately · Esc closes"
	case "confirm":
		title = tone("Attach terminal recording", living)
		body, hint = m.recordingConfirmRows(inner, rows-3), "Esc cancels"
		if len(m.rec.hits) == 0 {
			hint = "Enter attaches it to this draft · Esc cancels"
		}
	default:
		title = tone(plainClip("Terminal recording · "+domain.Clean(m.rec.ref.AltText), inner), living)
		if !m.rec.attach {
			title = tone(plainClip("Terminal recording · "+domain.Clean(m.rec.ref.AltText), inner), memoryColor)
		}
		body = m.recordingPlayRows(inner, rows-2)
		hint = "Space play/pause · Left/Right 5 s · 1/2 speed · Esc closes"
		if m.rec.attach {
			hint = "Space play/pause · Left/Right 5 s · 1/2 speed · Enter attach · Esc back"
		} else if len(m.rec.thread) > 1 {
			hint = "Space play/pause · Left/Right 5 s · 1/2 speed · j/k recording · Esc closes"
		}
	}
	out := []string{title}
	if m.rec.stage != "play" {
		out = append(out, "")
	}
	if room := rows - 1 - len(out); len(body) > room {
		body = body[:room]
	}
	out = append(out, body...)
	for len(out) < rows-1 {
		out = append(out, "")
	}
	out = append(out[:rows-1], tone(clip(hint), mutedColor))
	return strings.Join(out, "\n")
}

func (m model) recordingListRows(inner, capacity int) []string {
	switch {
	case m.rec.loading:
		return []string{"Loading recordings... Esc cancels."}
	case m.rec.message != "":
		return strings.Split(wrap(m.rec.message, inner), "\n")
	case len(m.rec.items) == 0:
		return strings.Split(wrap("No terminal recordings to attach. Record one in another terminal with: spindle record --caption TEXT", inner), "\n")
	}
	// One line explains what attaching does: the T11 review showed people
	// expect recorded shell lines to appear in the chat.
	note := plainClip("Attaches to this draft; it adds no chat messages.", inner)
	if capacity > 3 {
		capacity -= 2
	} else {
		note = ""
	}
	capacity = max(1, capacity)
	start := max(0, min(m.rec.index-capacity/2, len(m.rec.items)-capacity))
	var rows []string
	for i := start; i < len(m.rec.items) && len(rows) < capacity; i++ {
		item := m.rec.items[i]
		mark, line := "  ", recordingLine(item)
		if i == m.rec.index {
			mark = "> "
		}
		row := plainClip(mark+line, inner)
		if i == m.rec.index {
			row = tone(row, living)
		}
		rows = append(rows, row)
	}
	if note != "" {
		rows = append(rows, "", tone(note, mutedColor))
	}
	return rows
}

func recordingLine(item recordingItem) string {
	line := fmt.Sprintf("%s · %s · %s", domain.Clean(item.Ref.AltText), recordingClockText(time.Duration(item.Ref.DurationMS)*time.Millisecond), recordingCells(item.Ref))
	switch len(item.Hits) {
	case 0:
	case 1:
		line += " · 1 possible secret"
	default:
		line += fmt.Sprintf(" · %d possible secrets", len(item.Hits))
	}
	return line
}

func (m model) recordingConfirmRows(inner, capacity int) []string {
	rows := []string{plainClip("“"+domain.Clean(m.rec.ref.AltText)+"” · "+recordingClockText(time.Duration(m.rec.ref.DurationMS)*time.Millisecond)+" · "+recordingCells(m.rec.ref), inner), ""}
	if len(m.rec.hits) == 0 {
		rows = append(rows, strings.Split(wrap("No possible secrets were found by the scan. Attach this recording to the draft?", inner), "\n")...)
	} else {
		hits := strings.Split(wrap(m.rec.hits.String(), inner), "\n")
		if limit := max(1, capacity-6); len(hits) > limit {
			hits = hits[:limit]
		}
		rows = append(rows, tone(hits[0], amber))
		rows = append(rows, hits[1:]...)
		rows = append(rows, "", plainClip("Type a, then Enter, to attach. Esc cancels.", inner), "> "+m.rec.confirm+"_")
	}
	if m.rec.message != "" {
		rows = append(rows, "", plainClip(m.rec.message, inner))
	}
	return rows
}

func (m model) recordingPlayRows(inner, capacity int) []string {
	switch {
	case m.rec.unavailable:
		return recordingGoneRows(m.rec.ref)
	case m.rec.failed != "":
		return strings.Split(wrap(m.rec.failed, inner), "\n")
	case len(m.rec.frames) == 0:
		return []string{"Loading recording... Esc cancels."}
	}
	state := "Paused"
	if m.rec.state.Playing {
		state = "Playing"
		if !m.rec.complete && m.rec.state.Pos >= m.rec.loadedUntil {
			state = "Buffering"
		}
	}
	status := fmt.Sprintf("%s %s / %s · %dx · %s", state, recordingClockText(m.rec.state.Pos), recordingClockText(m.rec.state.Duration), m.rec.state.Speed, recordingCells(m.rec.ref))
	frame := m.rec.frames
	screen := (&play.Recording{Frames: frame, Duration: m.rec.state.Duration}).At(m.rec.state.Pos)
	plain := noColor() || asciiMode()
	text, err := play.Render(screen, plain)
	if err != nil {
		return strings.Split(wrap("This recording cannot be played: "+errBadFrames.Error()+".", inner), "\n")
	}
	lines := strings.Split(text, "\n")
	clipped := len(lines) > capacity-1
	if clipped {
		lines = lines[len(lines)-(capacity-1):]
	}
	for _, line := range lines {
		clipped = clipped || ansi.StringWidth(line) > inner
	}
	if clipped {
		status += " · clipped to fit"
	}
	rows := []string{tone(plainClip(status, inner), mutedColor)}
	for _, line := range lines {
		clip := ansi.Truncate(line, inner, "")
		if !plain && strings.Contains(clip, "\x1b") {
			clip += "\x1b[0m"
		}
		rows = append(rows, clip)
	}
	return rows
}

func noColor() bool { return os.Getenv("NO_COLOR") != "" }

func attachmentRefs(items []threadAttachment) []domain.MediaRef {
	refs := make([]domain.MediaRef, 0, len(items))
	for _, item := range items {
		refs = append(refs, item.ref)
	}
	return refs
}
