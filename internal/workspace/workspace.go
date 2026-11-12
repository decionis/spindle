// Package workspace coordinates the two wire protocols. NNTP is authoritative
// for decisions; the outbox persists operations before any network call and the
// JSON cache keeps the last confirmed view readable offline.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/wire"
)

var ErrUnavailable = errors.New("service unavailable")
var ErrConflict = errors.New("request conflicts with an existing record")

type Config struct {
	WorkspaceID string // stable identifier for this workspace; used as outbox key
	IRC, NNTP   string
	Cache       string // path for JSON article/message cache (offline reading)
	Store       string // path for SQLite outbox; use ":memory:" in tests
	Nick        string
	Lab         bool
}
type cache struct {
	Messages []domain.Message `json:"messages"`
	Articles []domain.Article `json:"articles"`
	Handoffs []domain.Handoff `json:"handoffs"`
}
type Snapshot struct {
	Name       string           `json:"name"`
	Channel    string           `json:"channel"`
	Group      string           `json:"group"`
	Messages   []domain.Message `json:"messages"`
	Threads    []domain.Thread  `json:"threads"`
	Handoffs   []domain.Handoff `json:"handoffs"`
	Trace      []domain.Trace   `json:"trace"`
	IRCOnline  bool             `json:"irc_online"`
	NNTPOnline bool             `json:"nntp_online"`
	Lab        bool             `json:"lab"`
	Notice     string           `json:"notice"`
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
}

