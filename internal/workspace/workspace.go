// Package workspace coordinates the two wire protocols. NNTP is authoritative
// for decisions; the outbox persists operations before any network call and the
// JSON cache keeps the last confirmed view readable offline.
package workspace

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/wire"
)

var ErrUnavailable = errors.New("service unavailable")
var ErrConflict = errors.New("request conflicts with an existing record")

type Config struct {
	WorkspaceID       string // stable identifier for this workspace; used as outbox key
	IRC, NNTP         string
	Cache             string // path for JSON article/message cache (offline reading)
	Store             string // path for SQLite outbox; use ":memory:" in tests
	Nick              string
	Lab               bool
	IRCAuth, NNTPAuth wire.Credentials
	RootCAs           *x509.CertPool
}
type cache struct {
	Messages []domain.Message `json:"messages"`
	Articles []domain.Article `json:"articles"`
	Handoffs []domain.Handoff `json:"handoffs"`
}
type Snapshot struct {
	WorkspaceID       string             `json:"workspace_id"`
	Nick              string             `json:"nick"`
	Name              string             `json:"name"`
	Channel           string             `json:"channel"`
	Group             string             `json:"group"`
	Messages          []domain.Message   `json:"messages"`
	Threads           []domain.Thread    `json:"threads"`
	Handoffs          []domain.Handoff   `json:"handoffs"`
	Trace             []domain.Trace     `json:"trace"`
	IRCOnline         bool               `json:"irc_online"`
	NNTPOnline        bool               `json:"nntp_online"`
	Lab               bool               `json:"lab"`
	Notice            string             `json:"notice"`
	Pending           []PendingOperation `json:"pending_operations"`
	PendingDeliveries int                `json:"pending_deliveries"`
}

type Workspace struct {
	mu                    sync.Mutex
	op                    sync.Mutex
	config                Config
	data                  cache
	db                    *store.Store
	irc                   *wire.IRCClient
	news                  wire.NNTP
	ircOnline, nntpOnline bool
	notice                string
	trace                 []domain.Trace
	listeners             map[chan struct{}]bool
	cancel                context.CancelFunc
	done                  chan struct{}
	pending               []PendingOperation
	pendingDeliveries     int
}

func Open(parent context.Context, cfg Config) (*Workspace, error) {
	if !wire.ValidNick(cfg.Nick) {
		return nil, errors.New("choose an IRC nickname starting with a letter, followed by up to 24 letters, numbers, underscores or hyphens")
	}
	if cfg.WorkspaceID == "" {
		cfg.WorkspaceID = "default"
	}
	storePath := cfg.Store
	if storePath == "" {
		storePath = cfg.Cache + ".db" // sensible default beside the JSON cache
		if cfg.Cache == "" {
			storePath = ":memory:"
		}
	}
	db, err := store.Open(storePath)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	w := &Workspace{config: cfg, db: db, data: cache{Messages: []domain.Message{}, Articles: []domain.Article{}, Handoffs: []domain.Handoff{}}, trace: []domain.Trace{}, listeners: map[chan struct{}]bool{}, done: make(chan struct{})}
	if err := domain.LoadJSON(cfg.Cache, &w.data); err != nil {
		_ = db.Close()
		return nil, err
	}
	w.news = wire.NNTP{Endpoint: cfg.NNTP, Trace: w.addTrace, Auth: cfg.NNTPAuth, RootCAs: cfg.RootCAs}
	ctx, cancel := context.WithCancel(parent)
	w.cancel = cancel
	w.connect(ctx)
	_ = w.Refresh(ctx)
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				w.connect(ctx)
				_ = w.Refresh(ctx)
			}
		}
	}()
	return w, nil
}

func (w *Workspace) Close() {
	w.cancel()
	<-w.done
	w.mu.Lock()
	c := w.irc
	w.mu.Unlock()
	if c != nil {
		c.Close()
	}
	_ = w.db.Close()
}

