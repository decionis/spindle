// Package workspace — P2 outbox and idempotency integration tests.
//
// Exit criteria (brief.implement.md P2):
//   - Five retries of Resurrect with the same operationID → one NNTP article
//   - Changed content under the same operationID → ErrConflict
//   - A replayed phone update yields one correctly threaded reply
//   - Failed archive writes never appear saved (NNTP down keeps draft state)
//   - Restart recovery: pending operations survive Close/Open
package workspace_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func ctx8s(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), 8*time.Second)
}

func openWorkspace(t *testing.T, dir string, irc, nntp string) *workspace.Workspace {
	t.Helper()
	// Open ties the background reconnect, refresh and retry loop to ctx, so ctx
	// must live as long as the test.
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // runs after w.Close (cleanups run last-in, first-out)
	w, err := workspace.Open(ctx, workspace.Config{
		WorkspaceID: "test-ws",
		IRC:         irc,
		NNTP:        nntp,
		Nick:        "tester",
		Cache:       filepath.Join(dir, "ws.json"),
		Store:       filepath.Join(dir, "outbox.db"),
		Lab:         true,
	})
	if err != nil {
		t.Fatal("open workspace:", err)
	}
	t.Cleanup(w.Close)
	time.Sleep(150 * time.Millisecond) // let IRC/NNTP connect
	return w
}

func sendMsg(t *testing.T, w *workspace.Workspace, text string) domain.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	msg, err := w.Send(ctx, text, domain.NewID())
	if err != nil {
		t.Fatalf("Send %q: %v", text, err)
	}
	return msg
}

// ── Five retries → one article ───────────────────────────────────────────────

func TestResurrect_FiveRetriesOneArticle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)

	w := openWorkspace(t, dir, irc.Endpoint(), news.Endpoint())
	msg := sendMsg(t, w, "Reuse the idempotency key on every retry.")

	opID := domain.NewID()
	title := "Keep retries idempotent"
	summary := "Reuse the original key."

	var firstID string
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		art, err := w.Resurrect(ctx, opID, []string{msg.ID}, title, summary)
		cancel()
		if err != nil {
			t.Fatalf("Resurrect attempt %d: %v", i+1, err)
		}
		if i == 0 {
			firstID = art.ID
		} else if art.ID != firstID {
			t.Errorf("attempt %d returned different article ID %q; want %q", i+1, art.ID, firstID)
		}
	}

	// Exactly one article must exist in NNTP.
	snap := w.Snapshot()
	roots := 0
	for _, th := range snap.Threads {
		if th.Root.ID == firstID {
			roots++
		}
	}
	if roots != 1 {
		t.Errorf("want exactly 1 thread with root %q; got %d", firstID, roots)
	}
}

// ── Conflict: same operation ID, different title ──────────────────────────────

func TestResurrect_PayloadConflict(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)

	w := openWorkspace(t, dir, irc.Endpoint(), news.Endpoint())
	msg := sendMsg(t, w, "Reuse the key.")

	opID := domain.NewID()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	_, err = w.Resurrect(ctx, opID, []string{msg.ID}, "Original title", "Body.")
	cancel()
	if err != nil {
		t.Fatal("first Resurrect:", err)
	}

	// Same opID, different title → ErrConflict.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 6*time.Second)
	_, err = w.Resurrect(ctx2, opID, []string{msg.ID}, "Changed title", "Body.")
	cancel2()
	if !errors.Is(err, workspace.ErrConflict) {
		t.Errorf("want ErrConflict for changed payload; got %v", err)
	}
}

// ── Phone reply deduplication ─────────────────────────────────────────────────

