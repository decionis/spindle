package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/access"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/termshare/hub"
	"spindle.local/spindle/internal/termshare/reason"
	"spindle.local/spindle/internal/termshare/screen"
)

// Limits of design.md (Limits and Live share routes).
const (
	maxOutputBytes   = 64 << 10
	linkTTL          = 30 * time.Minute
	viewerSessionTTL = 10 * time.Minute // longer than the 5-minute share limit
	maxLiveLinks     = 32
	seatHold         = 2 * time.Minute // a redeemed session keeps its seat this long before it connects
	streamWriteLimit = 10 * time.Second
)

// The texts viewers read for each wire value of POST /api/shares/{id}/stop live
// in package reason (N7). The client picks a key and never supplies text.

// parseStopReason reads the optional {"reason": key} body. An empty body means
// "stopped". Anything else that is not exactly one known key is refused.
func parseStopReason(rw http.ResponseWriter, r *http.Request) (string, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, 1024))
	if err != nil {
		reply(rw, 400, map[string]string{"error": "the stop request is too large or unreadable"})
		return "", false
	}
	bad := func() (string, bool) {
		reply(rw, 400, map[string]string{"error": "reason must be one of: " + strings.Join(reason.Keys(), ", ")})
		return "", false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return reason.TextStopped, true
	}
	var in map[string]json.RawMessage
	if json.Unmarshal(body, &in) != nil || len(in) != 1 {
		if len(in) == 0 && in != nil { // {}
			return reason.TextStopped, true
		}
		return bad()
	}
	raw, has := in["reason"]
	var key string
	if !has || json.Unmarshal(raw, &key) != nil {
		return bad()
	}
	text, known := reason.Text(key)
	if !known {
		return bad()
	}
	return text, true
}

type liveShare struct {
	id      string
	hub     *hub.Share
	started time.Time // wall time, for the owner's reply
	hstart  time.Time // share clock, for elapsed time
	endedAt time.Time // share clock; set once the hub reports Done. Guarded by shareManager.mu.
	viewers []*seat   // redeemed viewer sessions in joining order. Guarded by shareManager.mu.
}

func (s *liveShare) ended() bool {
	select {
	case <-s.hub.Done():
		return true
	default:
		return false
	}
}

// seat is one redeemed viewer session. It holds a place in the share until it
// connects, then the place is the hub viewer of its stream.
type seat struct {
	share     *liveShare
	id        string // opaque id the owner sees; unrelated to the session token (N3)
	created   time.Time
	joinedMS  int64     // share clock, for "joined at mm:ss"
	key       string    // session key, to forget the session in the ledger
	expires   time.Time // when the session ends; zero until the code is exchanged
	connected bool
	streams   int                // open watch streams of this session
	gone      bool               // the owner removed it
	removed   chan struct{}      // closed on removal, so a stream ends at once
	cancel    context.CancelFunc // of the current stream
	done      chan struct{}      // closed when the current stream has left the hub
}

// shareManager keeps the gateway's one live share and its viewer links. All
// of it is in memory: a share does not survive a gateway restart. Only the
// viewerLedger does, so a returning viewer can be told why (N2).
type shareManager struct {
	hosted    bool
	publicURL string
	now       func() time.Time
	clock     hub.Clock // nil means the real clock
	newScreen func(cols, rows int) screen.Screen
	heartbeat time.Duration
	links     *access.Links
	linkTTL   time.Duration // linkTTL in production; a test may shorten it (N8)
	ledger    *viewerLedger // viewer sessions that outlive a restart (N2)

	mu    sync.Mutex
	cur   *liveShare // active until its render goroutine has exited
	prev  *liveShare // the last finished share, for status and late viewers
	seats []*seat    // redeemed sessions of cur that have not connected yet
}

func newShareManager(config Config, hosted bool) *shareManager {
	m := &shareManager{hosted: hosted, publicURL: config.PublicURL, now: config.Now, clock: config.ShareClock, newScreen: config.ShareScreen, heartbeat: config.ShareHeartbeat}
	if m.now == nil {
		m.now = time.Now
	}
	if m.heartbeat <= 0 {
		m.heartbeat = DefaultShareHeartbeat
	}
	m.linkTTL = linkTTL
	if config.ShareLinkTTL > 0 {
		m.linkTTL = config.ShareLinkTTL
	}
	m.links = access.NewLinks(m.now)
	m.ledger = openLedger(config.SharesPath, m.now)
	return m
}

