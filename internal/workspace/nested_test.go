// Requirement 7.1: a reply may answer the root or any reply in the same
// thread. References lists the root first and the direct parent last.
package workspace_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func nestedFixture(t *testing.T) (*workspace.Workspace, domain.Article) {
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
	return w, decision(t, w, "Nested source", "Nested root")
}

func decision(t *testing.T, w *workspace.Workspace, source, title string) domain.Article {
	t.Helper()
	msg := sendMsg(t, w, source)
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{msg.ID}, title, "Body.")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestReplyToReplySetsReferencesRootFirstParentLast(t *testing.T) {
	t.Parallel()
	w, root := nestedFixture(t)
	first, err := w.ReplyTo(t.Context(), root.ID, root.ID, "first", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.ReplyTo(t.Context(), root.ID, first.ID, "answers first", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	third, err := w.ReplyTo(t.Context(), root.ID, second.ID, "answers second", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{root.ID}; !slices.Equal(first.References, want) {
		t.Fatalf("first References = %v; want %v", first.References, want)
	}
	if want := []string{root.ID, first.ID}; !slices.Equal(second.References, want) {
		t.Fatalf("second References = %v; want %v", second.References, want)
	}
	if want := []string{root.ID, first.ID, second.ID}; !slices.Equal(third.References, want) {
		t.Fatalf("third References = %v; want %v", third.References, want)
	}
	if got := w.Snapshot().Threads[0].Replies; len(got) != 3 {
		t.Fatalf("thread has %d replies; want 3", len(got))
	}
	// Reply keeps answering the root.
	plain, err := w.Reply(t.Context(), root.ID, "plain", domain.NewID())
	if err != nil || !slices.Equal(plain.References, []string{root.ID}) {
		t.Fatalf("Reply = %v, %v; want References [root]", plain.References, err)
	}
}

func TestDeepReplyChainKeepsRootAndLastParentsWithinTheLimit(t *testing.T) {
	t.Parallel()
	w, root := nestedFixture(t)
	chain := []domain.Article{root}
	for i := 1; i <= 26; i++ {
		parent := chain[len(chain)-1]
		next, err := w.ReplyTo(t.Context(), root.ID, parent.ID, "depth", domain.NewID())
		if err != nil {
			t.Fatalf("depth %d: %v", i, err)
		}
		chain = append(chain, next)
		if len(next.References) > 20 {
			t.Fatalf("depth %d: %d references; want at most 20", i, len(next.References))
		}
		if next.References[0] != root.ID || next.References[len(next.References)-1] != parent.ID {
			t.Fatalf("depth %d: References must start with the root and end with the parent: %v", i, next.References)
		}
	}
	last := chain[len(chain)-1]
	want := append([]string{root.ID}, ids(chain[len(chain)-20:len(chain)-1])...)
	if !slices.Equal(last.References, want) {
		t.Fatalf("deepest References = %v; want root plus the last 19 parents", last.References)
	}
	if n := len(w.Snapshot().Threads[0].Replies); n != 26 {
		t.Fatalf("thread replies = %d; want 26", n)
	}
}

func ids(list []domain.Article) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.ID
	}
	return out
}

func TestReplyParentFromAnotherOrHiddenThreadOrUnknownIsRefused(t *testing.T) {
	t.Parallel()
	w, rootA := nestedFixture(t)
	rootB := decision(t, w, "Other source", "Other root")
	replyB, err := w.ReplyTo(t.Context(), rootB.ID, rootB.ID, "in B", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	for name, parent := range map[string]string{
		"reply of another thread": replyB.ID,
		"root of another thread":  rootB.ID,
		"unknown":                 domain.ArticleID("reply:terminal", "test-ws", "nobody"),
		"not a Message-ID":        "<bad id>",
	} {
		_, err := w.ReplyTo(t.Context(), rootA.ID, parent, "x", domain.NewID())
		if err == nil || !strings.Contains(err.Error(), "parent") {
			t.Fatalf("%s: err = %v; want a refusal that names the parent", name, err)
		}
	}
	if _, err = w.Forget(t.Context(), rootB.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = w.ReplyTo(t.Context(), rootA.ID, replyB.ID, "x", domain.NewID()); err == nil {
		t.Fatal("a parent in a removed thread must be refused")
	}
	if _, err = w.ReplyTo(t.Context(), rootB.ID, replyB.ID, "x", domain.NewID()); err == nil {
		t.Fatal("a reply inside a removed thread must be refused")
	}
	if n := len(w.Snapshot().Pending); n != 0 {
		t.Fatalf("refused replies left %d pending operations", n)
	}
}

func TestReplyOperationWithChangedParentConflictsAndRetryIsIdempotent(t *testing.T) {
	t.Parallel()
	w, root := nestedFixture(t)
	first, err := w.Reply(t.Context(), root.ID, "first", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	rid := domain.NewID()
	a, err := w.ReplyTo(t.Context(), root.ID, first.ID, "nested", rid)
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.ReplyTo(t.Context(), root.ID, first.ID, "nested", rid)
	if err != nil || b.ID != a.ID || !slices.Equal(a.References, b.References) {
		t.Fatalf("retry = %+v, %v; want the saved reply", b, err)
	}
	if _, err = w.ReplyTo(t.Context(), root.ID, root.ID, "nested", rid); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("changed parent: want ErrConflict, got %v", err)
	}
	if _, err = w.Reply(t.Context(), root.ID, "nested", rid); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("default parent over a nested operation: want ErrConflict, got %v", err)
	}
	count := 0
	for _, r := range w.Snapshot().Threads[0].Replies {
		if r.ID == a.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("nested reply appears %d times; want 1", count)
	}
}

func TestQueuedNestedReplyKeepsItsParentAcrossRestart(t *testing.T) {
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
	closed := false
	t.Cleanup(func() {
		if !closed {
			news.Close()
		}
	})
	addr := strings.TrimPrefix(news.Endpoint(), "nntp://")
	w := openWorkspace(t, dir, irc.Endpoint(), news.Endpoint())
	root := decision(t, w, "Restart source", "Restart root")
	first, err := w.Reply(t.Context(), root.ID, "first", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	news.Close()
	closed = true
	rid := domain.NewID()
	ctx, cancel := ctx8s(t)
	queuedArticle, err := w.ReplyTo(ctx, root.ID, first.ID, "queued nested", rid)
	cancel()
	var queued *workspace.QueuedError
	if !errors.As(err, &queued) {
		t.Fatalf("want QueuedError while NNTP is down, got %v", err)
	}
	if !slices.Equal(queuedArticle.References, []string{root.ID, first.ID}) {
		t.Fatalf("queued References = %v", queuedArticle.References)
	}
	w.Close()

	news2, err := lab.StartNewsAt(newsPath, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news2.Close)
	w2 := openWorkspace(t, dir, irc.Endpoint(), news2.Endpoint())
	reader := wire.NNTP{Endpoint: news2.Endpoint()}
	deadline := time.Now().Add(10 * time.Second)
	for {
		rctx, rcancel := ctx8s(t)
		list, lerr := reader.Articles(rctx)
		rcancel()
		for _, a := range list {
			if a.ID == queuedArticle.ID && lerr == nil && len(w2.Snapshot().Pending) == 0 {
				if !slices.Equal(a.References, []string{root.ID, first.ID}) {
					t.Fatalf("posted References = %v; want [root first]", a.References)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("queued nested reply was not posted after restart: err=%v pending=%d", lerr, len(w2.Snapshot().Pending))
		}
		time.Sleep(50 * time.Millisecond)
	}
}
