// Package store manages the SQLite outbox and cache for Spindle.
//
// Tables:
//   - operations: idempotency key, payload hash, intended Message-ID, state
//   - deliveries: IRC announcements queued after a successful NNTP post
//
// NNTP articles remain authoritative; this store is local delivery state.
// A corrupt or deleted store file does not hide a successfully posted article.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // register "sqlite" driver
)

// ErrConflict is returned when the same operation ID is submitted with a
// different payload hash. The existing result is not changed.
var ErrConflict = errors.New("operation ID already exists with a different payload")

// ErrNotFound is returned when a lookup finds no matching row.
var ErrNotFound = errors.New("not found")

// State values for operations.
const (
	StateQueued    = "queued"
	StatePosting   = "posting"
	StateUncertain = "uncertain" // sent but ACK not confirmed
	StateSaved     = "saved"
	StateFailed    = "failed"
)

// Operation is a durable record of a Resurrect or Reply request.
type Operation struct {
	ID          string // workspace-scoped client-generated UUID
	WorkspaceID string // stable local workspace identifier
	PayloadHash string // sha256(canonical payload bytes), hex
	MessageID   string // intended NNTP Message-ID, deterministic
	SourceIDs   string // space-joined source message IDs snapshot
	Payload     string // immutable article and delivery envelope for recovery
	State       string // queued | posting | uncertain | saved | failed
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Delivery is a queued IRC announcement for a saved article.
type Delivery struct {
	ID          int64
	OperationID string
	WorkspaceID string
	Text        string
	Origin      string
	State       string // queued | sent | failed
	CreatedAt   time.Time
}

// Store is the local SQLite outbox.
type Store struct {
	db *sql.DB
}

// Open opens or creates the SQLite database at path and runs migrations.
// Use ":memory:" for tests.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
		if err = os.Chmod(path, 0600); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("store open: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store migrate: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func migrate(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS operations (
    id           TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    payload_hash TEXT NOT NULL,
    message_id   TEXT NOT NULL,
    source_ids   TEXT NOT NULL DEFAULT '',
    state        TEXT NOT NULL DEFAULT 'queued',
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, id)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ops_message_id ON operations(message_id);

CREATE TABLE IF NOT EXISTS deliveries (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    operation_id TEXT NOT NULL,
    text         TEXT NOT NULL,
    state        TEXT NOT NULL DEFAULT 'queued',
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_deliveries_state ON deliveries(state);
CREATE TABLE IF NOT EXISTS provider_journals (
 workspace_id TEXT NOT NULL,
 provider TEXT NOT NULL,
 payload BLOB NOT NULL,
 PRIMARY KEY (workspace_id, provider)
);
CREATE TABLE IF NOT EXISTS chat_receipts (
 workspace_id TEXT NOT NULL,
 network TEXT NOT NULL,
 request_id TEXT NOT NULL,
 message BLOB NOT NULL,
 PRIMARY KEY (workspace_id, network, request_id)
);
CREATE TABLE IF NOT EXISTS source_messages (
 workspace_id TEXT NOT NULL,
 network TEXT NOT NULL,
 message_id TEXT NOT NULL,
 message BLOB NOT NULL,
 PRIMARY KEY (workspace_id, network, message_id)
);
`)
	if err != nil {
		return err
	}
	// Existing installations keep their operations and receipts. PRAGMA is used
	// instead of assuming a fresh schema on every Open.
	for _, column := range []struct{ table, name, definition string }{
		{"operations", "payload", "TEXT NOT NULL DEFAULT ''"},
		{"deliveries", "workspace_id", "TEXT NOT NULL DEFAULT ''"},
		{"deliveries", "origin", "TEXT NOT NULL DEFAULT 'archive'"},
		{"source_messages", "event_id", "TEXT NOT NULL DEFAULT ''"},
		// Unix seconds when this gateway stored the row; 0 for rows from
		// before retention existed (their message time is used instead).
		{"source_messages", "received_at", "INTEGER NOT NULL DEFAULT 0"},
	} {
		rows, err := db.Query("PRAGMA table_info(" + column.table + ")")
		if err != nil {
			return err
		}
		found := false
		for rows.Next() {
			var cid, notnull, pk int
			var name, kind string
			var defaultValue any
			if err = rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
				rows.Close()
				return err
			}
			found = found || name == column.name
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if !found {
			if _, err = db.Exec("ALTER TABLE " + column.table + " ADD COLUMN " + column.name + " " + column.definition); err != nil {
				return err
			}
		}
	}
	if _, err = db.Exec(archiveSchema); err != nil {
		return err
	}
	_, err = db.Exec(`UPDATE deliveries SET workspace_id = COALESCE(
    (SELECT workspace_id FROM operations WHERE operations.id=deliveries.operation_id LIMIT 1), '')
WHERE workspace_id=''`)
	if err != nil {
		return err
	}
	return migrateSourceIdentities(db)
}

// PayloadHash computes the canonical hash for a payload.
// inputs must be stable; call sites must not vary the order.
func PayloadHash(parts ...string) string {
	h := sha256.New()
	for i, p := range parts {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Reserve persists a new operation in the queued state before any network call.
//
// If the (workspaceID, id) key already exists:
//   - same payload hash → returns the existing operation (idempotent)
//   - different payload hash → returns the original; caller detects conflict
func (s *Store) Reserve(ctx context.Context, op Operation) (Operation, error) {
	now := time.Now().UTC().Unix()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO operations (id, workspace_id, payload_hash, message_id, source_ids, payload, state, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(workspace_id, id) DO NOTHING`,
		op.ID, op.WorkspaceID, op.PayloadHash, op.MessageID, op.SourceIDs, op.Payload, StateQueued, now, now)
	if err != nil {
		return Operation{}, fmt.Errorf("reserve insert: %w", err)
	}
	return s.Get(ctx, op.WorkspaceID, op.ID)
}

