package integration_tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/telegram"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/workspace"
)

func TestTelegramPairDeliverRouteReplayRestartAndRevoke(t *testing.T) {
	cfg, _, _ := fixture(t)
	w := open(t, cfg)
	ctx := t.Context()
	bot := telegram.User{ID: 7000001, Username: "SpindleTestBot", IsBot: true}
	var sent atomic.Int64
	var loseResponse atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var in struct {
				ChatID int64  `json:"chat_id"`
				Text   string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			id := sent.Add(1)
			if loseResponse.Load() {
				conn, _, _ := rw.(http.Hijacker).Hijack()
				conn.Close()
				return
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"ok": true, "result": telegram.Message{ID: id, Chat: telegram.Chat{ID: in.ChatID, Type: "private"}, From: bot, Text: in.Text}})
			return
		}
		t.Errorf("unexpected Telegram call: %s", r.URL.Path[strings.LastIndex(r.URL.Path, "/"):])
		rw.WriteHeader(500)
	}))
	defer provider.Close()
	client, err := telegram.NewAPI("7000001:"+strings.Repeat("x", 35), provider.URL)
	if err != nil {
		t.Fatal(err)
	}
	bridgeConfig := telegram.Config{API: client, Journal: w, Bot: bot, Thread: w.ProviderThread, Reply: w.TelegramReply, Revoke: w.Revoke}
	b, err := telegram.Open(ctx, bridgeConfig)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := web.NewHandler(w, web.Config{Telegram: b})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	source := send(t, w, "Choose an explicit phone destination.")
	first, err := w.Resurrect(ctx, domain.NewID(), []string{source.ID}, "First selected decision", "Reply to this one.")
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.Resurrect(ctx, domain.NewID(), []string{source.ID}, "Second decision", "Do not infer the reply target.")
	if err != nil {
		t.Fatal(err)
	}
	h1, _ := w.Handoff(first.ID)
	h2, _ := w.Handoff(second.ID)
	var pairing struct {
		URL string `json:"url"`
	}
	request(t, server.URL, "/api/telegram/pair", map[string]any{}, 200, &pairing)
	link, _ := url.Parse(pairing.URL)
	user := telegram.User{ID: 42, Username: "consenting_test_user", FirstName: "Test user"}
	start := telegram.Update{ID: 100, Message: &telegram.Message{ID: 1, From: user, Chat: telegram.Chat{ID: 42, Type: "private"}, Text: "/start " + link.Query().Get("start")}}
	if err := b.Receive(ctx, []telegram.Update{start, start}); err != nil {
		t.Fatal(err)
	}
	if err := b.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	pending := b.Status().Pending
	if pending == nil {
		t.Fatal("pair request not recorded")
	}
	if _, err := b.Send(ctx, h1.ID, domain.NewID()); err == nil {
		t.Fatal("shared before owner confirmation")
	}
	request(t, server.URL, "/api/telegram/confirm", map[string]any{"id": pending.ID}, 200, nil)
	if sent.Load() != 0 {
		t.Fatal("pairing implicitly shared content")
	}
	var delivery1, delivery2 telegram.Delivery
	body := map[string]string{"thread_id": first.ID, "request_id": domain.NewID()}
	request(t, server.URL, "/api/telegram/send", body, 200, &delivery1)
	request(t, server.URL, "/api/telegram/send", body, 200, nil)
	request(t, server.URL, "/api/telegram/send", map[string]string{"thread_id": second.ID, "request_id": domain.NewID()}, 200, &delivery2)
	if sent.Load() != 2 || delivery1.MessageID == delivery2.MessageID {
		t.Fatal("provider receipts not stable")
	}
	if strings.Contains(delivery1.Text, "--- Context from") {
		t.Fatal("full chat context sent without selection")
	}
	reply := telegram.Update{ID: 102, Message: &telegram.Message{ID: 3, From: user, Chat: telegram.Chat{ID: 42, Type: "private"}, Text: "A real adapter reply: återförsök 🌱", ReplyTo: &telegram.Message{ID: delivery1.MessageID, From: bot}}}
	// Stage but crash before processing. The next bridge loads cursor AND payload.
	if err := b.Receive(ctx, []telegram.Update{reply}); err != nil {
		t.Fatal(err)
	}
	journal, err := w.LoadProvider(ctx, "telegram")
	if err != nil || !strings.Contains(string(journal), `"cursor":103`) || !strings.Contains(string(journal), reply.Message.Text) {
		t.Fatal("cursor advanced without durable payload", err)
	}
	b, err = telegram.Open(ctx, bridgeConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Receive(ctx, []telegram.Update{reply}); err != nil {
		t.Fatal(err)
	}
	if err := b.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	phone1, _ := w.PhoneState(h1.ID)
	phone2, _ := w.PhoneState(h2.ID)
	if len(phone1.Thread.Replies) != 1 || len(phone2.Thread.Replies) != 0 || phone1.Thread.Replies[0].Origin != "telegram" || phone1.Thread.Replies[0].References[0] != first.ID {
		t.Fatal("reply was duplicated, mislabeled or routed to the latest thread")
	}
	unrelated := reply
	unrelated.ID = 104
	message := *reply.Message
	message.Chat.ID = 99
	unrelated.Message = &message
	if err := b.Receive(ctx, []telegram.Update{unrelated}); err != nil {
		t.Fatal(err)
	}
	if err := b.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	loseResponse.Store(true)
	uncertain, err := b.Send(ctx, h2.ID, domain.NewID())
	if err != nil || uncertain.State != "uncertain" {
		t.Fatal("lost provider acknowledgement was reported as delivered", err)
	}
	b, err = telegram.Open(ctx, bridgeConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Retry(ctx, uncertain.ID, false); err == nil {
		t.Fatal("uncertain delivery resent without explicit choice")
	}
	loseResponse.Store(false)
	if _, err := b.Retry(ctx, uncertain.ID, true); err != nil {
		t.Fatal(err)
	}
	if sent.Load() != 4 {
		t.Fatal("unexpected duplicate provider sends", sent.Load())
	}
	if err := b.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	reply.ID = 105
	if err := b.Receive(ctx, []telegram.Update{reply}); err != nil {
		t.Fatal(err)
	}
	if err := b.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Send(ctx, h1.ID, domain.NewID()); err == nil {
		t.Fatal("disconnected account accepted a delivery")
	}
	for _, thread := range w.Snapshot().Threads {
		if thread.Root.ID == first.ID && len(thread.Replies) != 1 {
			t.Fatal("unrelated or revoked update was posted")
		}
	}
}

type failingJournal struct {
	workspace *workspace.Workspace
	fail      bool
}

func (j *failingJournal) LoadProvider(ctx context.Context, name string) ([]byte, error) {
	return j.workspace.LoadProvider(ctx, name)
}
func (j *failingJournal) SaveProvider(ctx context.Context, name string, data []byte) error {
	if j.fail {
		return context.DeadlineExceeded
	}
	return j.workspace.SaveProvider(ctx, name, data)
}

func TestTelegramFailedJournalDoesNotAcknowledgeUpdate(t *testing.T) {
	cfg, _, _ := fixture(t)
	w := open(t, cfg)
	j := &failingJournal{workspace: w}
	client, _ := telegram.NewAPI("7000001:"+strings.Repeat("x", 35), "")
	b, err := telegram.Open(t.Context(), telegram.Config{API: client, Journal: j, Bot: telegram.User{ID: 7000001, IsBot: true}, Thread: w.ProviderThread, Reply: w.TelegramReply, Revoke: w.Revoke})
	if err != nil {
		t.Fatal(err)
	}
	j.fail = true
	if err := b.Receive(t.Context(), []telegram.Update{{ID: 123}}); err == nil {
		t.Fatal("journal failure ignored")
	}
	raw, _ := w.LoadProvider(t.Context(), "telegram")
	if !strings.Contains(string(raw), `"cursor":0`) {
		t.Fatal("failed write advanced the durable cursor")
	}
	j.fail = false
	if err := b.Receive(t.Context(), []telegram.Update{{ID: 123}}); err != nil {
		t.Fatal(err)
	}
	if b.Status().PendingUpdates != 1 {
		t.Fatal("lost update after failed write")
	}
}
