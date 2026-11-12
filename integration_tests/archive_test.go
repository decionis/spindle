package integration_tests

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func TestArchiveBeyond512IncrementalRestartAndMissingRootReconciliation(t *testing.T) {
	dir := t.TempDir()
	at := time.Now().UTC().Truncate(time.Second)
	articles := make([]domain.Article, 1025)
	for i := range articles {
		articles[i] = domain.Article{ID: fmt.Sprintf("<archive-%04d@test>", i), Subject: fmt.Sprintf("Archive decision %04d", i), Author: "test", Group: domain.Group, Time: at, Body: "A retained archive decision.", Origin: "nntp"}
	}
	orphan := domain.Article{ID: "<orphan-reply@test>", References: []string{"<late-root@test>"}, Subject: "Re: Late root", Author: "test", Group: domain.Group, Time: at, Body: "Keep this reply visible until the root arrives.", Origin: "nntp"}
	articles = append(articles, orphan)
	newsPath := filepath.Join(dir, "news.json")
	if err := domain.SaveJSON(newsPath, articles); err != nil {
		t.Fatal(err)
	}
	news, err := lab.StartNews(newsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer news.Close()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	defer irc.Close()
	cfg := workspace.Config{WorkspaceID: "large-archive", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "reader", Cache: filepath.Join(dir, "cache.json"), Store: filepath.Join(dir, "outbox.db")}
	w, err := workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { w.Close() }()
	first := w.Snapshot()
	if len(first.Threads) != wire.ArchivePageSize || !first.Archive.More {
		t.Fatal("startup did not bound the archive page")
	}
	for w.Snapshot().Archive.More {
		if err := w.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := w.Snapshot()
	if snapshot.Archive.Cursor != 1026 || len(snapshot.Threads) != 1026 {
		t.Fatal("large archive truncated", snapshot.Archive, len(snapshot.Threads))
	}
	missing := 0
	for _, thread := range snapshot.Threads {
		if thread.MissingRoot {
			missing++
			if thread.Root.ID != "<late-root@test>" || len(thread.Replies) != 1 {
				t.Fatal("orphan reply target lost")
			}
		}
	}
	if missing != 1 {
		t.Fatal("missing root not represented")
	}
	client := wire.NNTP{Endpoint: news.Endpoint()}
	commands := []string{}
	client.Trace = func(protocol, direction, detail string) {
		if direction == "out" {
			commands = append(commands, detail)
		}
	}
	page, err := client.ArticlesSince(t.Context(), snapshot.Archive.Cursor, 64)
	if err != nil || len(page.Articles) != 0 || page.More {
		t.Fatal("unchanged archive scan failed", err)
	}
	for _, command := range commands {
		if strings.HasPrefix(command, "ARTICLE") || strings.HasPrefix(command, "OVER") {
			t.Fatal("unchanged bodies reread", commands)
		}
	}
	w.Close()
	w, err = workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if w.Snapshot().Archive.Cursor != 1026 || len(w.Snapshot().Threads) != 1026 {
		t.Fatal("archive cursor or cache lost on restart")
	}
	root := domain.Article{ID: "<late-root@test>", Subject: "The original arrived", Author: "test", Group: domain.Group, Time: at.Add(time.Hour), Body: "The original decision, now available.", Origin: "nntp"}
	if err := client.Post(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if err := w.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w.Snapshot().Archive.Cursor != 1027 {
		t.Fatal("incremental cursor not advanced")
	}
	for _, thread := range w.Snapshot().Threads {
		if thread.Root.ID == root.ID && (thread.MissingRoot || len(thread.Replies) != 1 || thread.Root.Subject != root.Subject) {
			t.Fatal("root did not reconcile")
		}
	}
	base := api(t, w)
	after := ""
	seen := map[string]bool{}
	for {
		var page workspace.ThreadPage
		request(t, base, "/api/archive?limit=100&after="+url.QueryEscape(after), nil, 200, &page)
		if len(page.Threads) > 100 || page.Total != 1026 {
			t.Fatal("API page unbounded or wrong total")
		}
		for _, thread := range page.Threads {
			if seen[thread.Root.ID] {
				t.Fatal("duplicate cursor row")
			}
			seen[thread.Root.ID] = true
		}
		if !page.More {
			break
		}
		after = page.Next
	}
	if len(seen) != 1026 {
		t.Fatal("API pages lost threads")
	}
	var search workspace.ThreadPage
	request(t, base, "/api/archive?query=Keep%20this%20reply", nil, 200, &search)
	if len(search.Threads) != 1 || search.Threads[0].Root.ID != root.ID {
		t.Fatal("search did not include replies")
	}
	request(t, base, "/api/archive?limit=999999", nil, 400, nil)
}

func TestArchiveCursorDoesNotAdvanceWhenCacheWriteFails(t *testing.T) {
	cfg, _, news := fixture(t)
	w := open(t, cfg)
	a := domain.Article{ID: "<cursor-test@test>", Subject: "Do not lose the page", Author: "test", Group: domain.Group, Time: time.Now().UTC().Truncate(time.Second), Body: "Commit the page and cursor together.", Origin: "nntp"}
	if err := (wire.NNTP{Endpoint: news.Endpoint()}).Post(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	before := w.Snapshot().Archive.Cursor
	if err := os.Rename(cfg.Cache, cfg.Cache+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfg.Cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := w.Refresh(t.Context()); err == nil {
		t.Fatal("cache failure hidden")
	}
	if w.Snapshot().Archive.Cursor != before {
		t.Fatal("cursor advanced without cache")
	}
	if err := os.Remove(cfg.Cache); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(cfg.Cache+".saved", cfg.Cache); err != nil {
		t.Fatal(err)
	}
	if err := w.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.Article(a.ID); !ok {
		t.Fatal("failed page was lost")
	}
}