func (w *Workspace) connect(ctx context.Context) {
	w.mu.Lock()
	online := w.ircOnline
	old := w.irc
	w.mu.Unlock()
	if online {
		return
	}
	if old != nil {
		old.Close()
	}
	c, err := wire.ConnectIRCWithOptions(ctx, w.config.IRC, w.config.Nick, wire.IRCOptions{Auth: w.config.IRCAuth, RootCAs: w.config.RootCAs}, w.addTrace, w.ingest, func(err error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.ircOnline = false
		w.notice = "Live connection lost. Saved decisions remain available."
		w.notifyLocked()
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.irc = nil
		w.ircOnline = false
		w.notice = "IRC unavailable: " + err.Error()
		w.notifyLocked()
		return
	}
	w.irc = c
	w.ircOnline = true
	w.notifyLocked()
}

func (w *Workspace) addTrace(protocol, direction, detail string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.trace = append(w.trace, domain.Trace{Protocol: protocol, Direction: direction, Detail: domain.Clean(detail), Time: time.Now().UTC()})
	if len(w.trace) > 24 {
		w.trace = w.trace[len(w.trace)-24:]
	}
}

func (w *Workspace) notifyLocked() {
	for ch := range w.listeners {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
func (w *Workspace) Subscribe() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	w.mu.Lock()
	w.listeners[ch] = true
	w.mu.Unlock()
	return ch, func() { w.mu.Lock(); delete(w.listeners, ch); w.mu.Unlock() }
}

func (w *Workspace) ingest(m domain.Message) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, old := range w.data.Messages {
		if old.ID == m.ID {
			return
		}
	}
	next := w.data
	next.Messages = append(append([]domain.Message(nil), w.data.Messages...), m)
	if len(next.Messages) > 200 {
		next.Messages = next.Messages[len(next.Messages)-200:]
	}
	if err := domain.SaveJSON(w.config.Cache, next); err != nil {
		w.notice = "Live receipt could not be cached: " + err.Error()
		w.notifyLocked()
		return
	}
	w.data = next
	w.notifyLocked()
}

func (w *Workspace) Snapshot() Snapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	// JSON serialization occurs after the lock. These slices are copied; their
	// immutable elements are replaced, never edited in place.
	return Snapshot{WorkspaceID: w.config.WorkspaceID, Nick: w.config.Nick, Name: "Spindle", Channel: domain.Channel, Group: domain.Group, Messages: append([]domain.Message{}, w.data.Messages...), Threads: domain.Threads(w.data.Articles), Handoffs: append([]domain.Handoff{}, w.data.Handoffs...), Trace: append([]domain.Trace{}, w.trace...), IRCOnline: w.ircOnline, NNTPOnline: w.nntpOnline, Lab: w.config.Lab, Notice: w.notice, Pending: append([]PendingOperation{}, w.pending...), PendingDeliveries: w.pendingDeliveries}
}

func (w *Workspace) Refresh(ctx context.Context) error {
	w.op.Lock()
	defer w.op.Unlock()
	defer w.updatePending()
	err := w.refresh(ctx)
	if err == nil {
		w.recoverPending(ctx)
	}
	w.deliverPending(ctx)
	return err
}
func (w *Workspace) refresh(ctx context.Context) error {
	articles, err := w.news.Articles(ctx)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.nntpOnline = false
		w.notice = "Archive offline. Showing the last confirmed local copy."
		w.notifyLocked()
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	changed := !reflect.DeepEqual(articles, w.data.Articles) || !w.nntpOnline
	if changed {
		next := w.data
		next.Articles = articles
		if err = domain.SaveJSON(w.config.Cache, next); err != nil {
			w.notice = "Archive read succeeded, but local persistence failed."
			w.notifyLocked()
			return err
		}
		w.data = next
	}
	w.nntpOnline = true
	if w.ircOnline {
		w.notice = ""
	}
	if changed {
		w.notifyLocked()
	}
	return nil
}