func Open(parent context.Context, cfg Config) (*Workspace, error) {
	if cfg.WorkspaceID == "" {
		cfg.WorkspaceID = "default"
	}
	storePath := cfg.Store
	if storePath == "" {
		storePath = cfg.Cache + ".db" // sensible default beside the JSON cache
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
	w.news = wire.NNTP{Endpoint: cfg.NNTP, Trace: w.addTrace}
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
	c, err := wire.ConnectIRC(ctx, w.config.IRC, w.config.Nick, w.addTrace, w.ingest, func(err error) {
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
	return Snapshot{Name: "Spindle", Channel: domain.Channel, Group: domain.Group, Messages: append([]domain.Message{}, w.data.Messages...), Threads: domain.Threads(w.data.Articles), Handoffs: append([]domain.Handoff{}, w.data.Handoffs...), Trace: append([]domain.Trace{}, w.trace...), IRCOnline: w.ircOnline, NNTPOnline: w.nntpOnline, Lab: w.config.Lab, Notice: w.notice}
}

func (w *Workspace) Refresh(ctx context.Context) error {
	w.op.Lock()
	defer w.op.Unlock()
	return w.refresh(ctx)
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

// Resurrect promotes selected IRC messages to a durable NNTP decision.
//
// operationID must be a client-generated stable ID (domain.NewID()) retained
// across retries. The same operationID with the same selection/title/summary
// returns the existing article. The same operationID with different content
// returns ErrConflict. An intentional second decision on the same source
// messages must use a new operationID.
func (w *Workspace) Resurrect(ctx context.Context, operationID string, ids []string, title, summary string) (domain.Article, error) {
	if !domain.ValidRequestID(operationID) {
		return domain.Article{}, errors.New("operationID must be a valid request ID")
	}
	if err := domain.ValidateText(title, 120, false); err != nil {
		return domain.Article{}, err
	}
	if err := domain.ValidateText(summary, 4000, true); err != nil {
		return domain.Article{}, err
	}
	if len(ids) == 0 || len(ids) > 12 {
		return domain.Article{}, errors.New("select between 1 and 12 messages")
	}
	selected := map[string]bool{}
	for _, id := range ids {
		if selected[id] {
			return domain.Article{}, errors.New("duplicate source selection")
		}
		selected[id] = true
	}
	w.op.Lock()
	defer w.op.Unlock()

	// Build the canonical body from cached messages (snapshot before any
	// network call so it is stable across retries).
	w.mu.Lock()
	messages := append([]domain.Message(nil), w.data.Messages...)
	w.mu.Unlock()

	var body strings.Builder
	body.WriteString(strings.TrimSpace(summary))
	body.WriteString("\n\n--- Context from " + domain.Channel + " ---\n")
	ordered := []string{}
	for _, m := range messages {
		if selected[m.ID] {
			fmt.Fprintf(&body, "\n[%s] %s: %s\n", m.Time.UTC().Format("15:04:05 UTC"), m.Author, m.Text)
			ordered = append(ordered, m.ID)
		}
	}
	if len(ordered) != len(ids) {
		return domain.Article{}, errors.New("a selected message is no longer in the live cache")
	}
	bodyStr := strings.TrimSpace(body.String())

	// Deterministic Message-ID derived from operationID (not from source set,
	// so an intentional second decision on the same messages works).
	messageID := domain.ArticleID("resurrect:op", w.config.WorkspaceID, operationID)
	payloadHash := store.PayloadHash(messageID, strings.Join(ordered, "\x00"), title, bodyStr)

	// Reserve in the outbox before any network call.
	existing, err := w.db.Reserve(ctx, store.Operation{
		ID:          operationID,
		WorkspaceID: w.config.WorkspaceID,
		PayloadHash: payloadHash,
		MessageID:   messageID,
		SourceIDs:   strings.Join(ordered, " "),
		State:       store.StateQueued,
	})
	if err != nil {
		return domain.Article{}, fmt.Errorf("reserve outbox: %w", err)
	}
	if existing.PayloadHash != payloadHash {
		return domain.Article{}, fmt.Errorf("%w: operationID %s exists with a different payload", ErrConflict, operationID)
	}
	// If already saved, return the cached article.
	if existing.State == store.StateSaved {
		if a, ok := w.articleByID(existing.MessageID); ok {
			return a, nil
		}
		// Saved in outbox but not yet in NNTP cache — refresh and check again.
		if err := w.refresh(ctx); err == nil {
			if a, ok := w.articleByID(existing.MessageID); ok {
				return a, nil
			}
		}
	}

	a := domain.Article{
		ID:        messageID,
		Subject:   strings.TrimSpace(title),
		Author:    w.config.Nick,
		Group:     domain.Group,
		Time:      time.Now().UTC(),
		Body:      bodyStr,
		SourceIDs: ordered,
		Origin:    "resurrected",
	}

	_ = w.db.Transition(ctx, w.config.WorkspaceID, operationID, store.StatePosting)
	if err := w.commitWithVerify(ctx, a, operationID); err != nil {
		_ = w.db.Transition(ctx, w.config.WorkspaceID, operationID, store.StateFailed)
		return domain.Article{}, err
	}
	_ = w.db.Transition(ctx, w.config.WorkspaceID, operationID, store.StateSaved)

	// Enqueue the IRC announcement as a separate delivery (D06: archive success
	// is separate from announcement delivery).
	text := "Saved decision: " + a.Subject
	_ = w.db.EnqueueDelivery(ctx, operationID, text)
	w.announceText(ctx, text, "archive", operationID)
	return a, nil
}

// commitWithVerify posts the article over NNTP, handling the uncertain-ACK case.
// If the POST returns an error, it checks whether the article already exists
// under its Message-ID before propagating the failure (D06 lost-ACK recovery).
func (w *Workspace) commitWithVerify(ctx context.Context, a domain.Article, operationID string) error {
	err := w.news.Post(ctx, a)
	if err != nil {
		// Mark uncertain so restart recovery can verify before retrying.
		_ = w.db.Transition(ctx, w.config.WorkspaceID, operationID, store.StateUncertain)
		// Attempt to verify: if the article already exists under its Message-ID,
		// treat the post as succeeded (lost ACK case from D06).
		if refreshErr := w.refresh(ctx); refreshErr == nil {
			if _, ok := w.articleByID(a.ID); ok {
				return nil // article confirmed via NNTP despite ambiguous ACK
			}
		}
		return fmt.Errorf("%w: NNTP did not confirm the article: %v", ErrUnavailable, err)
	}
	if refreshErr := w.refresh(ctx); refreshErr != nil {
		return fmt.Errorf("%w: article was posted; refresh before retrying: %v", ErrUnavailable, refreshErr)
	}
	return nil
}

func (w *Workspace) articleByID(id string) (domain.Article, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.data.Articles {
		if a.ID == id {
			return a, true
		}
	}
	return domain.Article{}, false
}

// Reply posts a reply to a saved decision.
// requestID is the client-generated stable operation identifier.
func (w *Workspace) Reply(ctx context.Context, rootID, text, requestID string) (domain.Article, error) {
	w.op.Lock()
	defer w.op.Unlock()
	return w.reply(ctx, rootID, text, requestID, "terminal")
}

func (w *Workspace) reply(ctx context.Context, rootID, text, requestID, origin string) (domain.Article, error) {
	if !domain.ValidRequestID(requestID) {
		return domain.Article{}, errors.New("a request ID is required")
	}
	if err := domain.ValidateText(text, 4000, true); err != nil {
		return domain.Article{}, err
	}
	text = strings.TrimSpace(text)
	messageID := domain.ArticleID("reply:"+origin, w.config.WorkspaceID, requestID)
	payloadHash := store.PayloadHash(messageID, rootID, text)

	// Reserve in outbox before any network call.
	existing, err := w.db.Reserve(ctx, store.Operation{
		ID:          requestID,
		WorkspaceID: w.config.WorkspaceID,
		PayloadHash: payloadHash,
		MessageID:   messageID,
		State:       store.StateQueued,
	})
	if err != nil {
		return domain.Article{}, fmt.Errorf("reserve reply outbox: %w", err)
	}
	if existing.PayloadHash != payloadHash {
		return domain.Article{}, ErrConflict
	}
	if existing.State == store.StateSaved {
		if a, ok := w.articleByID(messageID); ok {
			return a, nil
		}
	}

	w.mu.Lock()
	var root domain.Article
	for _, a := range w.data.Articles {
		if a.ID == rootID && len(a.References) == 0 {
			root = a
		}
	}
	w.mu.Unlock()
	if root.ID == "" {
		return domain.Article{}, errors.New("decision not found")
	}

	a := domain.Article{
		ID:         messageID,
		Subject:    "Re: " + root.Subject,
		Author:     w.config.Nick,
		Body:       text,
		Group:      domain.Group,
		Time:       time.Now().UTC(),
		References: []string{root.ID},
		Origin:     origin,
	}
	_ = w.db.Transition(ctx, w.config.WorkspaceID, requestID, store.StatePosting)
	if err := w.commitWithVerify(ctx, a, requestID); err != nil {
		_ = w.db.Transition(ctx, w.config.WorkspaceID, requestID, store.StateFailed)
		return domain.Article{}, err
	}
	_ = w.db.Transition(ctx, w.config.WorkspaceID, requestID, store.StateSaved)

	text2 := "[" + origin + "] " + strings.ReplaceAll(text, "\n", " / ") + " · " + root.Subject
	_ = w.db.EnqueueDelivery(ctx, requestID, text2)
	w.announceText(ctx, text2, origin, requestID)
	return a, nil
}

func (w *Workspace) announceText(ctx context.Context, text, origin, key string) {
	if len(text) > 350 {
		text = text[:347]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
		text += "..."
	}
	text = strings.ReplaceAll(text, "\t", " ")
	w.mu.Lock()
	c, online := w.irc, w.ircOnline
	w.mu.Unlock()
	if online && c != nil {
		request := strings.TrimSuffix(strings.TrimPrefix(domain.ArticleID("announcement", key), "<"), "@spindle.local>")
		if _, err := c.Send(ctx, text, origin, request); err == nil {
			return
		}
	}
	w.mu.Lock()
	w.notice = "Decision saved to NNTP. Its live-room announcement could not be delivered."
	w.notifyLocked()
	w.mu.Unlock()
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
	a, err := w.reply(ctx, handoff.ThreadID, text, requestID, "phone-simulator")
	if err != nil {
		return a, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.data
	next.Handoffs = append([]domain.Handoff(nil), w.data.Handoffs...)
	for i, h := range next.Handoffs {
		if h.ID == ticket {
			next.Handoffs[i].Status = "replied"
		}
	}
	if err := domain.SaveJSON(w.config.Cache, next); err != nil {
		return a, err
	}
	w.data = next
	w.notifyLocked()
	return a, nil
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
