package integration_tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func fixture(t *testing.T) (workspace.Config, *lab.IRC, *lab.News) {
	t.Helper()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(t.TempDir(), "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)
	dir := t.TempDir()
	return workspace.Config{WorkspaceID: "journey", Nick: "dev", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Cache: filepath.Join(dir, "cache.json"), Store: filepath.Join(dir, "outbox.db"), Lab: true}, irc, news
}
func open(t *testing.T, cfg workspace.Config) *workspace.Workspace {
	t.Helper()
	w, err := workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w
}
func api(t *testing.T, w *workspace.Workspace) string {
	t.Helper()
	s := httptest.NewServer(web.Handler(w))
	t.Cleanup(s.Close)
	return s.URL
}
func request(t *testing.T, base, path string, payload any, status int, result any) []byte {
	t.Helper()
	method := http.MethodGet
	var body io.Reader
	if payload != nil {
		method = http.MethodPost
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	r, err := http.NewRequestWithContext(t.Context(), method, base+path, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Spindle-Client", "1")
	client := http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, status, raw)
	}
	if result != nil {
		if err = json.Unmarshal(raw, result); err != nil {
			t.Fatal(err)
		}
	}
	return raw
}
func send(t *testing.T, w *workspace.Workspace, text string) domain.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	m, err := w.Send(ctx, text, domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func eventually(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !condition() {
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("condition did not become true before deadline")
		}
	}
}

func TestChatDecisionPhoneExportAndRestart(t *testing.T) {
	t.Parallel()
	cfg, _, news := fixture(t)
	w := open(t, cfg)
	base := api(t, w)
	var initial workspace.Snapshot
	request(t, base, "/api/state", nil, 200, &initial)
	if len(initial.Messages) != 0 || len(initial.Threads) != 0 || initial.Nick != "dev" {
		t.Fatalf("unexpected first-use state: %+v", initial)
	}
	messageRequest := map[string]any{"text": "Keep retries safe: återförsök 🌱", "request_id": domain.NewID()}
	var source, duplicate domain.Message
	request(t, base, "/api/messages", messageRequest, 200, &source)
	request(t, base, "/api/messages", messageRequest, 200, &duplicate)
	if source.ID == "" || source.ID != duplicate.ID {
		t.Fatal("chat retry did not preserve server identity")
	}
	decision := map[string]any{"operation_id": domain.NewID(), "message_ids": []string{source.ID}, "title": "Keep the same key", "summary": "Reuse it after a lost acknowledgement.\n.Do not deploy twice."}
	var root, retried domain.Article
	for i := 0; i < 5; i++ {
		request(t, base, "/api/resurrect", decision, 200, &retried)
		if i == 0 {
			root = retried
		}
		if root.ID != retried.ID {
			t.Fatal("retry changed identity")
		}
	}
	decision["title"] = "Conflicting content"
	request(t, base, "/api/resurrect", decision, 409, nil)
	var second domain.Article
	request(t, base, "/api/resurrect", map[string]any{"operation_id": domain.NewID(), "message_ids": []string{source.ID}, "title": "Separate follow-up", "summary": "An intentional second decision may use the same source."}, 200, &second)
	if second.ID == root.ID {
		t.Fatal("new operation reused an old identity")
	}
	var desktop domain.Article
	request(t, base, "/api/replies", map[string]any{"thread_id": root.ID, "request_id": domain.NewID(), "text": "Also test partial writes."}, 200, &desktop)
	var ticket domain.Handoff
	request(t, base, "/api/handoff", map[string]any{"thread_id": root.ID}, 200, &ticket)
	var phone workspace.PhoneSnapshot
	raw := request(t, base, "/api/handoff?ticket="+ticket.ID, nil, 200, &phone)
	if phone.Thread.Root.ID != root.ID || bytes.Contains(raw, []byte(second.ID)) || bytes.Contains(raw, []byte(`"messages":`)) {
		t.Fatal("phone response leaked unrelated workspace context")
	}
	phoneRequest := map[string]any{"ticket_id": ticket.ID, "request_id": domain.NewID(), "text": "Phone edge case: a delayed receipt."}
	var reply domain.Article
	request(t, base, "/api/handoff/reply", phoneRequest, 200, &reply)
	request(t, base, "/api/handoff/reply", phoneRequest, 200, &retried)
	if reply.ID != retried.ID || len(reply.References) != 1 || reply.References[0] != root.ID {
		t.Fatal("phone reply identity or routing changed")
	}
	markdown := string(request(t, base, "/api/export?id="+url.QueryEscape(root.ID), nil, 200, nil))
	for _, text := range []string{root.ID, source.Text, desktop.Body, reply.Body, reply.ID} {
		if !strings.Contains(markdown, text) {
			t.Fatalf("export omitted %q", text)
		}
	}
	reader := wire.NNTP{Endpoint: news.Endpoint()}
	independent, err := reader.Article(t.Context(), root.ID)
	if err != nil || independent.Body != root.Body || independent.SourceIDs[0] != source.ID {
		t.Fatalf("independent archive reader: %+v %v", independent, err)
	}
	request(t, base, "/api/handoff/revoke", map[string]any{"ticket_id": ticket.ID}, 200, nil)
	request(t, base, "/api/handoff?ticket="+ticket.ID, nil, 410, nil)
	phoneRequest["request_id"] = domain.NewID()
	request(t, base, "/api/handoff/reply", phoneRequest, 400, nil)
	w.Close()
	restarted := open(t, cfg)
	snapshot := restarted.Snapshot()
	if len(snapshot.Threads) != 2 || len(snapshot.Pending) != 0 || snapshot.PendingDeliveries != 0 {
		t.Fatalf("restart lost confirmed state: %+v", snapshot)
	}
	for _, thread := range snapshot.Threads {
		if thread.Root.ID == root.ID && len(thread.Replies) != 2 {
			t.Fatalf("replayed phone reply created a duplicate: %+v", thread)
		}
	}
	if _, err = restarted.PhoneState(ticket.ID); err == nil {
		t.Fatal("revocation was lost on restart")
	}
}

// This proxy forwards real NNTP traffic to the fixture and can drop only the
// server's successful POST receipt. It never fabricates an archive response.
type newsProxy struct {
	listener        net.Listener
	online, loseACK atomic.Bool
	posts           atomic.Int32
	wg              sync.WaitGroup
	done            chan struct{}
}

func proxyNews(t *testing.T, target string) *newsProxy {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &newsProxy{listener: listener, done: make(chan struct{})}
	p.online.Store(true)
	go func() {
		defer close(p.done)
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			p.wg.Add(1)
			go func() {
				defer p.wg.Done()
				defer client.Close()
				if !p.online.Load() {
					return
				}
				upstream, err := net.DialTimeout("tcp", strings.TrimPrefix(target, "nntp://"), time.Second)
				if err != nil {
					return
				}
				defer upstream.Close()
				_ = upstream.SetDeadline(time.Now().Add(15 * time.Second))
				_ = client.SetDeadline(time.Now().Add(15 * time.Second))
				copied := make(chan struct{})
				go func() {
					defer close(copied)
					defer upstream.Close()
					r := bufio.NewReader(client)
					inArticle := false
					for {
						line, err := r.ReadString('\n')
						if err != nil {
							return
						}
						if !inArticle && line == "POST\r\n" {
							p.posts.Add(1)
							inArticle = true
						}
						if inArticle && line == ".\r\n" {
							inArticle = false
						}
						if _, err = io.WriteString(upstream, line); err != nil {
							return
						}
					}
				}()
				r := bufio.NewReader(upstream)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						break
					}
					if strings.HasPrefix(line, "240 ") && p.loseACK.Swap(false) {
						p.online.Store(false)
						break
					}
					if _, err = io.WriteString(client, line); err != nil {
						break
					}
				}
				client.Close()
				upstream.Close()
				<-copied
			}()
		}
	}()
	t.Cleanup(func() { listener.Close(); <-p.done; p.wg.Wait() })
	return p
}
func (p *newsProxy) endpoint() string { return "nntp://" + p.listener.Addr().String() }

