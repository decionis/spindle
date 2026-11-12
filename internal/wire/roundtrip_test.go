// Package wire — P1 protocol boundary tests.
//
// Exit criteria (brief.implement.md P1):
//  1. Two clients exchange a real IRC message; the server-assigned msgid is
//     preserved, non-empty, and distinct per message.
//  2. A UTF-8 NNTP article survives encode → POST → retrieve → decode with
//     its MIME headers, dot-stuffing, References, and SourceIDs intact.
//  3. After a workspace is closed and re-opened with the same cache path, its
//     article list is identical to what was persisted.
//  4. A server that does not advertise message-tags or echo-message causes
//     ConnectIRC to return a descriptive error immediately.
//
// These tests use the lab fixtures, which are loopback-only and explicitly
// labeled as demo infrastructure. They do not claim independent Ergo or INN2
// compatibility.
package wire_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

// ── helper ───────────────────────────────────────────────────────────────────

func ctx5s(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// ── 1. IRC message exchange — server ID preserved ────────────────────────────

func TestIRC_ServerIDPreserved(t *testing.T) {
	t.Parallel()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal("start IRC lab:", err)
	}
	t.Cleanup(irc.Close)

	ctx := ctx5s(t)
	received := make(chan domain.Message, 4)

	alice, err := wire.ConnectIRC(ctx, irc.Endpoint(), "alice", nil,
		func(m domain.Message) { received <- m }, nil)
	if err != nil {
		t.Fatal("connect alice:", err)
	}
	t.Cleanup(alice.Close)

	bob, err := wire.ConnectIRC(ctx, irc.Endpoint(), "bob", nil, nil, nil)
	if err != nil {
		t.Fatal("connect bob:", err)
	}
	t.Cleanup(bob.Close)

	rid := domain.NewID()
	sent, err := alice.Send(ctx, "deploy retries must reuse the idempotency key", "test", rid)
	if err != nil {
		t.Fatal("alice Send:", err)
	}
	if sent.ID == "" {
		t.Fatal("sent.ID must be non-empty (server-assigned msgid)")
	}

	rid2 := domain.NewID()
	sent2, err := bob.Send(ctx, "agreed — three retries, same key", "test", rid2)
	if err != nil {
		t.Fatal("bob Send:", err)
	}
	if sent2.ID == "" {
		t.Fatal("sent2.ID must be non-empty")
	}
	if sent.ID == sent2.ID {
		t.Fatalf("server must assign distinct msgids; both got %q", sent.ID)
	}

	// The message received by Alice's handler must carry the same server ID.
	var got domain.Message
	select {
	case got = <-received:
	case <-ctx.Done():
		t.Fatal("timed out waiting for message delivery")
	}
	if got.ID != sent.ID {
		t.Fatalf("received ID %q != sent ID %q", got.ID, sent.ID)
	}
	if got.Text != sent.Text {
		t.Fatalf("received Text %q != sent Text %q", got.Text, sent.Text)
	}
}

// ── 2. NNTP article round-trip — MIME, dot-stuffing, References, SourceIDs ──