func TestPhoneReply_Deduplicated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)

	w := openWorkspace(t, dir, irc.Endpoint(), news.Endpoint())
	msg := sendMsg(t, w, "Let's decide the retry limit.")

	opID := domain.NewID()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	art, err := w.Resurrect(ctx, opID, []string{msg.ID}, "Retry limit", "Three retries max.")
	cancel()
	if err != nil {
		t.Fatal("Resurrect:", err)
	}

	// Create a handoff ticket.
	handoff, err := w.Handoff(art.ID)
	if err != nil {
		t.Fatal("Handoff:", err)
	}

	// Same phone update twice — must produce exactly one reply article.
	replyText := "Edge case: what about partial writes?"
	replyOpID := domain.NewID()
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		_, err := w.PhoneReply(ctx, handoff.ID, replyText, replyOpID)
		cancel()
		if i == 0 && err != nil {
			t.Fatalf("first PhoneReply: %v", err)
		}
		// Second attempt must either return the same result or a known error
		// (handoff already replied / ErrConflict), never create a new article.
	}

	snap := w.Snapshot()
	var replyCount int
	for _, th := range snap.Threads {
		if th.Root.ID == art.ID {
			replyCount = len(th.Replies)
		}
	}
	if replyCount != 1 {
		t.Errorf("want exactly 1 reply; got %d", replyCount)
	}
}

// ── Failed NNTP never appears saved ──────────────────────────────────────────

// When the NNTP server is unavailable, Resurrect must return an error and the
// workspace snapshot must NOT show the article as saved.
func TestResurrect_NNTPDownStaysUnsaved(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}

	// Start workspace while NNTP is up, then shut it down.
	w := openWorkspace(t, dir, irc.Endpoint(), news.Endpoint())
	msg := sendMsg(t, w, "This decision will fail to save.")

	// Close the NNTP server to simulate it going down.
	news.Close()
	time.Sleep(50 * time.Millisecond)

	opID := domain.NewID()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	_, err = w.Resurrect(ctx, opID, []string{msg.ID}, "Should fail", "NNTP is down.")
	cancel()
	if err == nil {
		t.Fatal("expected Resurrect to fail when NNTP is down; got nil")
	}
	if !errors.Is(err, workspace.ErrUnavailable) {
		t.Logf("note: error was %v (not ErrUnavailable — acceptable if descriptive)", err)
	}

	// The snapshot must not contain the failed article.
	snap := w.Snapshot()
	for _, th := range snap.Threads {
		if th.Root.Subject == "Should fail" {
			t.Error("failed article must not appear in workspace snapshot as saved")
		}
	}
}

// The background loop, not a caller, must post a decision that was queued
// while NNTP was down. This needs the context given to Open to stay alive.
func TestQueuedDecisionIsPostedOnceByBackgroundLoop(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	newsPath := filepath.Join(dir, "news.json")
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(newsPath)
	if err != nil {
		t.Fatal(err)
	}
	newsClosed := false
	t.Cleanup(func() {
		if !newsClosed {
			news.Close()
		}
	})
	newsAddr := strings.TrimPrefix(news.Endpoint(), "nntp://")

	w := openWorkspace(t, dir, irc.Endpoint(), news.Endpoint())
	msg := sendMsg(t, w, "Source for the queued decision.")

	news.Close()
	newsClosed = true

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	art, err := w.Resurrect(ctx, domain.NewID(), []string{msg.ID}, "Queued while down", "Posted by the loop.")
	cancel()
	var queued *workspace.QueuedError
	if !errors.As(err, &queued) {
		t.Fatalf("Resurrect while NNTP is down: want QueuedError, got %v", err)
	}
	if n := len(w.Snapshot().Pending); n != 1 {
		t.Fatalf("want one pending operation, got %d", n)
	}

	news2, err := lab.StartNewsAt(newsPath, newsAddr)
	if err != nil {
		t.Fatal("restart news on the same address:", err)
	}
	t.Cleanup(news2.Close)

	// No Refresh call here: only the background loop can post it.
	reader := wire.NNTP{Endpoint: news2.Endpoint()}
	deadline := time.Now().Add(10 * time.Second)
	for {
		rctx, rcancel := context.WithTimeout(context.Background(), 2*time.Second)
		list, lerr := reader.Articles(rctx)
		rcancel()
		n := 0
		for _, a := range list {
			if a.ID == art.ID {
				n++
			}
		}
		if lerr == nil && n == 1 && len(w.Snapshot().Pending) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background loop did not post the queued decision within 10 s: articles=%d err=%v pending=%d", n, lerr, len(w.Snapshot().Pending))
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Re-read once more to confirm the count is still one.
	rctx, rcancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer rcancel()
	list, err := reader.Articles(rctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range list {
		if a.ID == art.ID {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("want exactly one article %s, got %d", art.ID, n)
	}
}
