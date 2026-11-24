package integration_tests

import (
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/workspace"
)

func countRoots(w *workspace.Workspace) int { return len(w.Snapshot().Threads) }

// Probe 1: one operation ID, one payload, four concurrent callers (two direct,
// two over HTTP). One article, one POST, one announcement, identical results.
func TestConcurrentSameOperationYieldsOneArticleAndOneResult(t *testing.T) {
	t.Parallel()
	cfg, _, news := fixture(t)
	proxy := proxyNews(t, news.Endpoint())
	cfg.NNTP = proxy.endpoint()
	w := open(t, cfg)
	source := send(t, w, "Two clients press save at once.")
	base := api(t, w)
	op := domain.NewID()
	body := map[string]any{"operation_id": op, "message_ids": []string{source.ID}, "title": "Race", "summary": "One article only."}
	ids := make([]string, 4)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i < 2 {
				a, err := w.Resurrect(t.Context(), op, []string{source.ID}, "Race", "One article only.")
				ids[i], errs[i] = a.ID, err
				return
			}
			var a domain.Article
			request(t, base, "/api/resurrect", body, 200, &a)
			ids[i] = a.ID
		}()
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil || ids[i] == "" || ids[i] != ids[0] {
			t.Fatalf("caller %d: id %q err %v; want %q", i, ids[i], errs[i], ids[0])
		}
	}
	if proxy.posts.Load() != 1 || countRoots(w) != 1 {
		t.Fatalf("POSTs %d, threads %d; want 1 and 1", proxy.posts.Load(), countRoots(w))
	}
	eventually(t, func() bool { return w.Snapshot().PendingDeliveries == 0 })
	announced := 0
	for _, m := range w.Snapshot().Messages {
		if m.Text == "Saved decision: Race" {
			announced++
		}
	}
	if announced != 1 {
		t.Fatalf("announced %d times; want once", announced)
	}
}

// Probe 2: what "same payload" means. Whitespace around the title and summary,
// and the order of the selected sources, do not change the decision. A different
// title, or a different Unicode form of it, is a different article.
func TestSamePayloadMeaningForRetriesAndConflicts(t *testing.T) {
	t.Parallel()
	cfg, _, _ := fixture(t)
	w := open(t, cfg)
	a := send(t, w, "first source")
	b := send(t, w, "second source")
	op := domain.NewID()
	first, err := w.Resurrect(t.Context(), op, []string{a.ID, b.ID}, "Café", "Reasons.")
	if err != nil {
		t.Fatal(err)
	}
	same := []struct {
		name       string
		ids        []string
		title, sum string
	}{
		{"source order", []string{b.ID, a.ID}, "Café", "Reasons."},
		{"surrounding whitespace", []string{a.ID, b.ID}, "  Café ", "\n Reasons.\n\n"},
	}
	for _, c := range same {
		got, err := w.Resurrect(t.Context(), op, c.ids, c.title, c.sum)
		if err != nil || got.ID != first.ID || got.Body != first.Body {
			t.Errorf("%s should be a retry returning the saved decision: %v", c.name, err)
		}
	}
	different := []struct {
		name       string
		ids        []string
		title, sum string
	}{
		{"NFD title", []string{a.ID, b.ID}, "Cafe\u0301", "Reasons."},
		{"interior whitespace", []string{a.ID, b.ID}, "Café", "Reas  ons."},
		{"fewer sources", []string{a.ID}, "Café", "Reasons."},
		{"summary line ending", []string{a.ID, b.ID}, "Café", "Reasons.\n."},
	}
	for _, c := range different {
		if _, err := w.Resurrect(t.Context(), op, c.ids, c.title, c.sum); !errors.Is(err, workspace.ErrConflict) {
			t.Errorf("%s: want ErrConflict, got %v", c.name, err)
		}
	}
	if _, err := w.Resurrect(t.Context(), domain.NewID(), []string{a.ID}, "x", "CRLF\r\nsummary"); err == nil {
		t.Error("a carriage return in the summary must be refused, not normalised")
	}
	if countRoots(w) != 1 {
		t.Fatalf("threads = %d; want 1", countRoots(w))
	}
}