func (m *shareManager) clockNow() time.Time {
	if m.clock != nil {
		return m.clock.Now()
	}
	return time.Now()
}

// Refusals that are not the link store's.
type shareBusyError struct{ stopping bool }

func (e *shareBusyError) Error() string {
	if e.stopping {
		return "the previous share is still shutting down; try again in a moment"
	}
	return "a share is already running; stop it before starting another"
}

type shareEndedError struct{ reason string }

func (e *shareEndedError) Error() string {
	if e.reason == "" {
		return "this share has ended"
	}
	return "this share has ended: " + e.reason
}

type shareFullError struct{}

func (shareFullError) Error() string {
	return fmt.Sprintf("this share is full: %d viewers at most", hub.MaxViewers)
}

// create starts the share. A share counts as active until its render
// goroutine has exited, because that goroutine can run on inside the emulator
// for seconds after Stop (T12 review).
func (m *shareManager) create(cols, rows int) (*liveShare, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur != nil {
		return nil, &shareBusyError{stopping: m.cur.ended()}
	}
	s := &liveShare{id: domain.NewID(), started: m.now(), hstart: m.clockNow()}
	s.hub = hub.New(hub.Config{Cols: cols, Rows: rows, Clock: m.clock, NewScreen: m.newScreen})
	m.cur, m.seats = s, nil
	go m.reap(s)
	return s, nil
}

// reap notes when the share ended and frees the slot once Wait returns.
func (m *shareManager) reap(s *liveShare) {
	<-s.hub.Done()
	m.mu.Lock()
	s.endedAt = m.clockNow()
	m.mu.Unlock()
	s.hub.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur == s {
		m.prev, m.cur, m.seats = s, nil, nil
	}
}

func (m *shareManager) find(id string) *liveShare {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.findLocked(id)
}

func (m *shareManager) findLocked(id string) *liveShare {
	switch {
	case m.cur != nil && m.cur.id == id:
		return m.cur
	case m.prev != nil && m.prev.id == id:
		return m.prev
	}
	return nil
}

func (m *shareManager) elapsed(s *liveShare) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !s.endedAt.IsZero() {
		return s.endedAt.Sub(s.hstart)
	}
	return m.clockNow().Sub(s.hstart)
}

// pendingLocked counts redeemed sessions of s that still hold a seat.
func (m *shareManager) pendingLocked(s *liveShare) int {
	now, n := m.now(), 0
	kept := m.seats[:0]
	for _, st := range m.seats {
		if st.connected || st.gone || st.share != s || now.Sub(st.created) >= seatHold {
			continue
		}
		kept = append(kept, st)
		n++
	}
	m.seats = kept
	return n
}

// redeem exchanges a link code for a viewer session. The code is used up only
// when a seat is available.
func (m *shareManager) redeem(code string) (string, *liveShare, time.Time, error) {
	var granted *liveShare
	var joined *seat
	raw, _, expires, err := m.links.Redeem(code, viewerSessionTTL, func(scope string) (any, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		s := m.findLocked(scope)
		if s == nil {
			return nil, &shareEndedError{}
		}
		if s.ended() {
			return nil, &shareEndedError{reason: s.hub.Reason()}
		}
		if s.hub.Audience()+m.pendingLocked(s) >= hub.MaxViewers {
			return nil, shareFullError{}
		}
		st := &seat{share: s, id: domain.NewID(), created: m.now(), joinedMS: m.clockNow().Sub(s.hstart).Milliseconds(), removed: make(chan struct{})}
		m.seats = append(m.seats, st)
		s.viewers = append(s.viewers, st)
		granted, joined = s, st
		return st, nil
	})
	if err == nil {
		m.mu.Lock()
		joined.key, joined.expires = access.SessionKey(raw), expires
		m.mu.Unlock()
	}
	return raw, granted, expires, err
}

// restartedFor reports whether raw is a viewer session this gateway issued for
// share id in an earlier run, and the share is not here now. Any other token
// or id gets the usual refusal, so the answer reveals nothing about other shares.
func (m *shareManager) restartedFor(raw, id string) bool {
	if raw == "" {
		return false
	}
	shareID, ok := m.ledger.shareOf(access.SessionKey(raw))
	return ok && shareID == id && m.find(id) == nil
}