func TestNNTP_ArticleRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal("start NNTP lab:", err)
	}
	t.Cleanup(news.Close)

	ctx := ctx5s(t)
	n := wire.NNTP{Endpoint: news.Endpoint()}

	root := domain.Article{
		ID:        domain.ArticleID("test:root", "id-a", "id-b"),
		Subject:   "Keep deploy retries idempotent — résumé test 🔑",
		Author:    "Mélodie",
		Body:      "Reuse the original key on every retry.\n\nSecond paragraph with a leading dot:\n. starts here\n\nFin.",
		Group:     domain.Group,
		Time:      time.Now().UTC().Truncate(time.Second),
		SourceIDs: []string{"aabbccdd1122", "eeff33445566"},
		Origin:    "test",
	}
	if err := n.Post(ctx, root); err != nil {
		t.Fatal("Post root:", err)
	}

	articles, err := n.Articles(ctx)
	if err != nil {
		t.Fatal("Articles:", err)
	}
	if len(articles) != 1 {
		t.Fatalf("expected 1 article, got %d", len(articles))
	}
	got := articles[0]

	if got.ID != root.ID {
		t.Errorf("ID: want %q, got %q", root.ID, got.ID)
	}
	if got.Subject != root.Subject {
		t.Errorf("Subject: want %q, got %q", root.Subject, got.Subject)
	}
	if got.Author != root.Author {
		t.Errorf("Author: want %q, got %q", root.Author, got.Author)
	}
	if got.Body != root.Body {
		t.Errorf("Body differs.\nwant:\n%s\ngot:\n%s", root.Body, got.Body)
	}
	if !utf8.ValidString(got.Body) {
		t.Error("Body is not valid UTF-8 after round-trip")
	}
	if len(got.SourceIDs) != len(root.SourceIDs) {
		t.Errorf("SourceIDs len: want %d, got %d", len(root.SourceIDs), len(got.SourceIDs))
	}
	for i, id := range root.SourceIDs {
		if i >= len(got.SourceIDs) || got.SourceIDs[i] != id {
			t.Errorf("SourceIDs[%d]: want %q, got %q", i, id, got.SourceIDs[i])
		}
	}

	// Reply: References chain must be preserved.
	reply := domain.Article{
		ID:         domain.ArticleID("test:reply", root.ID, "req-1"),
		Subject:    "Re: " + root.Subject,
		Author:     "Sol",
		Body:       "Confirmed. Backoff: 1 s, 2 s, 4 s.",
		Group:      domain.Group,
		Time:       root.Time.Add(time.Minute),
		References: []string{root.ID},
		Origin:     "test",
	}
	if err := n.Post(ctx, reply); err != nil {
		t.Fatal("Post reply:", err)
	}
	articles, err = n.Articles(ctx)
	if err != nil {
		t.Fatal("Articles after reply:", err)
	}
	var gotReply domain.Article
	for _, a := range articles {
		if a.ID == reply.ID {
			gotReply = a
		}
	}
	if gotReply.ID == "" {
		t.Fatal("reply article not found after POST")
	}
	if len(gotReply.References) != 1 || gotReply.References[0] != root.ID {
		t.Errorf("References: want [%q], got %v", root.ID, gotReply.References)
	}
}

// ── 3. Cache survives workspace restart ──────────────────────────────────────

func TestWorkspace_RestartPreservesCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal("start IRC lab:", err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal("start NNTP lab:", err)
	}
	t.Cleanup(news.Close)

	cachePath := filepath.Join(dir, "ws.json")
	cfg := workspace.Config{
		WorkspaceID: "test-workspace",
		IRC:         irc.Endpoint(),
		NNTP:        news.Endpoint(),
		Nick:        "tester",
		Cache:       cachePath,
		Store:       cachePath + ".db",
		Lab:         true,
	}

	// First session: send a message, Resurrect a decision, close.
	var threadID string
	func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		w, err := workspace.Open(ctx, cfg)
		if err != nil {
			t.Fatal("open workspace (first):", err)
		}
		defer w.Close()

		// Wait for IRC/NNTP connections.
		time.Sleep(150 * time.Millisecond)

		rid := domain.NewID()
		msg, err := w.Send(ctx, "idempotency key decision", rid)
		if err != nil {
			t.Fatal("Send:", err)
		}

		art, err := w.Resurrect(ctx, rid, []string{msg.ID}, "Keep retries idempotent", "Reuse the original key.")
		if err != nil {
			t.Fatal("Resurrect:", err)
		}
		threadID = art.ID

		snap := w.Snapshot()
		if len(snap.Threads) == 0 {
			t.Fatal("no threads after Resurrect (first session)")
		}
	}()

	// Cache file must exist.
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatal("cache file must exist after Close:", err)
	}

	// Second session: same config — verify article persisted.
	func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		w, err := workspace.Open(ctx, cfg)
		if err != nil {
			t.Fatal("open workspace (second):", err)
		}
		defer w.Close()

		// Give the workspace time to load from cache / NNTP.
		time.Sleep(300 * time.Millisecond)

		snap := w.Snapshot()
		if len(snap.Threads) == 0 {
			t.Fatal("threads must survive workspace restart via cache")
		}
		found := false
		for _, th := range snap.Threads {
			if th.Root.ID == threadID {
				found = true
			}
		}
		if !found {
			t.Errorf("original thread %q not found after restart; got %d thread(s)", threadID, len(snap.Threads))
		}
	}()
}