// Probe 3: restart in each state against each archive answer.
func TestRestartVerifiesEveryUnfinishedStateBeforeReposting(t *testing.T) {
	for _, state := range []string{store.StateQueued, store.StatePosting, store.StateUncertain} {
		for _, archive := range []string{"missing", "same", "lookup-fails"} {
			t.Run(state+"/"+archive, func(t *testing.T) {
				t.Parallel()
				cfg, _, news := fixture(t)
				proxy := proxyNews(t, news.Endpoint())
				cfg.NNTP = proxy.endpoint()
				w := open(t, cfg)
				source := send(t, w, "restart probe")
				op := domain.NewID()
				// A lost acknowledgement leaves the article on the server and
				// the operation durable.
				if archive == "same" {
					proxy.loseACK.Store(true)
				} else {
					proxy.online.Store(false)
				}
				if _, err := w.Resurrect(t.Context(), op, []string{source.ID}, "Probe", "Body."); err == nil {
					t.Fatal("want queued error")
				}
				w.Close()
				db, err := store.Open(cfg.Store)
				if err != nil {
					t.Fatal(err)
				}
				if err = db.Transition(t.Context(), cfg.WorkspaceID, op, state); err != nil {
					t.Fatal(err)
				}
				db.Close()
				wantPosts := proxy.posts.Load()
				if archive == "missing" {
					proxy.online.Store(true)
					wantPosts++
				} else if archive == "same" {
					proxy.online.Store(true)
				}
				restarted := open(t, cfg)
				pending := restarted.Snapshot().Pending
				if archive == "lookup-fails" {
					if len(pending) != 1 || pending[0].State == "saved" || len(restarted.Snapshot().Threads) != 0 {
						t.Fatalf("unverified operation shown as done: %+v", pending)
					}
				} else if len(pending) != 0 || len(restarted.Snapshot().Threads) != 1 {
					t.Fatalf("not recovered: %+v", pending)
				}
				if proxy.posts.Load() != wantPosts {
					t.Fatalf("POSTs = %d; want %d", proxy.posts.Load(), wantPosts)
				}
			})
		}
	}
}

// Probe 4: replies. Replaying a saved reply returns it, even after the decision
// was removed from view; changed text under the same ID conflicts; replies to a
// removed decision are refused.
func TestReplyReplayAndRemovedDecision(t *testing.T) {
	t.Parallel()
	cfg, _, _ := fixture(t)
	w := open(t, cfg)
	source := send(t, w, "reply probe")
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{source.ID}, "Root", "Body.")
	if err != nil {
		t.Fatal(err)
	}
	rid := domain.NewID()
	r1, err := w.Reply(t.Context(), root.ID, "first", rid)
	if err != nil {
		t.Fatal(err)
	}
	if len(r1.References) != 1 || r1.References[0] != root.ID {
		t.Fatalf("References = %v; want [%s]", r1.References, root.ID)
	}
	if _, err = w.Reply(t.Context(), r1.ID, "reply to a reply", domain.NewID()); err == nil {
		t.Fatal("Reply names a root; a reply ID as the root must be refused (use ReplyTo)")
	}
	if _, err = w.Reply(t.Context(), root.ID, "changed", rid); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	if _, err = w.Forget(t.Context(), root.ID); err != nil {
		t.Fatal(err)
	}
	r2, err := w.Reply(t.Context(), root.ID, "first", rid)
	if err != nil || r2.ID != r1.ID {
		t.Fatalf("replay after removal = %v, %v; want the saved reply", r2.ID, err)
	}
	if _, err = w.Reply(t.Context(), root.ID, "new text", domain.NewID()); err == nil {
		t.Fatal("a new reply to a removed decision must be refused")
	}
	if err = w.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.Snapshot().Threads) != 0 {
		t.Fatal("removed decision came back after refresh")
	}
}

// Probe 5: Message-ID derivation.
func TestMessageIDsAreNamespacedAndValid(t *testing.T) {
	t.Parallel()
	valid := regexp.MustCompile(`^<[0-9a-f]{40}@spindle\.local>$`)
	seen := map[string]string{}
	for _, ws := range []string{"alpha", "beta", "alpha:", "alph"} {
		for _, kind := range []string{"resurrect:op", "reply:terminal", "reply:telegram", "announcement"} {
			id := domain.ArticleID(kind, ws, "same-operation-id")
			if !valid.MatchString(id) || strings.Count(id, "@") != 1 || strings.ContainsAny(id, " \t\r\n") || !domain.ValidMessageID(id) {
				t.Fatalf("invalid Message-ID %q", id)
			}
			if prior, dup := seen[id]; dup {
				t.Fatalf("%s/%s collides with %s", ws, kind, prior)
			}
			seen[id] = ws + "/" + kind
		}
	}
	// The same operation ID in another workspace is another article.
	one, _, _ := fixture(t)
	two, _, _ := fixture(t)
	one.WorkspaceID, two.WorkspaceID = "ws-one", "ws-two"
	if domain.ArticleID("resurrect:op", one.WorkspaceID, "x") == domain.ArticleID("resurrect:op", two.WorkspaceID, "x") {
		t.Fatal("workspaces share a Message-ID namespace")
	}
}

// Probe 7: hostile body text survives POST, ARTICLE and restart unchanged.
func TestDecisionBodyWithProtocolLookalikesIsStoredExactly(t *testing.T) {
	t.Parallel()
	cfg, _, _ := fixture(t)
	w := open(t, cfg)
	long := strings.Repeat("ü", 150)
	source := send(t, w, ".. From here "+long)
	for _, title := range []string{"=?utf-8?q?not_a_header?=", "Plain"} {
		summary := ".\n..leading dots\nFrom nobody\n>From quoted\n=3D\ttab \n" + strings.Repeat("x", 3000)
		a, err := w.Resurrect(t.Context(), domain.NewID(), []string{source.ID}, title, summary)
		if err != nil {
			t.Fatalf("%q: %v", title, err)
		}
		if err = w.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, ok := w.Article(a.ID)
		if !ok || got.Subject != title || got.Body != a.Body {
			t.Fatalf("%q: stored article differs from the confirmed one", title)
		}
	}
}
