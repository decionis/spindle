// Package workspace coordinates the two wire protocols. NNTP is authoritative
// for decisions; the outbox persists operations before any network call and the
// JSON cache keeps the last confirmed view readable offline.
package workspace

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/media"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/wire"
)

var ErrUnavailable = errors.New("service unavailable")
var ErrConflict = errors.New("request conflicts with an existing record")

type Config struct {
	WorkspaceID       string // stable identifier for this workspace; used as outbox key
	NetworkID         string // optional stable IRC identity across endpoint changes
	IRC, NNTP         string
	Cache             string // path for JSON article/message cache (offline reading)
	Store             string // path for SQLite outbox; use ":memory:" in tests
	Nick              string
	Lab               bool
	IRCAuth, NNTPAuth wire.Credentials
	RootCAs           *x509.CertPool
}
type ArchiveSync struct {
	Cursor int64  `json:"cursor"`
	High   int64  `json:"high"`
	Count  int64  `json:"count"`
	More   bool   `json:"more"`
	Source string `json:"source,omitempty"`
}
type cache struct {
	Archive  ArchiveSync      `json:"archive_sync"`
	Messages []domain.Message `json:"messages"`
	Articles []domain.Article `json:"articles,omitempty"` // legacy; now in SQLite
	Handoffs []domain.Handoff `json:"handoffs"`
	// Hidden lists decision Message-IDs removed from this workspace. The
	// articles stay on the NNTP server, so they are kept here as a list
	// instead of deleted; otherwise the next archive sync would bring them back.
	Hidden []string `json:"hidden,omitempty"`
	// SourceRetentionDays is 0 to keep received messages forever (default).
	SourceRetentionDays int `json:"source_retention_days,omitempty"`
}
type Snapshot struct {
	Hosted            bool               `json:"hosted,omitempty"`
	Archive           ArchiveSync        `json:"archive_sync"`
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
	mu            sync.Mutex
	op            sync.Mutex
	config        Config
	data          cache
	db            *store.Store
	media         *media.Service
	lastRetention time.Time
	// failArchiveWrite is a test hook that makes the next archive write fail.
	failArchiveWrite      func() error
	irc                   *wire.IRCClient
	news                  wire.NNTP
	ircOnline, nntpOnline bool
	ircFailures           int       // consecutive failed IRC connects
	retryAfter            time.Time // no IRC attempt before this time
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
	mediaPath := ""
	if storePath != ":memory:" {
		mediaPath = storePath + ".assets"
	}
	w.media, err = media.Open(mediaPath, cfg.WorkspaceID)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open media store: %w", err)
	}
	if err := domain.LoadJSON(cfg.Cache, &w.data); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := w.loadArchive(parent); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open archive cache: %w", err)
	}
	// Upgrade the retained cache into the durable source/receipt journal.
	for i, m := range w.data.Messages {
		network := m.NetworkID
		if network == "" {
			network = receiptNetwork(cfg)
		}
		m = m.WithIdentity(network)
		w.data.Messages[i] = m
		if err := db.RecordMessage(parent, cfg.WorkspaceID, network, m, m.Author == cfg.Nick); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	w.news = wire.NNTP{Endpoint: cfg.NNTP, Trace: w.addTrace, Auth: cfg.NNTPAuth, RootCAs: cfg.RootCAs}
	ctx, cancel := context.WithCancel(parent)
	w.cancel = cancel
	w.connect(ctx)
	_ = w.Refresh(ctx)
	go func() {
		defer close(w.done)
		timer := time.NewTimer(w.nextRefresh())
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				w.connect(ctx)
				_ = w.Refresh(ctx)
				timer.Reset(w.nextRefresh())
			}
		}
	}()
	return w, nil
}

// refreshInterval is the steady-state poll. catchUpDelay is used while the
// archive cursor is behind the server, so a large group finishes loading in
// seconds instead of one 64-article page every refreshInterval. Each Refresh
// stays bounded to one page and releases the operation lock between pages,
// so user actions are not starved during catch-up. The pause only has to let
// a waiting user action take the lock; at 50 ms it was most of a 10,000-article
// catch-up (157 pages, about 7.8 s of sleep). Over a real network each page
// is paced by its own round trips as well.
const (
	refreshInterval = 3 * time.Second
	catchUpDelay    = 10 * time.Millisecond
)

