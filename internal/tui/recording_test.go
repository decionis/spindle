package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"spindle.local/spindle/internal/domain"
)

func recRef(id, caption string, durationMS, cols, rows int) domain.MediaRef {
	return domain.MediaRef{Kind: domain.KindTerminalRecording, AssetID: id, Hash: strings.Repeat("b", 64), MIMEType: domain.RecordingMIMEType, Bytes: 500, Filename: "terminal-recording.cast", AltText: caption, AuthorID: "owner:test", Scope: "private", Locator: "spindle://test/" + id, DurationMS: durationMS, Cols: cols, Rows: rows}
}

type recHit struct {
	TimeMS int64  `json:"time_ms"`
	Line   int    `json:"line"`
	Rule   string `json:"rule"`
}

type recItem struct {
	ID         string          `json:"id"`
	Caption    string          `json:"caption"`
	DurationMS int             `json:"duration_ms"`
	Cols       int             `json:"cols"`
	Rows       int             `json:"rows"`
	Created    time.Time       `json:"created"`
	Hits       []recHit        `json:"hits"`
	Ref        domain.MediaRef `json:"ref"`
}

func newRecItem(id, caption string, durationMS int, hits ...recHit) recItem {
	return recItem{ID: id, Caption: caption, DurationMS: durationMS, Cols: 80, Rows: 24, Created: time.Unix(1_700_000_000, 0).UTC(), Hits: hits, Ref: recRef(id, caption, durationMS, 80, 24)}
}

// fakeGateway serves the recording routes the terminal client uses.
type fakeGateway struct {
	server  *httptest.Server
	mu      sync.Mutex
	items   []recItem
	queries []url.Values
	lists   atomic.Int32
	frames  func(t int64) string // first screen line at time t
	hold    chan struct{}        // when set, the frames route waits for the client to give up
	started chan struct{}
	stopped chan struct{}
	status  int // when set, the frames route fails with this status
	rawBody func(from, to int64) string
}

func newFakeGateway(t *testing.T, items ...recItem) *fakeGateway {
	g := &fakeGateway{items: items}
	g.frames = func(ms int64) string {
		switch {
		case ms >= 10000:
			return "phase three"
		case ms >= 5000:
			return "phase two"
		}
		return "phase one"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/recordings", func(w http.ResponseWriter, r *http.Request) {
		g.lists.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"recordings": g.items})
	})
	mux.HandleFunc("GET /api/recordings/frames", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.queries = append(g.queries, r.URL.Query())
		g.mu.Unlock()
		if g.hold != nil {
			close(g.started)
			<-r.Context().Done()
			close(g.stopped)
			return
		}
		if g.status != 0 {
			w.WriteHeader(g.status)
			_, _ = w.Write([]byte(`{"error":"attachment unavailable here; its caption and hash are still saved"}`))
			return
		}
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		to, _ := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
		w.Header().Set("Content-Type", "application/json")
		if g.rawBody != nil {
			_, _ = w.Write([]byte(g.rawBody(from, to)))
			return
		}
		const duration = 12000
		end := min(to, duration)
		var frames []string
		for ms := from; ms < end; ms += 250 {
			frames = append(frames, frameJSON(ms, 80, 24, g.frames(ms)))
		}
		frames = append(frames, frameJSON(end, 80, 24, g.frames(end)))
		_, _ = w.Write([]byte(`{"frames":[` + strings.Join(frames, ",") + `]}`))
	})
	g.server = httptest.NewServer(mux)
	t.Cleanup(g.server.Close)
	return g
}

func frameJSON(ms int64, cols, rows int, lines ...string) string {
	var spans []string
	for _, line := range lines {
		text, _ := json.Marshal(line)
		spans = append(spans, `[{"text":`+string(text)+`,"attrs":[],"fg":{"kind":"default"},"bg":{"kind":"default"}}]`)
	}
	return fmt.Sprintf(`{"ms":%d,"cols":%d,"rows":%d,"lines":[%s]}`, ms, cols, rows, strings.Join(spans, ","))
}

func (g *fakeGateway) frameQueries() []url.Values {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]url.Values(nil), g.queries...)
}

func (g *fakeGateway) model() model {
	m := baseModel()
	m.url, m.client = g.server.URL, g.server.Client()
	return m
}

