package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyMigrationAndSQLiteSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE operations (id TEXT NOT NULL, workspace_id TEXT NOT NULL, payload_hash TEXT NOT NULL, message_id TEXT NOT NULL, source_ids TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'queued', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(workspace_id,id));
CREATE TABLE deliveries (id INTEGER PRIMARY KEY AUTOINCREMENT, operation_id TEXT NOT NULL, text TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'queued', created_at INTEGER NOT NULL);
INSERT INTO operations VALUES ('old-op','old-workspace','original-hash','<old@spindle.local>','opaque-id','posting',1,1);
INSERT INTO deliveries (operation_id,text,created_at) VALUES ('old-op','Saved decision: original',1);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	op, err := s.Get(t.Context(), "old-workspace", "old-op")
	if err != nil || op.PayloadHash != "original-hash" || op.Payload != "" {
		t.Fatalf("legacy operation changed: %+v %v", op, err)
	}
	pending, err := s.Pending(t.Context(), "old-workspace", 10)
	if err != nil || len(pending) != 1 || pending[0].State != StatePosting {
		t.Fatalf("interrupted posting omitted: %+v %v", pending, err)
	}
	deliveries, err := s.PendingDeliveries(t.Context(), "old-workspace", 10)
	if err != nil || len(deliveries) != 1 || deliveries[0].Text != "Saved decision: original" {
		t.Fatalf("legacy delivery lost: %+v %v", deliveries, err)
	}
	var journal string
	var timeout, foreignKeys int
	if err = s.db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if journal != "wal" || timeout != 5000 || foreignKeys != 1 {
		t.Fatalf("SQLite settings not active: journal=%s timeout=%d foreign_keys=%d", journal, timeout, foreignKeys)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private outbox permissions: %v %v", info, err)
	}
}

func TestCompletionIsAtomicAndWorkspaceScoped(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, workspace := range []string{"first", "second"} {
		_, err = s.Reserve(t.Context(), Operation{ID: "same-operation", WorkspaceID: workspace, MessageID: "<" + workspace + "@spindle.local>", PayloadHash: "hash", Payload: `{"immutable":"draft"}`})
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		if err = s.Complete(t.Context(), "first", "same-operation", "Saved decision", "archive"); err != nil {
			t.Fatal(err)
		}
	}
	deliveries, err := s.PendingDeliveries(t.Context(), "first", 10)
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("completion duplicated delivery: %+v %v", deliveries, err)
	}
	other, err := s.PendingDeliveries(t.Context(), "second", 10)
	if err != nil || len(other) != 0 {
		t.Fatal("delivery crossed workspaces")
	}
	op, err := s.Get(t.Context(), "first", "same-operation")
	if err != nil || op.State != StateSaved || op.Payload != `{"immutable":"draft"}` {
		t.Fatalf("completion lost payload/state: %+v %v", op, err)
	}
	if err = s.Transition(t.Context(), "first", "same-operation", StatePosting); err == nil {
		t.Fatal("saved operation became unsaved")
	}
	if err = s.Transition(t.Context(), "second", "same-operation", "invented"); err == nil {
		t.Fatal("invalid state accepted")
	}
	if err = s.Complete(t.Context(), "first", "missing", "must not be queued", "archive"); err == nil {
		t.Fatal("completion succeeded without operation")
	}
	if err = s.TransitionDelivery(t.Context(), deliveries[0].ID, "sent"); err != nil {
		t.Fatal(err)
	}
	if err = s.Complete(t.Context(), "first", "same-operation", "Saved decision", "archive"); err != nil {
		t.Fatal(err)
	}
	deliveries, err = s.PendingDeliveries(t.Context(), "first", 10)
	if err != nil || len(deliveries) != 0 {
		t.Fatal("completed receipt was queued again")
	}
}

func TestSchemaCheckAfterLegacyMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TABLE operations (id TEXT NOT NULL, workspace_id TEXT NOT NULL, payload_hash TEXT NOT NULL, message_id TEXT NOT NULL, source_ids TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'queued', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(workspace_id,id));
CREATE TABLE deliveries (id INTEGER PRIMARY KEY AUTOINCREMENT, operation_id TEXT NOT NULL, text TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'queued', created_at INTEGER NOT NULL);`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	report, err := s.SchemaCheck()
	if err != nil {
		t.Fatalf("schema check failed after migration: %v", err)
	}
	if report.Integrity != "ok" || report.Tables < 6 {
		t.Fatalf("unexpected report: %+v", report)
	}
	// A column the code relies on goes missing: the check must say so.
	if _, err = s.db.Exec("ALTER TABLE operations DROP COLUMN payload"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SchemaCheck(); err == nil {
		t.Fatal("missing column not reported")
	}
}