func (w *Workspace) nextRefresh() time.Duration {
	w.mu.Lock()
	behind := w.data.Archive.More && w.nntpOnline
	w.mu.Unlock()
	if behind {
		return catchUpDelay
	}
	return refreshInterval
}

// ArchiveBehind reports whether more archive history remains to be read. It is
// cheap: unlike Snapshot it does not assemble threads.
func (w *Workspace) ArchiveBehind() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.data.Archive.More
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
	retryAfter := w.retryAfter
	w.mu.Unlock()
	if online {
		return
	}
	if time.Now().Before(retryAfter) {
		return // backing off after repeated connection failures
	}
	if old != nil {
		old.Close()
	}
	c, err := wire.ConnectIRCWithOptions(ctx, w.config.IRC, w.config.Nick, wire.IRCOptions{NetworkID: receiptNetwork(w.config), Auth: w.config.IRCAuth, RootCAs: w.config.RootCAs}, w.addTrace, w.ingest, func(err error) {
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
		w.ircFailures++
		w.retryAfter = time.Now().Add(reconnectDelay(w.ircFailures, rand.Float64))
		w.notice = "IRC unavailable: " + err.Error()
		w.notifyLocked()
		return
	}
	w.irc = c
	w.ircOnline = true
	w.ircFailures, w.retryAfter = 0, time.Time{}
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
	m = m.WithIdentity(receiptNetwork(w.config))
	w.mu.Lock()
	defer w.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	err := w.db.RecordMessage(ctx, w.config.WorkspaceID, receiptNetwork(w.config), m, m.Author == w.config.Nick)
	cancel()
	if err != nil {
		w.notice = "Live receipt could not be persisted. Delivery may have occurred."
		w.notifyLocked()
		return
	}
	for _, old := range w.data.Messages {
		if old.Key() == m.Key() {
			return
		}
	}
	next := w.data
	next.Messages = append(append([]domain.Message(nil), w.data.Messages...), m)
	if len(next.Messages) > 200 {
		next.Messages = next.Messages[len(next.Messages)-200:]
	}
	if err := w.saveCache(next); err != nil {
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
	return Snapshot{Archive: w.data.Archive, WorkspaceID: w.config.WorkspaceID, Nick: w.config.Nick, Name: "Spindle", Channel: domain.Channel, Group: domain.Group, Messages: append([]domain.Message{}, w.data.Messages...), Threads: domain.Threads(w.visibleArticlesLocked()), Handoffs: append([]domain.Handoff{}, w.data.Handoffs...), Trace: append([]domain.Trace{}, w.trace...), IRCOnline: w.ircOnline, NNTPOnline: w.nntpOnline, Lab: w.config.Lab, Notice: w.notice, Pending: append([]PendingOperation{}, w.pending...), PendingDeliveries: w.pendingDeliveries}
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
	if _, rerr := w.applyRetention(ctx, time.Now()); rerr != nil {
		w.mu.Lock()
		w.notice = "Could not apply the message retention setting: " + rerr.Error()
		w.notifyLocked()
		w.mu.Unlock()
	}
	return err
}
func (w *Workspace) refresh(ctx context.Context) error {
	w.mu.Lock()
	cursor := w.data.Archive.Cursor
	if w.data.Archive.Source != w.config.NNTP {
		cursor = 0
	}
	w.mu.Unlock()
	page, err := w.news.ArticlesSince(ctx, cursor, wire.ArchivePageSize)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.nntpOnline = false
		w.notice = "Archive offline or unreadable. Showing the last confirmed local copy: " + err.Error()
		w.notifyLocked()
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	sync := ArchiveSync{Cursor: page.Next, High: page.High, Count: page.Count, More: page.More, Source: w.config.NNTP}
	changed := len(page.Articles) > 0 || sync != w.data.Archive || !w.nntpOnline
	if changed {
		next := w.data
		next.Articles = append([]domain.Article(nil), w.data.Articles...)
		next.Archive = sync
		index := make(map[string]int, len(next.Articles))
		for i, a := range next.Articles {
			index[a.ID] = i
		}
		for _, a := range page.Articles {
			if i, ok := index[a.ID]; ok {
				next.Articles[i] = a
			} else {
				index[a.ID] = len(next.Articles)
				next.Articles = append(next.Articles, a)
			}
		}
		if err = w.saveArchiveLocked(ctx, page.Articles, sync); err != nil {
			w.notice = "Archive read succeeded, but local persistence failed. Cursor retained for retry."
			w.notifyLocked()
			return err
		}
		w.data = next
	}
	w.nntpOnline = true
	if w.ircOnline {
		w.notice = ""
	}
	if page.Reset {
		w.notice = "Archive numbering changed. Rescanning while keeping confirmed local articles."
	}
	if changed {
		w.notifyLocked()
	}
	return nil
}

// RescanArchive keeps confirmed local articles and restarts bounded scanning.
func (w *Workspace) RescanArchive(ctx context.Context) error {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	err := w.saveArchiveLocked(ctx, nil, ArchiveSync{})
	if err == nil {
		w.data.Archive = ArchiveSync{}
	}
	w.mu.Unlock()
	if err != nil {
		return err
	}
	return w.refresh(ctx)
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
	if receipt, err := w.db.ChatReceipt(ctx, w.config.WorkspaceID, receiptNetwork(w.config), requestID); err == nil {
		if receipt.Text != text {
			return domain.Message{}, ErrConflict
		}
		return receipt, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return domain.Message{}, err
	}
	w.mu.Lock()
	for _, old := range w.data.Messages {
		if old.RequestID == requestID && old.Author == w.config.Nick && old.NetworkID == receiptNetwork(w.config) {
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
	if _, err := w.db.ChatReceipt(ctx, w.config.WorkspaceID, receiptNetwork(w.config), requestID); err != nil {
		return m, fmt.Errorf("%w: server accepted message but its local receipt failed", ErrUnavailable)
	}
	return m, nil
}

func (w *Workspace) Handoff(rootID string) (domain.Handoff, error) {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	found := false
	for _, a := range w.visibleArticlesLocked() {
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
	if err := w.saveCache(next); err != nil {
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
	return w.reply(ctx, handoff.ThreadID, handoff.ThreadID, text, requestID, origin, ticket)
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
	if err := w.saveCache(next); err != nil {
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
		for _, thread := range domain.Threads(w.visibleArticlesLocked()) {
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
	for _, a := range w.visibleArticlesLocked() {
		if a.ID == id {
			return a, true
		}
	}
	return domain.Article{}, false
}

func (w *Workspace) Export(id string) (string, error) {
	s := w.Snapshot()
	for _, t := range s.Threads {
		if t.Root.ID != id || t.MissingRoot {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# %s\n\nMessage-ID: %s\nNewsgroup: %s\nCaptured: %s\n\n%s\n", t.Root.Subject, t.Root.ID, t.Root.Group, t.Root.Time.Format(time.RFC3339), t.Root.Body)
		b.WriteString(attachmentExport(t.Root))
		if len(t.Root.Sources) > 0 {
			b.WriteString("\n## Source identities\n")
			for _, source := range t.Root.Sources {
				actor := source.ActorID
				if actor == "" {
					actor = "unverified display name: " + source.Author
				}
				fmt.Fprintf(&b, "\n- Event: `%s`; network: `%s`; server message: `%s`; actor: %s\n", source.EventID, source.NetworkID, source.ID, actor)
			}
		}
		for _, r := range t.Replies {
			fmt.Fprintf(&b, "\n## Reply from %s (%s)\n\nMessage-ID: %s\nReferences: %s\n\n%s\n", r.Author, r.Origin, r.ID, strings.Join(r.References, " "), r.Body)
			b.WriteString(attachmentExport(r))
		}
		return b.String(), nil
	}
	return "", errors.New("decision not found")
}

func receiptNetwork(cfg Config) string {
	if cfg.NetworkID != "" {
		return cfg.NetworkID
	}
	if cfg.Lab {
		return "local-protocol-lab"
	}
	return cfg.IRC
}