func TestLostACKIsVerifiedAfterRestartWithoutReposting(t *testing.T) {
	t.Parallel()
	cfg, _, news := fixture(t)
	proxy := proxyNews(t, news.Endpoint())
	cfg.NNTP = proxy.endpoint()
	w := open(t, cfg)
	source := send(t, w, "A receipt can get lost after storage succeeds.")
	proxy.loseACK.Store(true)
	id := domain.NewID()
	article, err := w.Resurrect(t.Context(), id, []string{source.ID}, "Lost ACK", "Verify the intended article before retrying.")
	var queued *workspace.QueuedError
	if !errors.As(err, &queued) {
		t.Fatalf("want durable queued result, got %v", err)
	}
	if len(w.Snapshot().Threads) != 0 || len(w.Snapshot().Pending) != 1 {
		t.Fatal("unconfirmed article was presented as saved or draft was lost")
	}
	w.Close()
	proxy.online.Store(true)
	restarted := open(t, cfg)
	snapshot := restarted.Snapshot()
	if len(snapshot.Threads) != 1 || snapshot.Threads[0].Root.ID != article.ID || len(snapshot.Pending) != 0 {
		t.Fatalf("automatic recovery failed: %+v", snapshot)
	}
	if proxy.posts.Load() != 1 {
		t.Fatalf("lost receipt caused %d POSTs; want exactly one", proxy.posts.Load())
	}
	if _, err = restarted.Resurrect(t.Context(), id, []string{source.ID}, "Lost ACK", "Verify the intended article before retrying."); err != nil {
		t.Fatal(err)
	}
	if proxy.posts.Load() != 1 {
		t.Fatal("explicit retry reposted a confirmed article")
	}
}

