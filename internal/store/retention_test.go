package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

func TestPurgeSourcesUsesMessageTimeForLegacyRowsAndKeepsUsedIDs(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	old := time.Now().Add(-72 * time.Hour)
	for _, m := range []domain.Message{
		{ID: "legacy-old", EventID: "ev-legacy-old", Author: "a", Text: "old", Time: old},
		{ID: "legacy-used", EventID: "ev-used", Author: "a", Text: "old but selected", Time: old},
		{ID: "legacy-new", Author: "a", Text: "new", Time: time.Now()},
		{ID: "no-time", Author: "a", Text: "unknown age"},
	} {
		if err := s.RecordMessage(ctx, "ws", "net", m, false); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate rows written before received_at existed.
	if _, err := s.db.Exec(`UPDATE source_messages SET received_at=0`); err != nil {
		t.Fatal(err)
	}
	// RecordMessage namespaces the event ID; keep the row by its stored form.
	var usedEvent string
	if err := s.db.QueryRow(`SELECT event_id FROM source_messages WHERE message_id='legacy-used'`).Scan(&usedEvent); err != nil || usedEvent == "" {
		t.Fatal("no stored event id", err)
	}
	removed, err := s.PurgeSources(ctx, "ws", time.Now().Add(-24*time.Hour), map[string]bool{usedEvent: true})
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed %d rows, want only legacy-old", removed)
	}
	left, err := s.SourceMessages(ctx, "ws", "net", []string{"legacy-used", "legacy-new", "no-time"})
	if err != nil || len(left) != 3 {
		t.Fatalf("kept rows = %d, %v", len(left), err)
	}
	if n, _ := s.CountSources(ctx, "ws"); n != 3 {
		t.Fatalf("count = %d", n)
	}
}
