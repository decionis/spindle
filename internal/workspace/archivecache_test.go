package workspace_test

import (
	"context"
	"errors"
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

// Moved from integration_tests when the archive moved to SQLite: a failed
// page write must not advance the cursor, and the page must arrive later.
func TestArchiveCursorDoesNotAdvanceWhenCacheWriteFails(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a := domain.Article{ID: "<cursor-test@test>", Subject: "Do not lose the page", Author: "test", Group: domain.Group, Time: time.Now().UTC().Truncate(time.Second), Body: "Commit the page and cursor together.", Origin: "nntp"}
	if err := (wire.NNTP{Endpoint: news.Endpoint()}).Post(ctx, a); err != nil {
		t.Fatal(err)
	}
	before := w.Snapshot().Archive.Cursor
	w.FailArchiveWrites(errors.New("disk full"))
	if err := w.Refresh(ctx); err == nil {
		t.Fatal("cache failure hidden")
	}
	if w.Snapshot().Archive.Cursor != before {
		t.Fatal("cursor advanced without cache")
	}
	if _, ok := w.Article(a.ID); ok {
		t.Fatal("article shown although it was not stored")
	}
	w.FailArchiveWrites(nil)
	if err := w.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.Article(a.ID); !ok {
		t.Fatal("failed page was lost")
	}
}

// An archive that is still in an old JSON cache moves to SQLite on open, and
// the JSON file stops carrying it.
func TestLegacyJSONArchiveMigratesOnce(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "ws.json")
	legacy := map[string]any{
		"archive_sync": map[string]any{"cursor": 7, "high": 7, "count": 1, "more": false, "source": "nntp://127.0.0.1:1"},
		"messages":     []any{},
		"handoffs":     []any{},
		"articles":     []domain.Article{{ID: "<legacy@test>", Subject: "From the old cache", Author: "test", Group: domain.Group, Time: time.Now().UTC().Truncate(time.Second), Body: "Kept.", Origin: "nntp"}},
	}
	if err := domain.SaveJSON(cachePath, legacy); err != nil {
		t.Fatal(err)
	}
	// Unreachable endpoints: the test is about local storage only.
	cfg := workspace.Config{WorkspaceID: "legacy-ws", IRC: "irc://127.0.0.1:1", NNTP: "nntp://127.0.0.1:1", Nick: "tester", Cache: cachePath, Store: filepath.Join(dir, "outbox.db")}
	for round := range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		w, err := workspace.Open(ctx, cfg)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := w.Article("<legacy@test>"); !ok || w.Snapshot().Archive.Cursor != 7 {
			t.Fatalf("round %d: legacy archive not loaded", round)
		}
		w.Close()
		raw, err := os.ReadFile(cachePath)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "From the old cache") {
			t.Fatalf("round %d: JSON cache still carries the archive", round)
		}
	}
}