// fakeClock moves 100 ms each time it is read, so playback needs no sleeping.
func useFakeClock(t *testing.T) {
	t.Helper()
	oldTick, oldClock := recordingTick, recordingClock
	var now atomic.Int64
	recordingTick = time.Millisecond
	recordingClock = func() time.Time {
		return time.Unix(1_700_000_000, 0).Add(time.Duration(now.Add(100)) * time.Millisecond)
	}
	t.Cleanup(func() { recordingTick, recordingClock = oldTick, oldClock })
}

func ctrl(m model, code rune) (model, tea.Cmd) {
	next, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: code, Mod: tea.ModCtrl}))
	return next.(model), cmd
}

func flatten(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, flatten(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// deliver runs a command, hands every message it produces to the model once,
// and returns the follow-up commands for the caller to run or ignore.
func deliver(m model, cmd tea.Cmd) (model, []tea.Cmd) {
	var next []tea.Cmd
	for _, msg := range flatten(cmd) {
		updated, c := m.Update(msg)
		m = updated.(model)
		if c != nil {
			next = append(next, c)
		}
	}
	return m, next
}

// settle runs commands until the model asks for none that finish without a tick.
func settle(m model, cmd tea.Cmd) model {
	m, _ = deliver(m, cmd)
	return m
}

// openList opens the attach overlay from a decision editor and loads the list.
func openList(t *testing.T, g *fakeGateway, mode string) model {
	t.Helper()
	m := g.model()
	m.input(mode)
	m, cmd := ctrl(m, 'r')
	if cmd == nil {
		t.Fatal("Ctrl+R started no list request")
	}
	m = settle(m, cmd)
	if m.overlay == "" || !strings.Contains(m.View().Content, "Attach terminal recording") {
		t.Fatalf("overlay not shown:\n%s", m.View().Content)
	}
	return m
}

// startPlaying presses Enter on the selected recording and loads its frames.
func startPlaying(t *testing.T, m model) model {
	t.Helper()
	m, cmd := key(m, tea.KeyEnter, "")
	if cmd == nil {
		t.Fatal("Enter on a recording requested no frames")
	}
	m, _ = deliver(m, cmd)
	return m
}

func pause(t *testing.T, m model) model {
	t.Helper()
	m, _ = key(m, ' ', " ")
	if !strings.Contains(m.View().Content, "Paused") {
		t.Fatalf("Space did not pause:\n%s", m.View().Content)
	}
	return m
}

func TestCtrlRListsRecordingsWithoutBlocking(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	g := newFakeGateway(t, newRecItem("rec-one", "Deploy retry demo", 12000), newRecItem("rec-two", "Second take", 65000, recHit{41000, 3, "private key header"}))
	m := g.model()
	m.input("title")
	m, cmd := ctrl(m, 'r')
	if g.lists.Load() != 0 {
		t.Fatal("Update fetched the list itself instead of returning a command")
	}
	if cmd == nil || m.overlay == "" {
		t.Fatal("Ctrl+R did not open the overlay with a command")
	}
	if loading := m.View().Content; !strings.Contains(loading, "Attach terminal recording") {
		t.Fatalf("overlay not drawn while loading:\n%s", loading)
	}
	m = settle(m, cmd)
	view := m.View().Content
	for _, want := range []string{"Attach terminal recording", "Deploy retry demo", "0:12", "80x24", "Second take", "1:05", "1 possible secret", "it adds no chat messages"} {
		if !strings.Contains(view, want) {
			t.Fatalf("list lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "private key header") || strings.Contains(view, "00:41") {
		t.Fatal("the list shows hit details before the review step")
	}
	if !strings.Contains(strings.Split(view, "Deploy retry demo")[0], ">") {
		t.Fatalf("first recording is not marked:\n%s", view)
	}
	m, _ = key(m, 'j', "j")
	if !strings.Contains(m.View().Content, "> Second take") {
		t.Fatalf("j did not move:\n%s", m.View().Content)
	}
	m, _ = key(m, 'k', "k")
	if !strings.Contains(m.View().Content, "> Deploy retry demo") {
		t.Fatalf("k did not move:\n%s", m.View().Content)
	}
	m, _ = key(m, tea.KeyEscape, "")
	if m.overlay != "" || m.mode != "title" {
		t.Fatal("Esc did not return to the editor with its draft")
	}
}

func TestCtrlRWorksInReplyEditorAndNotInChat(t *testing.T) {
	g := newFakeGateway(t, newRecItem("rec-one", "Reply demo", 12000))
	openList(t, g, "reply")
	m := g.model()
	m.input("chat")
	m, cmd := ctrl(m, 'r')
	if cmd != nil || m.overlay != "" {
		t.Fatal("Ctrl+R opened the overlay in the chat composer")
	}
}

func TestEmptyListSaysHowToRecord(t *testing.T) {
	g := newFakeGateway(t)
	m := openList(t, g, "title")
	if view := m.View().Content; !strings.Contains(view, "spindle record") {
		t.Fatalf("no hint:\n%s", view)
	}
}

func TestAttachedRecordingsAreNotOfferedAgain(t *testing.T) {
	g := newFakeGateway(t, newRecItem("rec-one", "Already here", 12000), newRecItem("rec-two", "Still free", 12000))
	m := g.model()
	m.input("title")
	m.attachments = []domain.MediaRef{recRef("rec-one", "Already here", 12000, 80, 24)}
	m, cmd := ctrl(m, 'r')
	m = settle(m, cmd)
	view := m.View().Content
	if strings.Contains(view, "Already here") || !strings.Contains(view, "Still free") {
		t.Fatalf("list offered an attached recording:\n%s", view)
	}
}

func TestEnterPlaysPrivatelyAndKeysSeekPauseAndChangeSpeed(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	g := newFakeGateway(t, newRecItem("rec-one", "Deploy retry demo", 12000))
	m := openList(t, g, "title")
	m = startPlaying(t, m)
	queries := g.frameQueries()
	if len(queries) != 1 || queries[0].Get("asset") != "rec-one" || queries[0].Get("from") != "0" || queries[0].Get("article") != "" {
		t.Fatalf("frame request: %v", queries)
	}
	if len(m.attachments) != 0 {
		t.Fatal("playing attached the recording")
	}
	m = pause(t, m)
	view := m.View().Content
	if !strings.Contains(view, "phase one") || !strings.Contains(view, "0:00 / 0:12") || !strings.Contains(view, "1x") {
		t.Fatalf("player view:\n%s", view)
	}
	m, _ = key(m, tea.KeyRight, "")
	if !strings.Contains(m.View().Content, "phase two") || !strings.Contains(m.View().Content, "0:05 / 0:12") {
		t.Fatalf("Right did not seek 5 s:\n%s", m.View().Content)
	}
	m, _ = key(m, tea.KeyRight, "")
	if !strings.Contains(m.View().Content, "phase three") {
		t.Fatal("second Right did not seek")
	}
	m, _ = key(m, tea.KeyLeft, "")
	if !strings.Contains(m.View().Content, "phase two") {
		t.Fatal("Left did not seek back")
	}
	m, _ = key(m, '2', "2")
	if !strings.Contains(m.View().Content, "2x") {
		t.Fatal("2 did not select double speed")
	}
	m, _ = key(m, '1', "1")
	if strings.Contains(m.View().Content, "2x") || !strings.Contains(m.View().Content, "1x") {
		t.Fatal("1 did not select normal speed")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if !strings.Contains(m.View().Content, "Deploy retry demo") || strings.Contains(m.View().Content, "phase two") {
		t.Fatalf("Esc did not go back to the list:\n%s", m.View().Content)
	}
}

func TestPlaybackAdvancesWithTheClockAndPausesAtTheEnd(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	useFakeClock(t)
	g := newFakeGateway(t, newRecItem("rec-one", "Deploy retry demo", 12000))
	m := openList(t, g, "title")
	m, cmd := key(m, tea.KeyEnter, "")
	m, next := deliver(m, cmd)
	seen := map[string]bool{}
	for i := 0; i < 400 && len(next) > 0; i++ {
		var more []tea.Cmd
		for _, c := range next {
			var out []tea.Cmd
			m, out = deliver(m, c)
			more = append(more, out...)
		}
		next = more
		for _, phase := range []string{"phase one", "phase two", "phase three"} {
			if strings.Contains(m.View().Content, phase) {
				seen[phase] = true
			}
		}
	}
	if len(seen) != 3 {
		t.Fatalf("playback did not run through all phases: %v\n%s", seen, m.View().Content)
	}
	if view := m.View().Content; !strings.Contains(view, "Paused") || !strings.Contains(view, "0:12 / 0:12") {
		t.Fatalf("playback did not stop at the end:\n%s", view)
	}
}

func TestEscCancelsAStaleFrameFetch(t *testing.T) {
	g := newFakeGateway(t, newRecItem("rec-one", "Deploy retry demo", 12000))
	g.hold, g.started, g.stopped = make(chan struct{}), make(chan struct{}), make(chan struct{})
	m := openList(t, g, "title")
	m, cmd := key(m, tea.KeyEnter, "")
	if cmd == nil || !strings.Contains(m.View().Content, "Loading") {
		t.Fatalf("no loading state:\n%s", m.View().Content)
	}
	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	select {
	case <-g.started:
	case <-time.After(3 * time.Second):
		t.Fatal("frame request never reached the gateway")
	}
	m, _ = key(m, tea.KeyEscape, "")
	select {
	case <-g.stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Esc did not cancel the request")
	}
	next, _ := m.Update(<-result)
	m = next.(model)
	view := m.View().Content
	if strings.Contains(view, "phase") || !strings.Contains(view, "Deploy retry demo") || m.overlay == "" {
		t.Fatalf("stale result changed the screen:\n%s", view)
	}
}

func TestNoHitsAttachNeedsOneConfirmationLine(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	g := newFakeGateway(t, newRecItem("rec-one", "Deploy retry demo", 12000))
	m := openList(t, g, "title")
	m, cmd := key(m, tea.KeyEnter, "") // opens the player only
	if len(m.attachments) != 0 {
		t.Fatal("Enter on the list attached")
	}
	m, _ = deliver(m, cmd)
	m, _ = key(m, tea.KeyEnter, "")
	if len(m.attachments) != 0 {
		t.Fatal("Enter in the player attached without a confirmation")
	}
	view := m.View().Content
	if !strings.Contains(view, "Attach") || !strings.Contains(view, "Deploy retry demo") || !strings.Contains(view, "Enter attaches") || !strings.Contains(view, "Esc cancels") {
		t.Fatalf("no confirmation line:\n%s", view)
	}
	if strings.Contains(view, "possible secret") && !strings.Contains(view, "No possible secrets") {
		t.Fatal("a clean recording was reported as having secrets")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if len(m.attachments) != 0 || m.overlay == "" {
		t.Fatal("Esc attached or closed everything")
	}
	m = startPlayingFrom(t, m)
	m, _ = key(m, tea.KeyEnter, "")
	m, _ = key(m, tea.KeyEnter, "")
	if len(m.attachments) != 1 || m.attachments[0].AssetID != "rec-one" || !m.attachments[0].IsRecording() || m.overlay != "" {
		t.Fatalf("confirmed attach failed: %+v overlay %q", m.attachments, m.overlay)
	}
	if m.attachments[0] != recRef("rec-one", "Deploy retry demo", 12000, 80, 24) {
		t.Fatal("the attached reference is not the gateway's reference")
	}
}

// startPlayingFrom is startPlaying for a model that may be on the list or
// already in the player.
func startPlayingFrom(t *testing.T, m model) model {
	t.Helper()
	if strings.Contains(m.View().Content, "Space") {
		return m
	}
	return startPlaying(t, m)
}

func TestHitsNeedTypedAThenEnterAndEscCancels(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	hits := []recHit{{41000, 3, "private key header"}, {70000, 12, "cloud access key"}}
	g := newFakeGateway(t, newRecItem("rec-one", "Leaky", 12000, hits...))
	m := openList(t, g, "summary")
	m = startPlaying(t, m)
	m, _ = key(m, tea.KeyEnter, "")
	view := m.View().Content
	want := "2 possible secrets at 00:41 (line 3) and 01:10 (line 12). Review before attaching."
	if !strings.Contains(view, want) {
		t.Fatalf("hit message missing:\n%s", view)
	}
	if strings.Contains(view, "private key header") || strings.Contains(view, "cloud access key") {
		t.Fatal("rule names or values are shown; only positions are allowed")
	}
	if !strings.Contains(view, "Type a, then Enter") {
		t.Fatalf("no instruction to type a:\n%s", view)
	}
	for _, step := range []string{"enter", "x", "enter", "a", "backspace", "enter"} {
		switch step {
		case "enter":
			m, _ = key(m, tea.KeyEnter, "")
		case "backspace":
			m, _ = key(m, tea.KeyBackspace, "")
		default:
			m = press(m, step)
		}
		if len(m.attachments) != 0 {
			t.Fatalf("attached after %q without a:Enter", step)
		}
	}
	m = press(m, "a")
	if len(m.attachments) != 0 {
		t.Fatal("typing a alone attached")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if len(m.attachments) != 0 {
		t.Fatal("Esc attached")
	}
	m = startPlayingFrom(t, m)
	m, _ = key(m, tea.KeyEnter, "")
	m = press(m, "a")
	m, _ = key(m, tea.KeyEnter, "")
	if len(m.attachments) != 1 || m.overlay != "" || m.mode != "summary" {
		t.Fatalf("a then Enter did not attach: %+v", m.attachments)
	}
}

func TestEditorListsAttachedRecordingAndCtrlKRemovesTheLast(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	g := newFakeGateway(t, newRecItem("rec-one", "Deploy retry demo", 12000))
	m := g.model()
	m.input("title")
	m.attachments = []domain.MediaRef{testMediaRef()}
	m, cmd := ctrl(m, 'r')
	m = settle(m, cmd)
	m = startPlaying(t, m)
	m, _ = key(m, tea.KeyEnter, "")
	m, _ = key(m, tea.KeyEnter, "")
	if len(m.attachments) != 2 {
		t.Fatalf("attachments %d", len(m.attachments))
	}
	view := m.View().Content
	for _, want := range []string{"Deploy retry demo", "1 image(s) attached", "Ctrl+R"} {
		if !strings.Contains(view, want) {
			t.Fatalf("editor lacks %q:\n%s", want, view)
		}
	}
	m, _ = ctrl(m, 'k')
	if len(m.attachments) != 1 || m.attachments[0].IsRecording() || strings.Contains(m.View().Content, "Deploy retry demo") {
		t.Fatalf("Ctrl+K did not remove the recording: %+v", m.attachments)
	}
	if !strings.Contains(m.notice, "removed") {
		t.Fatalf("notice %q", m.notice)
	}
}

func TestSavedDraftSendsTheRecordingAssetID(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	m := baseModel()
	m.url, m.client = server.URL, server.Client()
	m.input("reply")
	m.buffer = "Reply with a recording."
	m.attachments = []domain.MediaRef{recRef("rec-one", "Deploy retry demo", 12000, 80, 24)}
	_, command := m.submitInput()
	command()
	ids, _ := body["attachment_ids"].([]any)
	if len(ids) != 1 || ids[0] != "rec-one" {
		t.Fatalf("body %v", body)
	}
}

func recordingThread(ref domain.MediaRef) model {
	m := baseModel()
	m.pane = 1
	m.state.Threads = []domain.Thread{{Root: domain.Article{ID: "<root@spindle.local>", Subject: "Deploy decision", Body: "We keep one key.", Attachments: []domain.MediaRef{ref}}}}
	return m
}

func TestThreadShowsRecordingCard(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := recordingThread(recRef("rec-one", "Deploy retry demo", 65000, 80, 24))
	for _, size := range [][2]int{{120, 36}, {80, 24}} {
		m.width, m.height = size[0], size[1]
		view := m.View().Content
		if !strings.Contains(paneText(view, " "), "Terminal recording · Deploy retry demo · 1:05 · 80x24") {
			t.Fatalf("card missing at %dx%d:\n%s", size[0], size[1], view)
		}
	}
	m.width, m.height = 120, 36
	if strings.Contains(m.View().Content, "image(s)") {
		t.Fatal("a recording was counted as an image")
	}
	t.Setenv("SPINDLE_ASCII", "1")
	if view := m.View().Content; !strings.Contains(paneText(view, " "), "Terminal recording | Deploy retry demo | 1:05 | 80x24") {
		t.Fatalf("ASCII card missing:\n%s", view)
	}
}

func TestReplyRecordingGetsACardToo(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := recordingThread(recRef("rec-one", "Root take", 12000, 80, 24))
	m.state.Threads[0].Replies = []domain.Article{{ID: "<reply@spindle.local>", Author: "dev", Body: "See this.", Attachments: []domain.MediaRef{recRef("rec-two", "Reply take", 3000, 100, 30)}}}
	if view := m.View().Content; !strings.Contains(paneText(view, " "), "Terminal recording · Reply take · 0:03 · 100x30") {
		t.Fatalf("reply card missing:\n%s", view)
	}
}

func TestUnavailableRecordingKeepsCaptionAndHash(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	ref := recRef("rec-one", "Deploy retry demo", 12000, 80, 24)
	ref.Hash = strings.Repeat("c", 64)
	ref.Unavailable = true
	m := recordingThread(ref)
	view := m.View().Content
	for _, want := range []string{"Terminal recording no longer available", "Deploy retry demo"} {
		if !strings.Contains(paneText(view, " "), want) {
			t.Fatalf("unavailable card lacks %q:\n%s", want, view)
		}
	}
	if !strings.Contains(paneText(view, ""), strings.Repeat("c", 64)) {
		t.Fatalf("unavailable card lost the hash:\n%s", view)
	}
	g := newFakeGateway(t)
	m.url, m.client = g.server.URL, g.server.Client()
	m, cmd := key(m, 'm', "m")
	if cmd != nil {
		m, _ = deliver(m, cmd)
	}
	if len(g.frameQueries()) != 0 {
		t.Fatal("an unavailable recording was fetched")
	}
	view = m.View().Content
	if !strings.Contains(view, "Terminal recording no longer available") || !strings.Contains(view, "Deploy retry demo") || !strings.Contains(view, strings.Repeat("c", 64)) {
		t.Fatalf("player does not explain:\n%s", view)
	}
	m, _ = key(m, tea.KeyEscape, "")
	if m.overlay != "" {
		t.Fatal("Esc did not close")
	}
}

func TestMissingBytesAtPlayTimeShowTheSameMessage(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	g := newFakeGateway(t)
	g.status = http.StatusNotFound
	m := recordingThread(recRef("rec-one", "Deploy retry demo", 12000, 80, 24))
	m.url, m.client = g.server.URL, g.server.Client()
	m, cmd := key(m, 'm', "m")
	m, _ = deliver(m, cmd)
	view := m.View().Content
	if !strings.Contains(view, "Terminal recording no longer available") || !strings.Contains(view, "Deploy retry demo") {
		t.Fatalf("404 not explained:\n%s", view)
	}
}

func TestMPlaysTheThreadRecordingPrivately(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	g := newFakeGateway(t)
	m := recordingThread(recRef("rec-one", "Deploy retry demo", 12000, 80, 24))
	m.url, m.client = g.server.URL, g.server.Client()
	m, cmd := key(m, 'm', "m")
	if cmd == nil {
		t.Fatal("m on a recording requested no frames")
	}
	m, _ = deliver(m, cmd)
	q := g.frameQueries()
	if len(q) != 1 || q[0].Get("asset") != "rec-one" || q[0].Get("article") != "<root@spindle.local>" {
		t.Fatalf("frame request: %v", q)
	}
	m = pause(t, m)
	view := m.View().Content
	if !strings.Contains(view, "phase one") || strings.Contains(view, "Enter attach") {
		t.Fatalf("player view:\n%s", view)
	}
	m, _ = key(m, tea.KeyEnter, "")
	if len(m.attachments) != 0 || strings.Contains(m.View().Content, "Type a") {
		t.Fatal("the thread player offered to attach")
	}
	m, _ = key(m, tea.KeyEscape, "")
	if m.overlay != "" {
		t.Fatal("Esc did not return to the thread")
	}
}

// paneText returns the text of the right-most box of a view with its border
// and the line breaks of word wrapping removed, so a card that wraps in a
// narrow pane can still be checked as one string. glue joins the lines.
func paneText(view, glue string) string {
	var parts []string
	for _, line := range strings.Split(view, "\n") {
		line = strings.TrimSpace(line)
		for _, bar := range []string{"│", "|"} {
			if strings.HasPrefix(line, bar) && strings.HasSuffix(line, bar) && len(line) > 2*len(bar) {
				inner := strings.TrimSuffix(strings.TrimPrefix(line, bar), bar)
				if at := strings.LastIndex(inner, bar+" "+bar); at >= 0 {
					inner = inner[at+len(bar)+1+len(bar):]
				}
				parts = append(parts, strings.TrimSpace(inner))
				break
			}
		}
	}
	return strings.Join(parts, glue)
}

var anyEscape = regexp.MustCompile("\x1b")
var sgrOnly = regexp.MustCompile("\x1b\\[[0-9;:]*m")

func TestNoColorRenderingHasNoEscapeFromCapturedData(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	g := newFakeGateway(t, newRecItem("rec-one", "Styled", 12000))
	g.rawBody = func(from, to int64) string {
		return `{"frames":[{"ms":0,"cols":80,"rows":24,"lines":[[{"text":"bold red","attrs":["bold","underline"],"fg":{"kind":"16","index":1},"bg":{"kind":"rgb","r":1,"g":2,"b":3}}]]},{"ms":12000,"cols":80,"rows":24,"lines":[[{"text":"bold red","attrs":["bold"],"fg":{"kind":"16","index":1},"bg":{"kind":"default"}}]]}]}`
	}
	m := openList(t, g, "title")
	m = startPlaying(t, m)
	m = pause(t, m)
	view := m.View().Content
	if !strings.Contains(view, "bold red") {
		t.Fatalf("frame text missing:\n%s", view)
	}
	if anyEscape.MatchString(view) {
		t.Fatalf("NO_COLOR output contains an ESC: %q", view)
	}
}

func TestScriptAndOSC52TextRenderAsPlainTextOnly(t *testing.T) {
	for _, plain := range []bool{true, false} {
		if plain {
			t.Setenv("NO_COLOR", "1")
			t.Setenv("SPINDLE_ASCII", "1")
		} else {
			t.Setenv("NO_COLOR", "")
			t.Setenv("SPINDLE_ASCII", "")
		}
		g := newFakeGateway(t, newRecItem("rec-one", "Hostile", 12000))
		g.rawBody = func(from, to int64) string {
			return `{"frames":[{"ms":0,"cols":80,"rows":24,"lines":[[{"text":"<script>alert(1)</script>","attrs":["bold"],"fg":{"kind":"256","index":9},"bg":{"kind":"default"}}],[{"text":"]52;c;SGVsbG8= ]0;title","attrs":[],"fg":{"kind":"default"},"bg":{"kind":"default"}}]]}]}`
		}
		m := openList(t, g, "title")
		m = startPlaying(t, m)
		view := m.View().Content
		if !strings.Contains(view, "<script>alert(1)</script>") || !strings.Contains(view, "52;c;SGVsbG8=") {
			t.Fatalf("hostile text was altered or dropped (plain=%v):\n%s", plain, view)
		}
		if plain && anyEscape.MatchString(view) {
			t.Fatalf("ESC in plain output: %q", view)
		}
		if rest := sgrOnly.ReplaceAllString(view, ""); anyEscape.MatchString(rest) {
			t.Fatalf("an escape other than a Spindle SGR reached the screen: %q", rest)
		}
	}
}

func TestFrameWithAnEscapeByteIsRefusedNotDrawn(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("SPINDLE_ASCII", "")
	g := newFakeGateway(t, newRecItem("rec-one", "Hostile", 12000))
	g.rawBody = func(from, to int64) string {
		return `{"frames":[{"ms":0,"cols":80,"rows":24,"lines":[[{"text":"x\u001b]52;c;SGVsbG8=\u0007y","attrs":[],"fg":{"kind":"default"},"bg":{"kind":"default"}}]]}]}`
	}
	m := openList(t, g, "title")
	m = startPlaying(t, m)
	view := m.View().Content
	if strings.Contains(view, "52;c;") || strings.Contains(view, "\x07") {
		t.Fatalf("captured control bytes were drawn:\n%q", view)
	}
	if rest := sgrOnly.ReplaceAllString(view, ""); anyEscape.MatchString(rest) {
		t.Fatalf("ESC reached the screen: %q", rest)
	}
	if !strings.Contains(view, "cannot be played") {
		t.Fatalf("no refusal shown:\n%s", view)
	}
}

func TestAttributesAreRenderedWithSpindleSequencesInColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("SPINDLE_ASCII", "")
	g := newFakeGateway(t, newRecItem("rec-one", "Styled", 12000))
	g.rawBody = func(from, to int64) string {
		return `{"frames":[{"ms":0,"cols":80,"rows":24,"lines":[[{"text":"styled-text","attrs":["bold"],"fg":{"kind":"rgb","r":10,"g":20,"b":30},"bg":{"kind":"default"}}]]}]}`
	}
	m := openList(t, g, "title")
	m = startPlaying(t, m)
	view := m.View().Content
	if !strings.Contains(view, "\x1b[0;1;38;2;10;20;30mstyled-text") {
		t.Fatalf("styled span not drawn with the player's own SGR:\n%q", view)
	}
}

func TestOverlayFitsEveryStageAtBothSizes(t *testing.T) {
	for _, plain := range []bool{true, false} {
		if plain {
			t.Setenv("NO_COLOR", "1")
			t.Setenv("SPINDLE_ASCII", "1")
		} else {
			t.Setenv("NO_COLOR", "")
			t.Setenv("SPINDLE_ASCII", "")
		}
		for _, size := range [][2]int{{80, 24}, {120, 36}} {
			g := newFakeGateway(t, newRecItem("rec-one", strings.Repeat("A very long caption ", 8), 12000, recHit{41000, 3, "r"}, recHit{70000, 12, "r"}, recHit{80000, 13, "r"}, recHit{90000, 14, "r"}, recHit{99000, 15, "r"}, recHit{99500, 16, "r"}))
			var lines []string
			for i := 0; i < 100; i++ {
				lines = append(lines, strings.Repeat("W", 300))
			}
			g.rawBody = func(from, to int64) string {
				return `{"frames":[` + frameJSON(0, 300, 100, lines...) + `,` + frameJSON(12000, 300, 100, lines...) + `]}`
			}
			m := g.model()
			m.width, m.height = size[0], size[1]
			m.input("title")
			m.buffer = strings.Repeat("draft ", 30)
			m, cmd := ctrl(m, 'r')
			check := func(stage string) {
				t.Helper()
				view := m.View().Content
				if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] {
					t.Fatalf("%s at %dx%d (plain=%v) is %dx%d:\n%s", stage, size[0], size[1], plain, lipgloss.Width(view), lipgloss.Height(view), view)
				}
			}
			check("loading")
			m = settle(m, cmd)
			check("list")
			m = startPlaying(t, m)
			check("player")
			if view := m.View().Content; !strings.Contains(view, "Space") || !strings.Contains(view, "Esc") {
				t.Fatalf("player keys hidden at %dx%d:\n%s", size[0], size[1], view)
			}
			m, _ = key(m, tea.KeyEnter, "")
			check("confirm")
			if view := m.View().Content; !strings.Contains(view, "Esc") || !strings.Contains(view, "Enter") {
				t.Fatalf("confirm keys hidden at %dx%d:\n%s", size[0], size[1], view)
			}
			m = press(m, "a")
			check("typed")
			if view := m.View().Content; !strings.Contains(view, "a_") && !strings.Contains(view, "> a") {
				t.Fatalf("typed confirmation not visible at %dx%d:\n%s", size[0], size[1], view)
			}
		}
	}
}

func TestHelpAndFooterListCtrlR(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := baseModel()
	m = press(m, "?")
	m.overlayOffset = 0
	found := false
	for _, height := range []int{36, 60} {
		m.height = height
		found = found || strings.Contains(m.View().Content, "Ctrl+R")
	}
	if !found {
		t.Fatal("help does not list Ctrl+R")
	}
	for _, mode := range []string{"title", "reply"} {
		for _, size := range [][2]int{{80, 24}, {120, 36}} {
			m := baseModel()
			m.width, m.height = size[0], size[1]
			m.input(mode)
			if view := m.View().Content; !strings.Contains(view, "Ctrl+R") {
				t.Fatalf("editor (%s) at %dx%d does not show Ctrl+R:\n%s", mode, size[0], size[1], view)
			}
			if footer := strings.Join(m.footerRows(), "\n"); !strings.Contains(footer, "Ctrl+R") {
				t.Fatalf("footer mode hint lacks Ctrl+R in %s at %dx%d:\n%s", mode, size[0], size[1], footer)
			}
		}
	}
	m = baseModel()
	m.input("chat")
	if strings.Contains(strings.Join(m.footerRows(), "\n"), "Ctrl+R") {
		t.Fatal("the chat footer advertises a key that does nothing there")
	}
}
