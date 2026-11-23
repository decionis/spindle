package web

import (
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/access"
	"spindle.local/spindle/internal/telegram"
	"spindle.local/spindle/internal/termshare/hub"
	"spindle.local/spindle/internal/termshare/screen"
	"spindle.local/spindle/internal/workspace"
)

type Config struct {
	// RecordingDeadline bounds one recording render (T7). Zero means 10 s.
	RecordingDeadline time.Duration
	PublicURL         string
	OwnerToken        string
	SessionsPath      string
	Telegram          *telegram.Bridge
	// Test hooks for live sharing (T13). Zero values mean the real clock, the
	// real emulator and a 15 s heartbeat.
	Now            func() time.Time
	ShareClock     hub.Clock
	ShareScreen    func(cols, rows int) screen.Screen
	ShareHeartbeat time.Duration
	// SharesPath is a small file of hashed viewer sessions, so a viewer that
	// reconnects after a gateway restart reads "ended" and not 403 (N2). Empty
	// keeps it in memory only.
	SharesPath string
	// ShareLinkTTL is a test-only lifetime for viewer links (N8). Zero, or
	// anything not positive, means the 30 minutes of production.
	ShareLinkTTL time.Duration
}

// DefaultShareHeartbeat is the SSE comment interval of GET /api/shares/{id}/watch.
const DefaultShareHeartbeat = 15 * time.Second

type guard struct {
	config   Config
	access   *access.Manager
	w        *workspace.Workspace
	shares   *shareManager
	mu       sync.Mutex
	attempts map[string][]time.Time
	redeems  map[string][]time.Time // separate budget for POST /api/share-session
}

func newGuard(w *workspace.Workspace, config Config) (*guard, error) {
	g := &guard{config: config, w: w, attempts: map[string][]time.Time{}, redeems: map[string][]time.Time{}}
	if config.PublicURL == "" {
		return g, nil
	}
	u, err := url.Parse(config.PublicURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("public-url must be a single HTTPS origin")
	}
	g.config.PublicURL = "https://" + u.Host
	g.access, err = access.Open(config.SessionsPath, config.OwnerToken)
	if err != nil {
		return nil, err
	}
	return g, nil
}

func (g *guard) originAllowed(r *http.Request) bool {
	if g.access != nil {
		if r.TLS == nil || "https://"+r.Host != g.config.PublicURL {
			return false
		}
		return r.Header.Get("Origin") == "" || r.Header.Get("Origin") == g.config.PublicURL
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin == "http://"+r.Host
	}
	return true
}

func (g *guard) credentials(r *http.Request) (access.Session, string) {
	if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && g.access.IsOwner(bearer) {
		return access.Session{Kind: "owner"}, "" // Explicit API credentials do not use cookies.
	}
	// Device requests use their separate cookie even when opened in an owner's
	// browser, so a preview does not accidentally grant the full workspace.
	names := []string{"__Host-spindle-owner", "__Host-spindle-device"}
	if r.Header.Get("X-Spindle-Device") == "1" || r.URL.Path == "/api/device-session" {
		names = []string{"__Host-spindle-device", "__Host-spindle-owner"}
	}
	for _, name := range names {
		cookie, err := r.Cookie(name)
		if err != nil {
			continue
		}
		session, err := g.access.Lookup(cookie.Value)
		if err == nil {
			return session, cookie.Value
		}
	}
	return access.Session{}, ""
}

func (g *guard) allowedTicket(session access.Session, ticket string) bool {
	if session.Kind == "owner" {
		return true
	}
	if session.Kind != "device" || session.Ticket != ticket {
		return false
	}
	_, err := g.w.PhoneState(ticket)
	return err == nil
}

func (g *guard) ticket(r *http.Request, ticket string) bool {
	if g.access == nil {
		return true
	}
	session, _ := g.credentials(r)
	return g.allowedTicket(session, ticket)
}

func (g *guard) authorize(rw http.ResponseWriter, r *http.Request) bool {
	if !g.originAllowed(r) {
		reply(rw, 403, map[string]string{"error": "request does not match the configured gateway origin"})
		return false
	}
	unsafe := r.Method != "GET" && r.Method != "HEAD"
	if unsafe && r.Header.Get("X-Spindle-Client") != "1" {
		reply(rw, 403, map[string]string{"error": "missing same-origin client header"})
		return false
	}
	path := r.URL.Path
	public := path == "/" || path == "/login" || path == "/phone" || path == "/watch" || strings.HasPrefix(path, "/static/") || path == "/api/health" || path == "/api/login" || (path == "/api/device-session" && unsafe)
	if g.access == nil {
		// Loopback demo has no sign-in, so a request without a viewer session
		// is the owner's. A request that carries a viewer session is not.
		if id, ok := g.viewerOf(r); ok && !public && !viewerMay(r.Method, path, id) {
			reply(rw, 403, map[string]string{"error": "a viewing link can only watch its own share"})
			return false
		}
		return true
	}
	if public || (path == "/api/share-session" && unsafe) {
		return true
	}
	session, raw := g.credentials(r)
	if session.Kind == "" {
		if id, ok := g.viewerOf(r); ok {
			// A viewer has no owner or device sign-in; only the watch stream
			// of its own share is open to it.
			if !viewerMay(r.Method, path, id) {
				reply(rw, 403, map[string]string{"error": "a viewing link can only watch its own share"})
				return false
			}
			return true
		}
		if path == "/app" {
			http.Redirect(rw, r, "/login", http.StatusSeeOther)
		} else {
			reply(rw, 401, map[string]string{"error": "sign in to continue; your draft is kept"})
		}
		return false
	}
	if session.Kind == "device" && !((path == "/api/handoff" && !unsafe) || (strings.HasPrefix(path, "/api/handoff/media/") && !unsafe) || (path == "/api/handoff/recordings/frames" && !unsafe) || path == "/api/handoff/reply" || path == "/api/handoff/revoke" || path == "/api/device-session") {
		reply(rw, 403, map[string]string{"error": "this device can only access its selected thread"})
		return false
	}
	if unsafe && raw != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Spindle-CSRF")), []byte(access.CSRF(raw))) != 1 {
		reply(rw, 403, map[string]string{"error": "session check failed; reload before retrying"})
		return false
	}
	return true
}