func TestQueuedDraftSurvivesSourceEvictionAndRecovers(t *testing.T) {
	t.Parallel()
	cfg, _, news := fixture(t)
	proxy := proxyNews(t, news.Endpoint())
	cfg.NNTP = proxy.endpoint()
	w := open(t, cfg)
	source := send(t, w, "Keep this source even after it leaves the chat window.")
	proxy.online.Store(false)
	base := api(t, w)
	id := domain.NewID()
	var accepted struct {
		domain.Article
		State string `json:"state"`
	}
	request(t, base, "/api/resurrect", map[string]any{"operation_id": id, "message_ids": []string{source.ID}, "title": "Offline draft", "summary": "Keep the full source snapshot."}, 202, &accepted)
	if accepted.State != "queued" || len(w.Snapshot().Threads) != 0 {
		t.Fatal("offline save was not reported as queued")
	}
	w.Close()
	var cache map[string]any
	if err := domain.LoadJSON(cfg.Cache, &cache); err != nil {
		t.Fatal(err)
	}
	cache["messages"] = []any{}
	if err := domain.SaveJSON(cfg.Cache, cache); err != nil {
		t.Fatal(err)
	}
	proxy.online.Store(true)
	restarted := open(t, cfg)
	article, ok := restarted.Article(accepted.ID)
	if !ok || !strings.Contains(article.Body, source.Text) {
		t.Fatal("recovery depended on the evicted source cache")
	}
	if _, err := restarted.Resurrect(t.Context(), id, []string{source.ID}, "Offline draft", "Keep the full source snapshot."); err != nil {
		t.Fatalf("retry after source eviction: %v", err)
	}
	if proxy.posts.Load() != 1 {
		t.Fatalf("want one recovered POST, got %d", proxy.posts.Load())
	}
}