// attach gives the session a hub viewer. A stream already open for the same
// session is closed first, so a reconnect never needs a second seat.
func (m *shareManager) attach(st *seat, cancel context.CancelFunc, done chan struct{}) (*hub.Viewer, error) {
	m.mu.Lock()
	prevCancel, prevDone := st.cancel, st.done
	st.cancel, st.done = cancel, done
	m.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
		select {
		case <-prevDone:
		case <-time.After(2 * time.Second):
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st.connected = true
	if st.gone {
		return nil, errViewerRemoved
	}
	v, err := st.share.hub.Join()
	var full *hub.FullError
	if errors.As(err, &full) {
		return nil, shareFullError{}
	}
	if err == nil {
		st.streams++
	}
	return v, err
}

// detach notes that one stream of the session has ended.
func (m *shareManager) detach(st *seat) {
	m.mu.Lock()
	st.streams--
	m.mu.Unlock()
}

var errViewerRemoved = errors.New("the owner removed this viewer")

// viewerInfo is one viewer as the owner sees it: an opaque id and when it
// joined. Nothing about the person or the device is kept (N3).
type viewerInfo struct {
	ID       string `json:"id"`
	Joined   string `json:"joined"`
	JoinedMS int64  `json:"joined_ms"`
	Watching bool   `json:"watching"`
}

// statusOf is what the owner reads about a share: audience, time used and left,
// the viewers, and why it ended once it has.
func (m *shareManager) statusOf(s *liveShare) map[string]any {
	ended := s.ended()
	elapsed := m.elapsed(s)
	remaining := max(hub.TimeLimit-elapsed, 0)
	viewers := []viewerInfo{}
	if ended {
		remaining = 0
	} else {
		viewers = m.viewerList(s)
	}
	return map[string]any{
		"id": s.id, "audience": s.hub.Audience(), "elapsed_ms": elapsed.Milliseconds(), "remaining_ms": remaining.Milliseconds(),
		"ended": ended, "reason": s.hub.Reason(), "viewers": viewers,
	}
}

// viewerList lists the viewers of s whose sessions still work, in joining order.
func (m *shareManager) viewerList(s *liveShare) []viewerInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	out := []viewerInfo{}
	kept := s.viewers[:0]
	for _, st := range s.viewers {
		if st.gone || (!st.expires.IsZero() && !now.Before(st.expires)) {
			continue
		}
		kept = append(kept, st)
		out = append(out, viewerInfo{ID: st.id, Joined: st.created.UTC().Format(time.RFC3339Nano), JoinedMS: st.joinedMS, Watching: st.streams > 0})
	}
	s.viewers = kept
	return out
}

// removeViewer ends one viewer's stream and revokes its session, so its link
// and cookie cannot join again. It reports whether the viewer was there.
func (m *shareManager) removeViewer(s *liveShare, id string) bool {
	m.mu.Lock()
	var st *seat
	for _, v := range s.viewers {
		if v.id == id && !v.gone {
			st = v
			break
		}
	}
	if st == nil {
		m.mu.Unlock()
		return false
	}
	st.gone = true
	close(st.removed)
	key := st.key
	m.mu.Unlock()
	m.links.Revoke(func(data any) bool { return data == any(st) })
	if key != "" {
		m.ledger.remove(key)
	}
	return true
}

// viewerGone is the reason to give a stream whose session no longer works.
func (m *shareManager) viewerGone(st *seat) string {
	select {
	case <-st.removed:
		return reason.TextRemoved
	default:
		return reason.TextSessionExpired
	}
}

// viewerCookiePath is the watch stream of the viewer's own share and nothing
// else, so the browser never sends the cookie to the owner's routes (including
// /api/shares/{id}/links, /stop and the rest under /api/shares/{id}/). The
// redeem route needs no viewer cookie, so an owner who opens a viewing link in
// the same browser keeps the workspace.
func viewerCookiePath(shareID string) string { return "/api/shares/" + shareID + "/watch" }

// viewerCookieName: the __Host- prefix requires Path=/, so hosted mode uses
// __Secure-, which still requires the Secure attribute.
func viewerCookieName(hosted bool) string {
	if hosted {
		return "__Secure-spindle-viewer"
	}
	return "spindle-viewer"
}

func (g *guard) viewerCookie(r *http.Request) string {
	if c, err := r.Cookie(viewerCookieName(g.access != nil)); err == nil {
		return c.Value
	}
	return ""
}

