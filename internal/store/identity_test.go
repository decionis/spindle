package store_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
)

func TestNetworkScopedSourcesAndLegacyMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE source_messages (workspace_id TEXT NOT NULL, network TEXT NOT NULL, message_id TEXT NOT NULL, message BLOB NOT NULL, PRIMARY KEY(workspace_id,network,message_id))`)
	if err != nil {
		t.Fatal(err)
	}
	for _, network := range []string{"east", "west"} {
		m := domain.Message{ID: "Opaque+/ID=", Author: "mira", Channel: domain.Channel, Text: "Context on " + network, Time: time.Now()}
		raw, _ := json.Marshal(m)
		if _, err = db.Exec(`INSERT INTO source_messages VALUES(?,?,?,?)`, "team", network, m.ID, raw); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	for range 2 { // Migration and reopen must both retain the exact raw IDs.
		s, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{domain.SourceEventID("east", "Opaque+/ID="), domain.SourceEventID("west", "Opaque+/ID=")}
		messages, err := s.SourceEvents(t.Context(), "team", ids)
		if err != nil || len(messages) != 2 || messages[0].ID != messages[1].ID || messages[0].EventID == messages[1].EventID {
			t.Fatalf("migration lost identity: %+v %v", messages, err)
		}
		other, err := s.SourceEvents(t.Context(), "another-team", ids)
		if err != nil || len(other) != 0 {
			t.Fatal("source crossed workspaces")
		}
		legacy, err := s.SourceMessages(t.Context(), "team", "west", []string{"Opaque+/ID="})
		if err != nil || len(legacy) != 1 || legacy[0].NetworkID != "west" {
			t.Fatal("legacy lookup changed scope")
		}
		_ = s.Close()
	}
}

func TestAuthenticatedSourceCannotBeReassigned(t *testing.T) {
	s := openMem(t)
	m := domain.Message{ID: "receipt", Author: "mira", Text: "Keep this source", Channel: domain.Channel, Time: time.Now()}
	if err := s.RecordMessage(t.Context(), "team", "network", m, false); err != nil {
		t.Fatal(err)
	}
	m.ActorID = domain.IRCActorID("network", "account-one")
	if err := s.RecordMessage(t.Context(), "team", "network", m, false); err != nil {
		t.Fatal(err)
	}
	got, err := s.SourceEvents(t.Context(), "team", []string{domain.SourceEventID("network", m.ID)})
	if err != nil || got[0].ActorID != m.ActorID {
		t.Fatal("authenticated account was not retained")
	}
	m.ActorID = domain.IRCActorID("network", "account-two")
	if err := s.RecordMessage(t.Context(), "team", "network", m, false); !errors.Is(err, store.ErrConflict) {
		t.Fatal("source reassigned to a different actor", err)
	}
}
