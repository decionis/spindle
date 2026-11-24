package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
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
	filter, prevFilter                             string // live-search filter for decisions pane; prevFilter is restored by Esc in the box
	busy                                           bool
	drafts                                         map[string]inputDraft
	draftKey, replyTarget                          string
	replyPick, replyParent                         string // reply marked in the thread; the reply being answered
	pendingActive                                  string
	sourceIDs                                      []string
	sourceEvents                                   bool
	attachments                                    []domain.MediaRef
	unreadItems                                    map[string]bool
	mediaCancel                                    context.CancelFunc
	mediaGeneration                                uint64
	mediaIndex                                     int
	mediaText, mediaError                          string
	mediaSource                                    string
	mediaLoading                                   bool
	attachPath, attachAlt                          string
	attachAltField                                 bool
	showSources                                    bool
	draftPath                                      string
	draftWriter                                    *draftWriter
	draftLoadErr                                   error
	draftRevision                                  uint64
	frozen                                         bool
	unread                                         int
	detailOffset                                   int
	liveOffset, contextOffset, inputCursor         int
	liveFollow, gatewayOffline                     bool
	reached                                        bool // the gateway answered at least once in this run
	returnPane                                     int
	summary, busyMode                              string
	selectedContext, sourceContext                 []domain.Message
	confirmedMessages                              []domain.Message
	confirmedReplies                               []domain.Article
	queuedID, queuedMode                           string
	overlay, overlayTarget, overlayTitle           string
	linkURL, exportPath                            string
	overlayOffset                                  int
	rec                                            recordingUI
	noticeAt                                       time.Time // when the current flash notice was set
	flashText                                      string    // a notice that expires; errors never do
	legacyDraftPath                                string    // older demo draft file, moved on first load
	retrying                                       bool      // the draft was already unconfirmed when sent
}
type inputDraft struct {
	mode, buffer, title, requestID, target string
	sources                                []string
	sourceEvents                           bool
	attachments                            []domain.MediaRef
	frozen                                 bool
	summary                                string
	context                                []domain.Message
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

// RunWithDrafts opens the terminal UI. An empty path uses the shared draft
// file for this gateway and workspace in the user cache.
func RunWithDrafts(url, path string) error {
	return run(url, path, "")
}

// RunWithLegacyDrafts opens the terminal UI with the shared draft file, and
// moves drafts from legacy (the old per-data-folder file) on first load, so
// `spindle demo --tui` and `spindle tui` see the same drafts.
func RunWithLegacyDrafts(url, legacy string) error {
	return run(url, "", legacy)
}

func run(url, path, legacy string) error {
	httpClient, err := client.New(url)
	if err != nil {
		return err
	}
	m := model{url: strings.TrimRight(url, "/"), client: httpClient, selected: map[string]bool{}, width: 120, height: 36, draftPath: path, legacyDraftPath: legacy, liveFollow: true}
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
			if neverSent(err) {
				return actionMsg{mode: mode, err: errNotSent}
			}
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

// errNotSent reports a send that provably never reached the gateway.
var errNotSent = errors.New("Spindle could not reach the workspace, so nothing was sent. Your draft is kept; Enter tries again.")

// neverSent is true only when no connection to the gateway was made, so the
// request cannot have been received. Errors after the request was written
// (timeouts, resets, lost replies) stay ambiguous.
func neverSent(err error) bool {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	var dns *net.DNSError
	return errors.As(err, &dns)
}

// clock is replaced in tests.
var clock = time.Now

const flashLifetime = 8 * time.Second

// flash shows a confirmation that expires and is cleared by the next
// navigation key. Errors are set on m.notice directly and stay.
func (m *model) flash(text string) {
	m.notice, m.flashText, m.noticeAt = text, text, clock()
}
func (m model) isFlash() bool {
	return m.notice != "" && m.notice == m.flashText && !m.noticeAt.IsZero()
}
func (m model) flashExpired() bool {
	return m.isFlash() && clock().Sub(m.noticeAt) >= flashLifetime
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

// liveFilter applies the search box text to the decisions pane as it changes.
func (m *model) liveFilter() {
	if m.mode != "search" {
		return
	}
	if filter := strings.TrimSpace(m.buffer); filter != m.filter {
		m.filter = filter
		m.threadCursor, m.detailOffset = 0, 0
	}
}

func (m *model) keepDraft() {
	if m.mode == "" || m.mode == "search" {
		return
	}
	if m.drafts == nil {
		m.drafts = map[string]inputDraft{}
	}
	m.drafts[m.draftKey] = inputDraft{
		mode: m.mode, buffer: m.buffer, title: m.title, requestID: m.requestID,
		target: m.replyTarget, sources: append([]string(nil), m.sourceIDs...), frozen: m.frozen,
		sourceEvents: m.sourceEvents, attachments: append([]domain.MediaRef(nil), m.attachments...), summary: m.summary, context: append([]domain.Message(nil), m.sourceContext...),
	}
}

func (m *model) input(mode string) {
	m.returnPane = m.pane
	m.draftKey, m.replyTarget, m.replyParent = mode, "", ""
	m.title, m.summary, m.sourceContext = "", "", nil
	m.sourceIDs = nil
	m.sourceEvents = false
	m.attachments = nil
	if mode == "reply" {
		if thread := m.active(); thread != nil {
			m.replyTarget = thread.Root.ID
			m.draftKey += ":" + m.replyTarget
			if picked, ok := m.pickedReply(thread); ok {
				m.replyParent = picked.ID
				m.draftKey += "#" + picked.ID
			}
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
		m.mode, m.buffer, m.title, m.summary = draft.mode, draft.buffer, draft.title, draft.summary
		m.requestID, m.replyTarget, m.sourceIDs = draft.requestID, draft.target, append([]string(nil), draft.sources...)
		m.sourceContext = append([]domain.Message(nil), draft.context...)
		m.sourceEvents = draft.sourceEvents
		m.attachments = append([]domain.MediaRef(nil), draft.attachments...)
		m.frozen = draft.frozen
		m.flash("Draft restored.")
	} else {
		m.mode, m.buffer, m.frozen = mode, "", false
		m.requestID = domain.NewID()
		m.notice = ""
		if mode == "title" {
			m.sourceContext = m.selectionContext()
			m.sourceEvents = true
			for _, message := range m.sourceContext {
				if message.EventID == "" {
					m.sourceEvents = false
				}
			}
			for _, message := range m.sourceContext {
				id := message.ID
				if m.sourceEvents {
					id = message.EventID
				}
				m.sourceIDs = append(m.sourceIDs, id)
			}
		}
	}
	if mode == "search" {
		m.buffer, m.prevFilter = m.filter, m.filter
	}
	if len(m.sourceContext) == 0 && len(m.sourceIDs) > 0 {
		for _, id := range m.sourceIDs {
			for _, message := range m.state.Messages {
				if (m.sourceEvents && message.EventID == id) || (!m.sourceEvents && message.ID == id) {
					m.sourceContext = append(m.sourceContext, message)
					break
				}
			}
		}
	}
	m.inputCursor = len(m.buffer)
	m.contextOffset = 0
	if mode == "chat" || mode == "title" {
		m.pane = 0
	} else {
		m.pane = 1
	}
}

func (m model) Update(message tea.Msg) (next tea.Model, command tea.Cmd) {
	defer func() {
		switch message.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, actionMsg, mediaUploadMsg:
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
		m.cancelMedia()
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		return m, m.fetch()
	case stateMsg:
		m.applyState(msg)
		return m, tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
	case mediaPreviewMsg:
		return m.applyMediaPreview(msg)
	case mediaUploadMsg:
		return m.applyMediaUpload(msg)
	case recordingListMsg:
		return m.applyRecordingList(msg)
	case recordingFramesMsg:
		return m.applyRecordingFrames(msg)
	case recordingTickMsg:
		return m.applyRecordingTick(msg)
	case actionMsg:
		return m.applyAction(msg)
	case tea.PasteMsg:
		if m.overlay == "attach-input" {
			m.insertAttachmentText(msg.Content)
			return m, nil
		}
		if m.overlay == "" && m.mode != "" && !m.busy && !m.frozen {
			m.insertText(msg.Content)
			m.liveFilter()
		}
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			m.cancelMedia()
			m.cancelRecording()
			return m, tea.Quit
		}
		if m.overlay == "attach-input" {
			return m.attachmentKey(msg)
		}
		if m.overlay == "recording" {
			return m.recordingKey(msg)
		}
		if m.overlay != "" {
			return m.overlayKey(msg.String())
		}
		if m.busy {
			if msg.String() == "esc" {
				m.keepDraft()
				m.mode, m.buffer = "", ""
				m.notice = "Draft kept. The current send is still pending."
			}
			if m.mode == "" || msg.String() == "tab" {
				m.navigate(msg.String())
			}
			return m, nil
		}
		if m.mode != "" {
			return m.editKey(msg)
		}
		return m.navigationKey(msg.String())
	}
	return m, nil
}
