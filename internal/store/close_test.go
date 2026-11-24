package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
)

// A query whose context ends just after SQLite produced its first row must not
// leave that statement open. An unfinalized statement keeps the connection,
// and so the database file, open after Close: Windows then cannot delete the
// data folder (the flaky TempDir cleanup of outbox.db in cmd/spindle). The
// workspace cancels its background refresh on Close, so this happens there.
func TestCloseReleasesTheFileAfterQueriesWereCancelledMidway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outbox.db")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	articles := make([]domain.Article, 64)
	for i := range articles {
		articles[i] = domain.Article{ID: fmt.Sprintf("<a-%02d@test>", i), Subject: "Decision", Author: "test", Group: domain.Group, Body: "body"}
	}
	if err := s.SaveArchive(context.Background(), "ws", articles, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	// The cancel has to land between SQLite's first row and the driver's return.
	// Vary its delay across that window; stop at a deadline, not a count alone.
	deadline := time.Now().Add(5 * time.Second)
	for i := 0; i < 4000 && time.Now().Before(deadline); i++ {
		ctx, cancel := context.WithCancel(context.Background())
		go func(d time.Duration) { time.Sleep(d); cancel() }(time.Duration(i%50) * time.Microsecond)
		_, _, _, _ = s.LoadArchive(ctx, "ws")
		cancel()
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Leaving WAL needs exclusive access: it fails while any connection, even
	// a closed one kept alive by an unfinalized statement, still has the file.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=DELETE").Scan(&mode); err != nil || mode != "delete" {
		t.Fatalf("after Close another connection still holds the database: journal_mode=%q, %v", mode, err)
	}
}