// viewerOf returns the share a valid viewer session belongs to.
func (g *guard) viewerOf(r *http.Request) (string, bool) {
	raw := g.viewerCookie(r)
	if raw == "" || g.shares == nil {
		return "", false
	}
	scope, _, _, err := g.shares.links.Session(raw)
	return scope, err == nil
}

// viewerMay lists what a viewer session can reach beyond the public pages:
// the watch stream of its own share (GET only) and the code exchange.
func viewerMay(method, path, shareID string) bool {
	return (method == "GET" && path == "/api/shares/"+shareID+"/watch") || (method == "POST" && path == "/api/share-session")
}

func refuse(rw http.ResponseWriter, status int, code string, err error) {
	reply(rw, status, map[string]string{"error": capitalize(err.Error()), "reason": code})
}

func capitalize(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-32) + s[1:]
}

type sizeBody struct {
	Cols *int `json:"cols"`
	Rows *int `json:"rows"`
}

func (b sizeBody) valid() (int, int, bool) {
	if b.Cols == nil || b.Rows == nil || *b.Cols < 1 || *b.Cols > screen.MaxCols || *b.Rows < 1 || *b.Rows > screen.MaxRows {
		return 0, 0, false
	}
	return *b.Cols, *b.Rows, true
}

type watchEvent struct {
	ElapsedMS int64         `json:"elapsed_ms"`
	Frame     *frameJSON    `json:"frame,omitempty"`
	Skipped   bool          `json:"skipped,omitempty"`
	Ended     *watchEndedJS `json:"ended,omitempty"`
}

type watchEndedJS struct {
	Reason string `json:"reason"`
	// ViewerOnly says the share goes on and only this viewer's session ended
	// (removed by the owner, or expired), so the page must not claim the share ended.
	ViewerOnly bool `json:"viewer_only,omitempty"`
}

func endedEvent(text string) *watchEndedJS {
	return &watchEndedJS{Reason: text, ViewerOnly: text == reason.TextRemoved || text == reason.TextSessionExpired}
}

