package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

type memoryJournal struct{ raw []byte }

func (j *memoryJournal) LoadProvider(context.Context, string) ([]byte, error) { return j.raw, nil }
func (j *memoryJournal) SaveProvider(_ context.Context, _ string, raw []byte) error {
	j.raw = append([]byte(nil), raw...)
	return nil
}
func TestPairExpiryReplayRateLimitAndSecretRedaction(t *testing.T) {
	calls := 0
	rate := true
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		calls++
		if rate {
			rw.WriteHeader(429)
			_, _ = rw.Write([]byte(`{"ok":false,"error_code":429,"parameters":{"retry_after":30}}`))
			return
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{"ok": true, "result": Message{ID: 5, Chat: Chat{ID: 42}}})
	}))
	defer server.Close()
	token := "7000001:" + strings.Repeat("x", 35)
	api, _ := NewAPI(token, server.URL)
	bot := User{ID: 7000001, Username: "SpindleTestBot", IsBot: true}
	j := &memoryJournal{}
	b, err := Open(t.Context(), Config{API: api, Journal: j, Bot: bot, Thread: func(string) (domain.Thread, error) {
		return domain.Thread{Root: domain.Article{ID: "<root@test>", Subject: "Test", Body: "Summary"}}, nil
	}, Reply: func(context.Context, string, string, string) error { return nil }, Revoke: func(string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	b.now = func() time.Time { return now }
	link, expires, _ := b.Pair(t.Context())
	if s := b.Status(); s.PairingState != "waiting" || !s.PairingExpires.Equal(expires) || !s.ServerTime.Equal(now) {
		t.Fatal("pairing deadline not surfaced", s.PairingState)
	}
	u, _ := url.Parse(link)
	now = now.Add(11 * time.Minute)
	start := Update{ID: 1, Message: &Message{From: User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Text: "/start " + u.Query().Get("start")}}
	_ = b.Receive(t.Context(), []Update{start})
	_ = b.Drain(t.Context())
	if b.Status().PairingState != "expired" {
		t.Fatal("expiry is not visible")
	}
	if b.Status().Pending != nil {
		t.Fatal("expired code paired")
	}
	link, _, _ = b.Pair(t.Context())
	u, _ = url.Parse(link)
	start.ID = 2
	start.Message.Text = "/start " + u.Query().Get("start")
	_ = b.Receive(t.Context(), []Update{start})
	_ = b.Drain(t.Context())
	if b.Status().PairingState != "awaiting_confirmation" {
		t.Fatal("owner confirmation state missing")
	}
	pending := b.Status().Pending
	if pending == nil {
		t.Fatal("valid code not staged")
	}
	start.ID = 3
	start.Message.From.ID = 99
	_ = b.Receive(t.Context(), []Update{start})
	_ = b.Drain(t.Context())
	if b.Status().Pending.UserID != 42 {
		t.Fatal("reused code replaced destination")
	}
	if err := b.Confirm(t.Context(), pending.ID); err != nil {
		t.Fatal(err)
	}
	if b.Status().PairingState != "paired" {
		t.Fatal("confirmed pairing state missing")
	}
	d, err := b.Send(t.Context(), "ticket", domain.NewID())
	if err != nil || d.State != "queued" || d.NextAttempt.Sub(now) != 30*time.Second {
		t.Fatal("rate limit not persisted", d.State, err)
	}
	if _, err := b.Retry(t.Context(), d.ID, false); err == nil || calls != 1 {
		t.Fatal("retry ignored provider backoff")
	}
	now = now.Add(31 * time.Second)
	rate = false
	d, err = b.Retry(t.Context(), d.ID, false)
	if err != nil || d.State != "delivered" {
		t.Fatal("rate limit did not recover", err)
	}
	server.Close()
	_, err = api.Me(t.Context())
	if err == nil || strings.Contains(err.Error(), token) || strings.Contains(string(j.raw), token) {
		t.Fatal("secret leaked through error or journal")
	}
}