func (w *Workspace) Send(ctx context.Context, text, requestID string) (domain.Message, error) {
	if err := domain.ValidateText(text, 360, false); err != nil {
		return domain.Message{}, err
	}
	if !domain.ValidRequestID(requestID) {
		return domain.Message{}, errors.New("a request ID is required")
	}
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	for _, old := range w.data.Messages {
		if old.RequestID == requestID && old.Author == w.config.Nick {
			w.mu.Unlock()
			if old.Text != text {
				return domain.Message{}, ErrConflict
			}
			return old, nil
		}
	}
	c, online := w.irc, w.ircOnline
	w.mu.Unlock()
	if !online || c == nil {
		return domain.Message{}, fmt.Errorf("%w: IRC is offline", ErrUnavailable)
	}
	m, err := c.Send(ctx, text, "terminal", requestID)
	if err != nil {
		return m, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	w.mu.Lock()
	cached := false
	for _, old := range w.data.Messages {
		if old.ID == m.ID {
			cached = true
		}
	}
	w.mu.Unlock()
	if !cached {
		return m, fmt.Errorf("%w: server accepted message but local cache failed", ErrUnavailable)
	}
	return m, nil
}

func (w *Workspace) Handoff(rootID string) (domain.Handoff, error) {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	found := false
	for _, a := range w.data.Articles {
		if a.ID == rootID && len(a.References) == 0 {
			found = true
		}
	}
	if !found {
		return domain.Handoff{}, errors.New("decision not found")
	}
	for _, h := range w.data.Handoffs {
		if h.ThreadID == rootID && h.Status != "revoked" && time.Since(h.Time) < 24*time.Hour {
			return h, nil
		}
	}
	h := domain.Handoff{ID: domain.NewID(), ThreadID: rootID, Status: "ready", Time: time.Now().UTC()}
	next := w.data
	next.Handoffs = append(append([]domain.Handoff(nil), w.data.Handoffs...), h)
	if len(next.Handoffs) > 100 {
		next.Handoffs = next.Handoffs[len(next.Handoffs)-100:]
	}
	if err := domain.SaveJSON(w.config.Cache, next); err != nil {
		return h, err
	}
	w.data = next
	w.notifyLocked()
	return h, nil
}

func (w *Workspace) PhoneReply(ctx context.Context, ticket, text, requestID string) (domain.Article, error) {
	return w.phoneReply(ctx, ticket, text, requestID, "phone-simulator")
}

func (w *Workspace) DeviceReply(ctx context.Context, ticket, text, requestID string) (domain.Article, error) {
	return w.phoneReply(ctx, ticket, text, requestID, "phone")
}

func (w *Workspace) phoneReply(ctx context.Context, ticket, text, requestID, origin string) (domain.Article, error) {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	var handoff domain.Handoff
	for _, h := range w.data.Handoffs {
		if h.ID == ticket {
			handoff = h
		}
	}
	w.mu.Unlock()
	if handoff.ID == "" || handoff.Status == "revoked" || time.Since(handoff.Time) > 24*time.Hour {
		return domain.Article{}, errors.New("handoff expired or unavailable")
	}
	return w.reply(ctx, handoff.ThreadID, text, requestID, origin, ticket)
}

func (w *Workspace) Revoke(ticket string) error {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.data
	next.Handoffs = append([]domain.Handoff(nil), w.data.Handoffs...)
	found := false
	for i, h := range next.Handoffs {
		if h.ID == ticket {
			next.Handoffs[i].Status = "revoked"
			found = true
		}
	}
	if !found {
		return errors.New("handoff not found")
	}
	if err := domain.SaveJSON(w.config.Cache, next); err != nil {
		return err
	}
	w.data = next
	w.notifyLocked()
	return nil
}

// PhoneState exposes only the explicitly selected live handoff. Hosted
// authentication and provider identity checks are enforced by their adapters.
func (w *Workspace) PhoneState(ticket string) (PhoneSnapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, h := range w.data.Handoffs {
		if h.ID != ticket || h.Status == "revoked" || time.Since(h.Time) >= 24*time.Hour {
			continue
		}
		for _, thread := range domain.Threads(w.data.Articles) {
			if thread.Root.ID == h.ThreadID {
				return PhoneSnapshot{Thread: thread, Handoff: h, NNTPOnline: w.nntpOnline}, nil
			}
		}
	}
	return PhoneSnapshot{}, errors.New("this handoff has ended or expired; start another from the workspace")
}

type PhoneSnapshot struct {
	Thread     domain.Thread  `json:"thread"`
	Handoff    domain.Handoff `json:"handoff"`
	NNTPOnline bool           `json:"nntp_online"`
}

func (w *Workspace) Article(id string) (domain.Article, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.data.Articles {
		if a.ID == id {
			return a, true
		}
	}
	return domain.Article{}, false
}

func (w *Workspace) Export(id string) (string, error) {
	s := w.Snapshot()
	for _, t := range s.Threads {
		if t.Root.ID != id {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# %s\n\nMessage-ID: %s\nNewsgroup: %s\nCaptured: %s\n\n%s\n", t.Root.Subject, t.Root.ID, t.Root.Group, t.Root.Time.Format(time.RFC3339), t.Root.Body)
		for _, r := range t.Replies {
			fmt.Fprintf(&b, "\n## Reply from %s (%s)\n\nMessage-ID: %s\nReferences: %s\n\n%s\n", r.Author, r.Origin, r.ID, strings.Join(r.References, " "), r.Body)
		}
		return b.String(), nil
	}
	return "", errors.New("decision not found")
}