func shareRoutes(mux *http.ServeMux, g *guard) {
	m := g.shares

	// owner returns the share named in the path, or replies 404.
	owner := func(rw http.ResponseWriter, r *http.Request) *liveShare {
		s := m.find(r.PathValue("id"))
		if s == nil {
			reply(rw, 404, map[string]string{"error": "no such share"})
		}
		return s
	}
	gone := func(rw http.ResponseWriter, s *liveShare) {
		reply(rw, 410, map[string]string{"error": "this share has ended: " + s.hub.Reason(), "reason": s.hub.Reason()})
	}

	// Publisher routes. The guard has already limited them to the owner: in
	// hosted mode device and viewer sessions are refused, and every unsafe
	// request needs the same-origin client header (and the CSRF value when it
	// comes with a cookie). On loopback demo only the header applies.
	mux.HandleFunc("POST /api/shares", func(rw http.ResponseWriter, r *http.Request) {
		var in sizeBody
		if !decode(rw, r, &in) {
			return
		}
		cols, rows, ok := in.valid()
		if !ok {
			reply(rw, 400, map[string]string{"error": fmt.Sprintf("cols must be 1 to %d and rows 1 to %d", screen.MaxCols, screen.MaxRows)})
			return
		}
		s, err := m.create(cols, rows)
		var busy *shareBusyError
		if errors.As(err, &busy) {
			code := "running"
			if busy.stopping {
				code = "stopping"
			}
			refuse(rw, 409, code, err)
			return
		}
		reply(rw, 201, map[string]any{"id": s.id, "started": s.started.UTC().Format(time.RFC3339Nano)})
	})
	mux.HandleFunc("POST /api/shares/{id}/output", func(rw http.ResponseWriter, r *http.Request) {
		s := owner(rw, r)
		if s == nil {
			return
		}
		if s.ended() {
			gone(rw, s)
			return
		}
		_ = http.NewResponseController(rw).SetReadDeadline(time.Now().Add(10 * time.Second))
		r.Body = http.MaxBytesReader(rw, r.Body, maxOutputBytes)
		data, err := io.ReadAll(r.Body)
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			reply(rw, 413, map[string]string{"error": fmt.Sprintf("send at most %d bytes per request", maxOutputBytes)})
			return
		}
		if err != nil {
			reply(rw, 400, map[string]string{"error": "could not read the output"})
			return
		}
		if err := s.hub.Write(data); err != nil {
			gone(rw, s)
			return
		}
		rw.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/shares/{id}/resize", func(rw http.ResponseWriter, r *http.Request) {
		s := owner(rw, r)
		if s == nil {
			return
		}
		var in sizeBody
		if !decode(rw, r, &in) {
			return
		}
		cols, rows, ok := in.valid()
		if !ok {
			reply(rw, 400, map[string]string{"error": fmt.Sprintf("cols must be 1 to %d and rows 1 to %d", screen.MaxCols, screen.MaxRows)})
			return
		}
		if err := s.hub.Resize(cols, rows); err != nil {
			gone(rw, s)
			return
		}
		rw.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/shares/{id}", func(rw http.ResponseWriter, r *http.Request) {
		s := owner(rw, r)
		if s == nil {
			return
		}
		reply(rw, 200, m.statusOf(s))
	})
	// The workspace panel asks this to learn whether a share is active. A share
	// that has stopped but whose render goroutine is still running is not.
	mux.HandleFunc("GET /api/shares", func(rw http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		cur := m.cur
		m.mu.Unlock()
		if cur == nil || cur.ended() {
			reply(rw, 200, map[string]any{"active": false})
			return
		}
		out := m.statusOf(cur)
		out["active"] = true
		reply(rw, 200, out)
	})
	// The owner removes one viewer. The viewer reads why, within a second, and
	// its session is revoked so the same link and cookie cannot join again.
	mux.HandleFunc("POST /api/shares/{id}/viewers/{vid}/remove", func(rw http.ResponseWriter, r *http.Request) {
		s := owner(rw, r)
		if s == nil {
			return
		}
		if s.ended() || !m.removeViewer(s, r.PathValue("vid")) {
			reply(rw, 404, map[string]string{"error": "no such viewer"})
			return
		}
		reply(rw, 200, map[string]any{"removed": true})
	})
	mux.HandleFunc("POST /api/shares/{id}/links", func(rw http.ResponseWriter, r *http.Request) {
		s := owner(rw, r)
		if s == nil {
			return
		}
		if s.ended() {
			gone(rw, s)
			return
		}
		code, expires, err := m.links.Issue(s.id, m.linkTTL, maxLiveLinks)
		if err != nil {
			reply(rw, 429, map[string]string{"error": "too many unused viewer links; wait for one to expire", "reason": "too_many"})
			return
		}
		base := "http://" + r.Host
		if g.access != nil {
			base = g.config.PublicURL
		}
		// The code goes in the fragment, which browsers never send to a server
		// and which does not reach logs or Referer headers.
		reply(rw, 200, map[string]any{"url": base + "/watch#code=" + code, "expires": expires})
	})
	mux.HandleFunc("POST /api/shares/{id}/stop", func(rw http.ResponseWriter, r *http.Request) {
		s := owner(rw, r)
		if s == nil {
			return
		}
		reason, ok := parseStopReason(rw, r)
		if !ok {
			return
		}
		s.hub.Stop(reason)
		reply(rw, 200, map[string]any{"id": s.id, "ended": true, "reason": s.hub.Reason()})
	})

	// Viewer routes. The guard lets a viewer session reach these two only.
	mux.HandleFunc("POST /api/share-session", func(rw http.ResponseWriter, r *http.Request) {
		if !g.allowRedeem(r) {
			rw.Header().Set("Retry-After", "60")
			reply(rw, 429, map[string]string{"error": "too many attempts; try again in a minute", "reason": "rate_limited"})
			return
		}
		var in struct {
			Code string `json:"code"`
		}
		if !decode(rw, r, &in) {
			return
		}
		raw, s, expires, err := m.redeem(in.Code)
		var ended *shareEndedError
		switch {
		case err == nil:
		case errors.Is(err, access.ErrLinkUnknown):
			refuse(rw, 404, "unknown", errors.New("this viewing link is not valid"))
			return
		case errors.Is(err, access.ErrLinkUsed):
			refuse(rw, 410, "used", errors.New("this viewing link was already used"))
			return
		case errors.Is(err, access.ErrLinkExpired):
			refuse(rw, 410, "expired", errors.New("this viewing link has expired"))
			return
		case errors.As(err, &ended):
			refuse(rw, 410, "ended", err)
			return
		case errors.As(err, new(shareFullError)):
			refuse(rw, 409, "full", err)
			return
		default:
			reply(rw, 500, map[string]string{"error": "could not join the share"})
			return
		}
		m.ledger.add(access.SessionKey(raw), s.id, expires)
		http.SetCookie(rw, &http.Cookie{Name: viewerCookieName(g.access != nil), Value: raw, Path: viewerCookiePath(s.id), Secure: g.access != nil, HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: int(viewerSessionTTL.Seconds())})
		reply(rw, 200, map[string]any{"share_id": s.id, "elapsed_ms": m.elapsed(s).Milliseconds(), "expires": expires})
	})
	mux.HandleFunc("GET /api/shares/{id}/watch", func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			reply(rw, 405, map[string]string{"error": "use GET"})
			return
		}
		id := r.PathValue("id")
		raw := g.viewerCookie(r)
		scope, data, _, err := m.links.Session(raw)
		st, _ := data.(*seat)
		if raw == "" || err != nil || scope != id || st == nil {
			if m.restartedFor(raw, id) {
				// The gateway restarted and took the share with it. Say so
				// once, in the shape the page already reads, and end.
				rw.Header().Set("Content-Type", "text/event-stream")
				rw.WriteHeader(200)
				body, _ := json.Marshal(watchEvent{Ended: &watchEndedJS{Reason: reason.TextGatewayRestarted}})
				_, _ = fmt.Fprintf(rw, "data: %s\n\n", body)
				return
			}
			reply(rw, 403, map[string]string{"error": "open the viewing link again to watch this share"})
			return
		}
		flusher, ok := rw.(http.Flusher)
		if !ok {
			reply(rw, 500, map[string]string{"error": "streaming unavailable"})
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		done := make(chan struct{})
		defer close(done) // runs after Leave below, so a reconnect sees the seat free
		v, err := m.attach(st, cancel, done)
		rc := http.NewResponseController(rw)
		send := func(ev watchEvent) bool {
			body, err := json.Marshal(ev)
			if err != nil {
				return false
			}
			_ = rc.SetWriteDeadline(time.Now().Add(streamWriteLimit))
			if _, err := fmt.Fprintf(rw, "data: %s\n\n", body); err != nil {
				return false
			}
			flusher.Flush()
			return true
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		rw.Header().Set("X-Accel-Buffering", "no")
		var stopped *hub.StoppedError
		switch {
		case errors.As(err, &stopped):
			rw.WriteHeader(200)
			send(watchEvent{ElapsedMS: m.elapsed(st.share).Milliseconds(), Ended: endedEvent(stopped.Reason)})
			return
		case errors.Is(err, errViewerRemoved):
			rw.WriteHeader(200)
			send(watchEvent{ElapsedMS: m.elapsed(st.share).Milliseconds(), Ended: endedEvent(reason.TextRemoved)})
			return
		case errors.As(err, new(shareFullError)):
			refuse(rw, 409, "full", err)
			return
		case err != nil:
			reply(rw, 500, map[string]string{"error": "could not join the share"})
			return
		}
		defer v.Leave()
		defer m.detach(st)
		rw.WriteHeader(200)

		valid := func() bool {
			s, _, _, err := m.links.Session(raw)
			return err == nil && s == id
		}
		end := func(text string) {
			send(watchEvent{ElapsedMS: m.elapsed(st.share).Milliseconds(), Ended: endedEvent(text)})
		}
		beat := time.NewTicker(m.heartbeat)
		defer beat.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-st.removed:
				end(reason.TextRemoved)
				return
			case <-beat.C:
				if !valid() {
					end(m.viewerGone(st))
					return
				}
				_ = rc.SetWriteDeadline(time.Now().Add(streamWriteLimit))
				if _, err := fmt.Fprint(rw, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			case msg, open := <-v.Messages():
				if !open {
					return
				}
				if !valid() {
					end(m.viewerGone(st))
					return
				}
				ms := msg.Elapsed.Milliseconds()
				switch msg.Kind {
				case hub.KindFrame:
					f, err := frameOf(ms, msg.Frame)
					if err != nil {
						end(reason.TextUnsafeScreen)
						return
					}
					if !send(watchEvent{ElapsedMS: ms, Frame: &f}) {
						return
					}
				case hub.KindSkipped:
					if !send(watchEvent{ElapsedMS: ms, Skipped: true}) {
						return
					}
				case hub.KindEnded:
					end(msg.Reason)
					return
				}
			}
		}
	})
}
