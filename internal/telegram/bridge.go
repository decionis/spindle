package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
)

type Journal interface {
	LoadProvider(context.Context, string) ([]byte, error)
	SaveProvider(context.Context, string, []byte) error
}
type Config struct {
	API     *API
	Journal Journal
	Bot     User
	Thread  func(string) (domain.Thread, error)
	Reply   func(context.Context, string, string, string) error
	Revoke  func(string) error
}
type Account struct {
	ID       string `json:"id"`
	UserID   int64  `json:"user_id"`
	ChatID   int64  `json:"chat_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}
type Delivery struct {
	ID          string    `json:"id"`
	Ticket      string    `json:"ticket_id"`
	RootID      string    `json:"root_id"`
	Account     Account   `json:"account"`
	Text        string    `json:"text"`
	State       string    `json:"state"`
	MessageID   int64     `json:"message_id,omitempty"`
	Attempts    int       `json:"attempts"`
	NextAttempt time.Time `json:"next_attempt,omitempty"`
}
type journal struct {
	BotID      int64               `json:"bot_id"`
	Cursor     int64               `json:"cursor"`
	Inbox      []Update            `json:"inbox"`
	CodeHash   string              `json:"code_hash,omitempty"`
	CodeExpiry time.Time           `json:"code_expiry"`
	Pending    *Account            `json:"pending,omitempty"`
	Account    *Account            `json:"account,omitempty"`
	Deliveries map[string]Delivery `json:"deliveries"`
}
type Status struct {
	PairingState   string     `json:"pairing_state"`
	PairingExpires time.Time  `json:"pairing_expires,omitempty"`
	ServerTime     time.Time  `json:"server_time"`
	Enabled        bool       `json:"enabled"`
	Bot            string     `json:"bot"`
	Account        *Account   `json:"account"`
	Pending        *Account   `json:"pending"`
	Deliveries     []Delivery `json:"deliveries"`
	Notice         string     `json:"notice"`
	PendingUpdates int        `json:"pending_updates"`
}
type Bridge struct {
	mu     sync.Mutex
	config Config
	state  journal
	notice string
	now    func() time.Time
}

func Open(ctx context.Context, config Config) (*Bridge, error) {
	if config.API == nil || config.Journal == nil || config.Thread == nil || config.Reply == nil || config.Revoke == nil || config.Bot.ID <= 0 || !config.Bot.IsBot {
		return nil, errors.New("Telegram bridge configuration is incomplete")
	}
	b := &Bridge{config: config, now: time.Now}
	raw, err := config.Journal.LoadProvider(ctx, "telegram")
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &b.state); err != nil {
			return nil, errors.New("Telegram journal is invalid; file preserved")
		}
	}
	if b.state.BotID != 0 && b.state.BotID != config.Bot.ID {
		return nil, errors.New("Telegram bot changed; use a separate data directory for the new bot")
	}
	b.state.BotID = config.Bot.ID
	if b.state.Deliveries == nil {
		b.state.Deliveries = map[string]Delivery{}
	}
	for id, d := range b.state.Deliveries {
		if d.State == "posting" {
			d.State = "uncertain"
			b.state.Deliveries[id] = d
		}
	}
	if err := b.save(ctx, b.state); err != nil {
		return nil, err
	}
	return b, nil
}
func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
func (b *Bridge) copy() journal {
	raw, _ := json.Marshal(b.state)
	var next journal
	_ = json.Unmarshal(raw, &next)
	return next
}
func (b *Bridge) save(ctx context.Context, next journal) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = b.config.Journal.SaveProvider(ctx, "telegram", raw); err != nil {
		return err
	}
	b.state = next
	return nil
}
func (b *Bridge) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	state := b.copy()
	result := Status{Enabled: true, Bot: b.config.Bot.Username, Account: state.Account, Pending: state.Pending, Notice: b.notice, PendingUpdates: len(state.Inbox), Deliveries: []Delivery{}}
	result.ServerTime = b.now()
	result.PairingState = "unpaired"
	switch {
	case state.Account != nil:
		result.PairingState = "paired"
	case !state.CodeExpiry.IsZero() && !b.now().Before(state.CodeExpiry):
		result.PairingState = "expired"
		result.Pending = nil
	case state.Pending != nil:
		result.PairingState = "awaiting_confirmation"
		result.PairingExpires = state.CodeExpiry
	case state.CodeHash != "":
		result.PairingState = "waiting"
		result.PairingExpires = state.CodeExpiry
	}
	for _, d := range state.Deliveries {
		if d.State == "posting" {
			d.State = "uncertain"
		}
		if _, err := b.config.Thread(d.Ticket); err != nil {
			d.State = "revoked"
		}
		result.Deliveries = append(result.Deliveries, d)
	}
	sort.Slice(result.Deliveries, func(i, j int) bool { return result.Deliveries[i].ID < result.Deliveries[j].ID })
	return result
}
func (b *Bridge) Pair(ctx context.Context) (string, time.Time, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.Account != nil {
		return "", time.Time{}, errors.New("disconnect the paired Telegram account first")
	}
	code := domain.NewID()
	next := b.copy()
	next.CodeHash = hash(code)
	next.CodeExpiry = b.now().Add(10 * time.Minute)
	next.Pending = nil
	if err := b.save(ctx, next); err != nil {
		return "", time.Time{}, err
	}
	return "https://t.me/" + b.config.Bot.Username + "?start=" + code, next.CodeExpiry, nil
}
func (b *Bridge) Confirm(ctx context.Context, id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.Pending == nil || b.state.Pending.ID != id || !b.now().Before(b.state.CodeExpiry) {
		return errors.New("pairing expired; start again")
	}
	next := b.copy()
	next.Account = next.Pending
	next.Pending = nil
	next.CodeHash = ""
	return b.save(ctx, next)
}
func (b *Bridge) Disconnect(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := b.copy()
	for id, d := range next.Deliveries {
		if _, err := b.config.Thread(d.Ticket); err == nil {
			if err := b.config.Revoke(d.Ticket); err != nil {
				return err
			}
		}
		d.State = "revoked"
		next.Deliveries[id] = d
	}
	next.Account = nil
	next.Pending = nil
	next.CodeHash = ""
	return b.save(ctx, next)
}
func Preview(root domain.Article) string {
	body, _, _ := strings.Cut(root.Body, "\n\n--- Context from ")
	runes := []rune(body)
	if len(runes) > 3000 {
		body = string(runes[:3000]) + "…"
	}
	return "Spindle · " + root.Subject + "\nBy " + root.Author + "\n\n" + body + "\n\nReply to this bot message to continue this decision.\nMessage-ID: " + root.ID
}
func (b *Bridge) Send(ctx context.Context, ticket, id string) (Delivery, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !domain.ValidRequestID(id) {
		return Delivery{}, errors.New("a request ID is required")
	}
	if b.state.Account == nil {
		return Delivery{}, errors.New("pair and confirm your Telegram destination first")
	}
	thread, err := b.config.Thread(ticket)
	if err != nil {
		return Delivery{}, err
	}
	if old, ok := b.state.Deliveries[id]; ok {
		if old.Ticket != ticket || old.Account.ID != b.state.Account.ID {
			return Delivery{}, errors.New("Telegram request ID already belongs to another handoff")
		}
		return old, nil
	}
	next := b.copy()
	d := Delivery{ID: id, Ticket: ticket, RootID: thread.Root.ID, Account: *next.Account, Text: Preview(thread.Root), State: "queued"}
	next.Deliveries[id] = d
	if err := b.save(ctx, next); err != nil {
		return Delivery{}, err
	}
	return b.deliver(ctx, id)
}
func (b *Bridge) Retry(ctx context.Context, id string, allowDuplicate bool) (Delivery, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.state.Deliveries[id]
	if !ok {
		return d, errors.New("Telegram delivery not found")
	}
	if d.State == "delivered" || d.State == "revoked" {
		return d, nil
	}
	if (d.State == "uncertain" || d.State == "posting") && !allowDuplicate {
		return d, errors.New("the message may already exist in Telegram; explicitly accept a possible duplicate before retrying")
	}
	if b.now().Before(d.NextAttempt) {
		return d, errors.New("Telegram asked to wait before retrying")
	}
	d.State = "queued"
	d.Attempts = 0
	next := b.copy()
	next.Deliveries[id] = d
	if err := b.save(ctx, next); err != nil {
		return d, err
	}
	return b.deliver(ctx, id)
}
func (b *Bridge) deliver(ctx context.Context, id string) (Delivery, error) {
	next := b.copy()
	d := next.Deliveries[id]
	if d.State != "queued" || b.now().Before(d.NextAttempt) {
		return d, nil
	}
	_, scopeErr := b.config.Thread(d.Ticket)
	if scopeErr != nil || next.Account == nil || next.Account.ID != d.Account.ID {
		d.State = "revoked"
		next.Deliveries[id] = d
		return d, b.save(ctx, next)
	}
	d.State = "posting"
	d.Attempts++
	next.Deliveries[id] = d
	if err := b.save(ctx, next); err != nil {
		return d, err
	}
	sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	message, err := b.config.API.Send(sendCtx, d.Account.ChatID, d.Text)
	cancel()
	d.State = "uncertain"
	if err == nil && message.ID > 0 && message.Chat.ID == d.Account.ChatID {
		d.State = "delivered"
		d.MessageID = message.ID
	}
	var rejected *APIError
	if errors.As(err, &rejected) {
		if rejected.Code == 429 && d.Attempts < 6 {
			d.State = "queued"
			d.NextAttempt = b.now().Add(time.Duration(max(1, min(rejected.RetryAfter, 3600))) * time.Second)
		} else if rejected.Code >= 400 && rejected.Code < 500 {
			d.State = "failed"
		}
	}
	next = b.copy()
	next.Deliveries[id] = d
	local, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer stop()
	if err := b.save(local, next); err != nil {
		return d, errors.New("Telegram delivery receipt could not be saved; delivery may have occurred")
	}
	return d, nil
}

// Receive commits cursor and full updates before the next getUpdates call can
// acknowledge them. Processing may be repeated after a crash; reply IDs remain stable.
func (b *Bridge) Receive(ctx context.Context, updates []Update) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(updates) > 100 {
		return errors.New("Telegram update batch exceeds limit")
	}
	next := b.copy()
	updates = append([]Update(nil), updates...)
	sort.Slice(updates, func(i, j int) bool { return updates[i].ID < updates[j].ID })
	for _, update := range updates {
		if update.ID < next.Cursor {
			continue
		}
		if len(next.Inbox) >= 200 {
			return errors.New("Telegram inbox is full; resolve pending replies first")
		}
		next.Inbox = append(next.Inbox, update)
		next.Cursor = update.ID + 1
	}
	return b.save(ctx, next)
}
func (b *Bridge) Drain(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for len(b.state.Inbox) > 0 {
		next := b.copy()
		update := next.Inbox[0]
		m := update.Message
		if m != nil && m.Chat.Type == "private" && m.From.ID > 0 && !m.From.IsBot {
			command, code, _ := strings.Cut(m.Text, " ")
			if command == "/start" && next.CodeHash != "" && hash(strings.TrimSpace(code)) == next.CodeHash && b.now().Before(next.CodeExpiry) {
				next.Pending = &Account{ID: domain.NewID(), UserID: m.From.ID, ChatID: m.Chat.ID, Username: domain.Clean(m.From.Username), Name: domain.Clean(m.From.FirstName)}
				next.CodeHash = ""
			} else if next.Account != nil && m.From.ID == next.Account.UserID && m.Chat.ID == next.Account.ChatID && m.ReplyTo != nil && m.ReplyTo.From.ID == b.config.Bot.ID && domain.ValidateText(m.Text, 4000, true) == nil {
				for _, d := range next.Deliveries {
					if d.State == "delivered" && d.Account.ID == next.Account.ID && d.Account.ChatID == m.Chat.ID && d.MessageID == m.ReplyTo.ID {
						if _, err := b.config.Thread(d.Ticket); err == nil {
							key := "telegram_" + strconv.FormatInt(b.config.Bot.ID, 10) + "_" + strconv.FormatInt(update.ID, 10)
							if err := b.config.Reply(ctx, d.Ticket, m.Text, key); err != nil {
								return errors.New("Telegram reply is recorded locally; archive processing will retry")
							}
						}
						break
					}
				}
			}
		}
		next.Inbox = next.Inbox[1:]
		if err := b.save(ctx, next); err != nil {
			return err
		}
	}
	return nil
}
func (b *Bridge) Run(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil {
		err := b.Drain(ctx)
		if err == nil {
			b.mu.Lock()
			for id, d := range b.state.Deliveries {
				if d.State == "queued" {
					if _, err = b.deliver(ctx, id); err != nil {
						break
					}
				}
			}
			offset := b.state.Cursor
			b.mu.Unlock()
			if err == nil {
				var updates []Update
				updates, err = b.config.API.Updates(ctx, offset)
				if err == nil {
					err = b.Receive(ctx, updates)
				}
			}
		}
		b.mu.Lock()
		if err != nil {
			b.notice = err.Error()
		} else {
			b.notice = ""
		}
		b.mu.Unlock()
		if err != nil {
			failures = min(failures+1, 4)
		} else {
			failures = 0
		}
		delay := time.Duration(1<<failures) * time.Second
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (a Account) String() string {
	name := a.Name
	if a.Username != "" {
		name = "@" + a.Username
	}
	return fmt.Sprintf("%s (user %d, private chat %d)", name, a.UserID, a.ChatID)
}