func sessionCookie(rw http.ResponseWriter, raw string, session access.Session) {
	name := "__Host-spindle-owner"
	if session.Kind == "device" {
		name = "__Host-spindle-device"
	}
	http.SetCookie(rw, &http.Cookie{Name: name, Value: raw, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: session.Expires, MaxAge: max(1, int(time.Until(session.Expires).Seconds()))})
}

func (g *guard) allowLogin(r *http.Request) bool { return g.allow(g.attempts, r) }

// allowRedeem is the same per-client limit, counted apart from sign-in.
func (g *guard) allowRedeem(r *http.Request) bool { return g.allow(g.redeems, r) }

func (g *guard) allow(book map[string][]time.Time, r *http.Request) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for ip, attempts := range book {
		kept := attempts[:0]
		for _, at := range attempts {
			if now.Sub(at) < time.Minute {
				kept = append(kept, at)
			}
		}
		if len(kept) == 0 {
			delete(book, ip)
		} else {
			book[ip] = kept
		}
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if len(book[ip]) >= 10 || len(book) >= 256 {
		return false
	}
	book[ip] = append(book[ip], now)
	return true
}

func (g *guard) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/session", func(rw http.ResponseWriter, r *http.Request) {
		if g.access == nil {
			reply(rw, 200, map[string]any{"hosted": false})
			return
		}
		session, raw := g.credentials(r)
		reply(rw, 200, map[string]any{"hosted": true, "kind": session.Kind, "csrf": access.CSRF(raw), "expires": session.Expires})
	})
	mux.HandleFunc("POST /api/login", func(rw http.ResponseWriter, r *http.Request) {
		if g.access == nil {
			http.NotFound(rw, r)
			return
		}
		if !g.allowLogin(r) {
			rw.Header().Set("Retry-After", "60")
			reply(rw, 429, map[string]string{"error": "too many attempts; try again in a minute"})
			return
		}
		var in struct {
			Token string `json:"token"`
		}
		if !decode(rw, r, &in) {
			return
		}
		if !g.access.IsOwner(in.Token) {
			reply(rw, 401, map[string]string{"error": "access token was not accepted"})
			return
		}
		raw, session, err := g.access.OwnerSession()
		if err != nil {
			reply(rw, 503, map[string]string{"error": "could not save a session"})
			return
		}
		sessionCookie(rw, raw, session)
		reply(rw, 200, map[string]string{"csrf": access.CSRF(raw)})
	})
	mux.HandleFunc("POST /api/logout", func(rw http.ResponseWriter, r *http.Request) {
		if g.access == nil {
			reply(rw, 200, map[string]bool{"signed_out": true})
			return
		}
		_, raw := g.credentials(r)
		if err := g.access.Revoke(raw); err != nil {
			reply(rw, 503, map[string]string{"error": "could not end the session"})
			return
		}
		http.SetCookie(rw, &http.Cookie{Name: "__Host-spindle-owner", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		reply(rw, 200, map[string]bool{"signed_out": true})
	})
	mux.HandleFunc("POST /api/device-links", func(rw http.ResponseWriter, r *http.Request) {
		if g.access == nil {
			http.NotFound(rw, r)
			return
		}
		var in struct {
			Ticket string `json:"ticket_id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		if _, err := g.w.PhoneState(in.Ticket); err != nil {
			reply(rw, 410, map[string]string{"error": err.Error()})
			return
		}
		code, expires, err := g.access.DeviceCode(in.Ticket)
		if err != nil {
			finish(rw, nil, err)
			return
		}
		reply(rw, 200, map[string]any{"url": g.config.PublicURL + "/phone#pair=" + code, "expires": expires})
	})
	mux.HandleFunc("POST /api/device-session", func(rw http.ResponseWriter, r *http.Request) {
		if g.access == nil {
			http.NotFound(rw, r)
			return
		}
		if !g.allowLogin(r) {
			reply(rw, 429, map[string]string{"error": "too many attempts; try again in a minute"})
			return
		}
		var in struct {
			Code string `json:"code"`
		}
		if !decode(rw, r, &in) {
			return
		}
		raw, session, err := g.access.Redeem(in.Code, func(ticket string) bool { _, err := g.w.PhoneState(ticket); return err == nil })
		if err != nil {
			reply(rw, 410, map[string]string{"error": "pairing link expired or was already used"})
			return
		}
		sessionCookie(rw, raw, session)
		reply(rw, 200, map[string]any{"ticket_id": session.Ticket, "csrf": access.CSRF(raw), "hosted": true})
	})
	mux.HandleFunc("GET /api/device-session", func(rw http.ResponseWriter, r *http.Request) {
		if g.access == nil {
			reply(rw, 200, map[string]any{"hosted": false})
			return
		}
		session, raw := g.credentials(r)
		if !g.allowedTicket(session, session.Ticket) || session.Ticket == "" {
			reply(rw, 410, map[string]string{"error": "this device handoff has ended"})
			return
		}
		reply(rw, 200, map[string]any{"ticket_id": session.Ticket, "csrf": access.CSRF(raw), "hosted": true})
	})
}