func TestSavedAnnouncementRecoversSeparately(t *testing.T) {
	t.Parallel()
	cfg, irc, _ := fixture(t)
	w := open(t, cfg)
	source := send(t, w, "The archive and chat can fail independently.")
	irc.Close()
	eventually(t, func() bool { return !w.Snapshot().IRCOnline })
	article, err := w.Resurrect(t.Context(), domain.NewID(), []string{source.ID}, "Archive stays saved", "Retry the announcement separately.")
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Snapshot().Threads) != 1 || w.Snapshot().PendingDeliveries != 1 {
		t.Fatal("archive confirmation and announcement failure were conflated")
	}
	w.Close()
	newIRC, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(newIRC.Close)
	cfg.IRC = newIRC.Endpoint()
	restarted := open(t, cfg)
	for i := 0; i < 3; i++ {
		if err = restarted.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	announcements := 0
	for _, message := range restarted.Snapshot().Messages {
		if message.Text == "Saved decision: "+article.Subject {
			announcements++
		}
	}
	if announcements != 1 || restarted.Snapshot().PendingDeliveries != 0 {
		t.Fatalf("want one acknowledged announcement; got %d", announcements)
	}
}

func TestRevocationPreventsQueuedPhonePost(t *testing.T) {
	t.Parallel()
	cfg, _, news := fixture(t)
	proxy := proxyNews(t, news.Endpoint())
	cfg.NNTP = proxy.endpoint()
	w := open(t, cfg)
	source := send(t, w, "Choose a single thread to continue.")
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{source.ID}, "Scope matters", "Only this decision is shared.")
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := w.Handoff(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	proxy.online.Store(false)
	_, err = w.PhoneReply(t.Context(), ticket.ID, "Do not deliver after revocation.", domain.NewID())
	var queued *workspace.QueuedError
	if !errors.As(err, &queued) {
		t.Fatal("phone reply should be queued")
	}
	if err = w.Revoke(ticket.ID); err != nil {
		t.Fatal(err)
	}
	w.Close()
	proxy.online.Store(true)
	restarted := open(t, cfg)
	if len(restarted.Snapshot().Threads[0].Replies) != 0 || proxy.posts.Load() != 1 {
		t.Fatal("revoked handoff was posted on recovery")
	}
}

func TestConflictingArchiveContentIsNotAcknowledged(t *testing.T) {
	t.Parallel()
	cfg, _, news := fixture(t)
	w := open(t, cfg)
	source := send(t, w, "The intended content must also match.")
	op := domain.NewID()
	foreign := domain.Article{ID: domain.ArticleID("resurrect:op", cfg.WorkspaceID, op), Subject: "Different content", Body: "Existing article", Author: "someone", Group: domain.Group, Origin: "nntp", Time: time.Now()}
	reader := wire.NNTP{Endpoint: news.Endpoint()}
	if err := reader.Post(t.Context(), foreign); err != nil {
		t.Fatal(err)
	}
	_, err := w.Resurrect(t.Context(), op, []string{source.ID}, "My decision", "My intended content.")
	if !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	got, err := reader.Article(t.Context(), foreign.ID)
	if err != nil || got.Body != foreign.Body {
		t.Fatalf("existing article changed: %v", err)
	}
	if err = w.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	pending := w.Snapshot().Pending
	if len(pending) != 1 || pending[0].State != "failed" {
		t.Fatalf("failed draft disappeared after refresh: %+v", pending)
	}
	request(t, api(t, w), "/api/operations/retry", map[string]any{"operation_id": op}, 409, nil)
}

func TestQueuedDraftRecoversWhileGatewayStaysOpen(t *testing.T) {
	t.Parallel()
	cfg, _, news := fixture(t)
	proxy := proxyNews(t, news.Endpoint())
	cfg.NNTP = proxy.endpoint()
	w := open(t, cfg)
	source := send(t, w, "Reconnect without closing the workspace.")
	proxy.online.Store(false)
	article, err := w.Resurrect(t.Context(), domain.NewID(), []string{source.ID}, "Reconnect in place", "Resume the submitted draft automatically.")
	var queued *workspace.QueuedError
	if !errors.As(err, &queued) {
		t.Fatalf("expected queued draft: %v", err)
	}
	proxy.online.Store(true)
	eventually(t, func() bool { _, exists := w.Article(article.ID); return exists && len(w.Snapshot().Pending) == 0 })
	if proxy.posts.Load() != 1 {
		t.Fatalf("wanted one post after reconnect, got %d", proxy.posts.Load())
	}
}