// ── 4. Missing capabilities → clear error ────────────────────────────────────

// bareIRC is a minimal TCP server that advertises no IRCv3 capabilities.
// It must cause ConnectIRC to fail with a message naming the missing caps.
func startBareIRC(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("listen bare IRC:", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				// Send greeting so the client does not timeout on the initial read.
				fmt.Fprintf(c, ":bare.local 200 test :Ready\r\n")
				sc := bufio.NewScanner(c)
				sc.Buffer(make([]byte, 1024), 4096)
				for sc.Scan() {
					upper := strings.ToUpper(strings.TrimSpace(sc.Text()))
					switch {
					case strings.HasPrefix(upper, "CAP LS"):
						// Empty capability list.
						fmt.Fprintf(c, ":bare.local CAP * LS :\r\n")
					case strings.HasPrefix(upper, "CAP REQ"):
						fmt.Fprintf(c, ":bare.local CAP * NAK :unsupported\r\n")
					case strings.HasPrefix(upper, "NICK"), strings.HasPrefix(upper, "USER"),
						strings.HasPrefix(upper, "CAP END"), strings.HasPrefix(upper, "JOIN"):
						// Accept silently; don't send 001 — client should fail on cap negotiation.
					case strings.HasPrefix(upper, "PING"):
						parts := strings.SplitN(sc.Text(), " ", 2)
						if len(parts) == 2 {
							fmt.Fprintf(c, "PONG %s\r\n", parts[1])
						}
					}
				}
			}(c)
		}
	}()
	t.Cleanup(func() { _ = l.Close(); <-done })
	return "irc://" + l.Addr().String()
}

func TestIRC_NoCapsRejected(t *testing.T) {
	t.Parallel()
	endpoint := startBareIRC(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	_, err := wire.ConnectIRC(ctx, endpoint, "tester", nil, nil, nil)
	if err == nil {
		t.Fatal("expected an error when capabilities are missing; got nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, "message-tags") && !strings.Contains(msg, "capability") && !strings.Contains(msg, "echo-message") {
		t.Errorf("error must name the missing capabilities; got: %q", msg)
	}
}

// ── MIME encode / decode unit ────────────────────────────────────────────────

func TestEncodeDecodeArticle_RoundTrip(t *testing.T) {
	t.Parallel()
	a := domain.Article{
		ID:        domain.ArticleID("unit:mime", "x1"),
		Subject:   "Unicode résumé 日本語 🔑",
		Author:    "Mélodie Ångström",
		Body:      "First line.\n. dot start line\nLast line.",
		Group:     domain.Group,
		Time:      time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC),
		SourceIDs: []string{"aabbccdd1122"},
		Origin:    "unit-test",
	}
	raw := wire.EncodeArticle(a)
	if len(raw) == 0 {
		t.Fatal("EncodeArticle returned empty bytes")
	}
	// CRLF check: every \n must be preceded by \r.
	rawStr := string(raw)
	for i, ch := range rawStr {
		if ch == '\n' && (i == 0 || rawStr[i-1] != '\r') {
			t.Errorf("bare LF at byte %d — transport framing must use CRLF", i)
			break
		}
	}
	got, err := wire.DecodeArticle(raw)
	if err != nil {
		t.Fatal("DecodeArticle:", err)
	}
	checks := []struct{ name, want, got string }{
		{"ID", a.ID, got.ID},
		{"Subject", a.Subject, got.Subject},
		{"Author", a.Author, got.Author},
		{"Body", a.Body, got.Body},
		{"Group", a.Group, got.Group},
		{"Origin", a.Origin, got.Origin},
	}
	for _, c := range checks {
		if c.want != c.got {
			t.Errorf("%s: want %q, got %q", c.name, c.want, c.got)
		}
	}
}
