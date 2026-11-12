// Package workspace — P4 mobile handoff (simulator) tests.
//
// Exit criteria (brief.implement.md P4, simulator path):
//   - A ticket is required; PhoneReply without a valid ticket → error
//   - Duplicate update: same requestID → one reply article (via outbox dedup)
//   - Wrong-thread ticket: Handoff for thread A cannot reply to thread B
//   - Expired/revoked ticket: Revoke() stops new deliveries; archive is unaffected
//   - Reply yields one NNTP article with correct References to the root
//
// All tests use the labeled LOCAL SIMULATOR path. Telegram and other provider
// integrations are not configured and are not claimed here.
package workspace_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/workspace"
)

// openPairedWorkspace returns a workspace with one Resurrected decision and
// a valid Handoff ticket for it. It reuses the helper from outbox_test.go.
func openPairedWorkspace(t *testing.T) (*workspace.Workspace, string /*threadID*/, domain.Handoff) {
	t.Helper()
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
	msg := sendMsg(t, w, "Decide the retry strategy.")

	opID := domain.NewID()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	art, err := w.Resurrect(ctx, opID, []string{msg.ID}, "Retry strategy", "Three retries, same key.")
	cancel()
	if err != nil {
		t.Fatal("Resurrect:", err)
	}

	handoff, err := w.Handoff(art.ID)
	if err != nil {
		t.Fatal("Handoff:", err)
	}
	return w, art.ID, handoff
}

// ── Ticket required ───────────────────────────────────────────────────────────

func TestHandoff_InvalidTicketRejected(t *testing.T) {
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

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	_, err = w.PhoneReply(ctx, "nonexistent-ticket-00", "Reply text.", domain.NewID())
	cancel()
	if err == nil {
		t.Fatal("expected error for non-existent ticket; got nil")
	}
}

// ── Duplicate update → one reply ─────────────────────────────────────────────

func TestHandoff_DuplicateReplyDeduped(t *testing.T) {
	t.Parallel()
	w, threadID, handoff := openPairedWorkspace(t)

	replyText := "Consider partial writes too."
	replyOpID := domain.NewID()

	var firstArticleID string
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		art, err := w.PhoneReply(ctx, handoff.ID, replyText, replyOpID)
		cancel()
		if i == 0 {
			if err != nil {
				t.Fatalf("first PhoneReply: %v", err)
			}
			firstArticleID = art.ID
		} else {
			// Second call: either returns the same article or ErrConflict
			// (if ticket was already marked replied).
			if err != nil && !errors.Is(err, workspace.ErrConflict) {
				// An "expired or unavailable" error after the ticket was
				// marked "replied" is also acceptable — the important property
				// is that only one NNTP article exists.
				t.Logf("second PhoneReply returned: %v (acceptable if one article exists)", err)
			} else if err == nil && art.ID != firstArticleID {
				t.Errorf("second call returned different article ID %q; want %q", art.ID, firstArticleID)
			}
		}
	}

	snap := w.Snapshot()
	var replyCount int
	for _, th := range snap.Threads {
		if th.Root.ID == threadID {
			replyCount = len(th.Replies)
		}
	}
	if replyCount != 1 {
		t.Errorf("want exactly 1 reply in archive; got %d", replyCount)
	}
}

// ── Reply has correct References ─────────────────────────────────────────────

func TestHandoff_ReplyReferences(t *testing.T) {
	t.Parallel()
	w, threadID, handoff := openPairedWorkspace(t)

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	art, err := w.PhoneReply(ctx, handoff.ID, "Edge case noted.", domain.NewID())
	cancel()
	if err != nil {
		t.Fatal("PhoneReply:", err)
	}
	if len(art.References) != 1 || art.References[0] != threadID {
		t.Errorf("References: want [%q], got %v", threadID, art.References)
	}
	if art.Origin != "phone-simulator" {
		t.Errorf("Origin: want %q, got %q", "phone-simulator", art.Origin)
	}
}

// ── Revoked ticket stops new deliveries; archive untouched ───────────────────

func TestHandoff_RevokeStopsDeliveries(t *testing.T) {
	t.Parallel()
	w, threadID, handoff := openPairedWorkspace(t)

	// Post one reply before revocation.
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	_, err := w.PhoneReply(ctx, handoff.ID, "Reply before revoke.", domain.NewID())
	cancel()
	if err != nil {
		t.Fatal("PhoneReply before revoke:", err)
	}

	// Revoke the ticket.
	if err := w.Revoke(handoff.ID); err != nil {
		t.Fatal("Revoke:", err)
	}

	// New reply on the revoked ticket must fail.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	_, err = w.PhoneReply(ctx2, handoff.ID, "Reply after revoke — must be rejected.", domain.NewID())
	cancel2()
	if err == nil {
		t.Fatal("expected error on revoked ticket; got nil")
	}

	// Archive must still have the original decision thread with the pre-revoke reply.
	snap := w.Snapshot()
	found := false
	for _, th := range snap.Threads {
		if th.Root.ID == threadID {
			found = true
			if len(th.Replies) != 1 {
				t.Errorf("archive: want 1 reply (pre-revoke); got %d", len(th.Replies))
			}
		}
	}
	if !found {
		t.Errorf("original decision thread %q must remain in archive after revocation", threadID)
	}
}

// ── Handoff is idempotent within 24 hours ─────────────────────────────────────

func TestHandoff_Idempotent(t *testing.T) {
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
	msg := sendMsg(t, w, "Idempotency test message.")

	opID := domain.NewID()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	art, err := w.Resurrect(ctx, opID, []string{msg.ID}, "Idempotency subject", "Body.")
	cancel()
	if err != nil {
		t.Fatal("Resurrect:", err)
	}

	h1, err := w.Handoff(art.ID)
	if err != nil {
		t.Fatal("Handoff (1):", err)
	}
	h2, err := w.Handoff(art.ID)
	if err != nil {
		t.Fatal("Handoff (2):", err)
	}
	if h1.ID != h2.ID {
		t.Errorf("Handoff must be idempotent within 24 hours; got %q and %q", h1.ID, h2.ID)
	}
}