// Get fetches one operation by (workspaceID, id). Returns ErrNotFound if absent.
func (s *Store) Get(ctx context.Context, workspaceID, id string) (Operation, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, payload_hash, message_id, source_ids, payload, state, created_at, updated_at
FROM operations WHERE workspace_id=? AND id=?`, workspaceID, id)
	return scanOp(row)
}

// GetByMessageID fetches an operation by its intended NNTP Message-ID.
func (s *Store) GetByMessageID(ctx context.Context, messageID string) (Operation, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, payload_hash, message_id, source_ids, payload, state, created_at, updated_at
FROM operations WHERE message_id=?`, messageID)
	return scanOp(row)
}

// UpgradePayload fills a legacy record only after the caller has verified its
// original hash. Newly reserved records are never changed.
func (s *Store) UpgradePayload(ctx context.Context, workspaceID, id, hash, payload string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE operations SET payload=?, payload_hash=?
WHERE workspace_id=? AND id=? AND payload=''`, payload, hash, workspaceID, id)
	return err
}

func scanOp(row *sql.Row) (Operation, error) {
	var op Operation
	var createdAt, updatedAt int64
	err := row.Scan(&op.ID, &op.WorkspaceID, &op.PayloadHash, &op.MessageID,
		&op.SourceIDs, &op.Payload, &op.State, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return op, ErrNotFound
	}
	if err != nil {
		return op, err
	}
	op.CreatedAt = time.Unix(createdAt, 0).UTC()
	op.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	return op, nil
}

// Transition records progress. A confirmed operation cannot become unsaved.
func (s *Store) Transition(ctx context.Context, workspaceID, id, newState string) error {
	switch newState {
	case StateQueued, StatePosting, StateUncertain, StateSaved, StateFailed:
	default:
		return errors.New("invalid operation state")
	}
	now := time.Now().UTC().Unix()
	res, err := s.db.ExecContext(ctx, `
UPDATE operations SET state=?, updated_at=?
WHERE workspace_id=? AND id=? AND (state!='saved' OR ?='saved')`, newState, now, workspaceID, id, newState)
	if err != nil {
		return fmt.Errorf("transition: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		if _, err := s.Get(ctx, workspaceID, id); err != nil {
			return err
		}
		return errors.New("a saved operation cannot become unsaved")
	}
	return nil
}

// Pending includes posting: the process may have stopped after sending POST.
// It returns at most limit operations in queued, posting or uncertain state,
// ordered by created_at ascending, for restart recovery.
func (s *Store) Pending(ctx context.Context, workspaceID string, limit int) ([]Operation, error) {
	return s.operations(ctx, workspaceID, limit, "state IN ('queued','posting','uncertain')")
}

// Outstanding includes failures so an accepted draft never silently disappears
// from the user's recovery view when a later POST is rejected.
func (s *Store) Outstanding(ctx context.Context, workspaceID string, limit int) ([]Operation, error) {
	return s.operations(ctx, workspaceID, limit, "state!='saved'")
}

func (s *Store) operations(ctx context.Context, workspaceID string, limit int, states string) ([]Operation, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, payload_hash, message_id, source_ids, payload, state, created_at, updated_at
FROM operations
WHERE workspace_id=? AND `+states+`
ORDER BY created_at ASC, rowid ASC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ops []Operation
	for rows.Next() {
		var op Operation
		var ca, ua int64
		if err := rows.Scan(&op.ID, &op.WorkspaceID, &op.PayloadHash, &op.MessageID,
			&op.SourceIDs, &op.Payload, &op.State, &ca, &ua); err != nil {
			return nil, err
		}
		op.CreatedAt = time.Unix(ca, 0).UTC()
		op.UpdatedAt = time.Unix(ua, 0).UTC()
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

const enqueueSQL = `INSERT INTO deliveries (workspace_id, operation_id, text, origin, state, created_at)
SELECT ?, ?, ?, ?, 'queued', ?
WHERE NOT EXISTS (SELECT 1 FROM deliveries WHERE workspace_id=? AND operation_id=?)`

// EnqueueDelivery is idempotent within a workspace, including sent deliveries.
func (s *Store) EnqueueDelivery(ctx context.Context, workspaceID, operationID, text, origin string) error {
	_, err := s.db.ExecContext(ctx, enqueueSQL, workspaceID, operationID, text, origin,
		time.Now().UTC().Unix(), workspaceID, operationID)
	return err
}

// Complete atomically records confirmation and queues its announcement. A
// crash must not leave a saved article with no delivery to recover.
func (s *Store) Complete(ctx context.Context, workspaceID, operationID, text, origin string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE operations SET state='saved', updated_at=? WHERE workspace_id=? AND id=?`,
		time.Now().UTC().Unix(), workspaceID, operationID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, enqueueSQL, workspaceID, operationID, text, origin,
		time.Now().UTC().Unix(), workspaceID, operationID); err != nil {
		return err
	}
	return tx.Commit()
}

// PendingDeliveries returns at most limit queued IRC announcement rows.
func (s *Store) PendingDeliveries(ctx context.Context, workspaceID string, limit int) ([]Delivery, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, operation_id, text, origin, state, created_at
FROM deliveries WHERE workspace_id=? AND state='queued' ORDER BY id ASC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ds []Delivery
	for rows.Next() {
		var d Delivery
		var ca int64
		if err := rows.Scan(&d.ID, &d.WorkspaceID, &d.OperationID, &d.Text, &d.Origin, &d.State, &ca); err != nil {
			return nil, err
		}
		d.CreatedAt = time.Unix(ca, 0).UTC()
		ds = append(ds, d)
	}
	return ds, rows.Err()
}

// TransitionDelivery updates a delivery row's state.
func (s *Store) TransitionDelivery(ctx context.Context, id int64, state string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deliveries SET state=? WHERE id=?`, state, id)
	return err
}
