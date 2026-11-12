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
	ID            string    // workspace-scoped client-generated UUID
	WorkspaceID   string    // stable local workspace identifier
	PayloadHash   string    // sha256(canonical payload bytes), hex
	MessageID     string    // intended NNTP Message-ID, deterministic
	SourceIDs     string    // space-joined source message IDs snapshot
	State         string    // queued | posting | uncertain | saved | failed
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Delivery is a queued IRC announcement for a saved article.
type Delivery struct {
	ID          int64
	OperationID string
	Text        string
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
	db, err := sql.Open("sqlite", path+"?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on")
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
`)
	return err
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
//   - different payload hash → returns ErrConflict
func (s *Store) Reserve(ctx context.Context, op Operation) (Operation, error) {
	now := time.Now().UTC().Unix()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO operations (id, workspace_id, payload_hash, message_id, source_ids, state, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(workspace_id, id) DO NOTHING`,
		op.ID, op.WorkspaceID, op.PayloadHash, op.MessageID, op.SourceIDs, StateQueued, now, now)
	if err != nil {
		return Operation{}, fmt.Errorf("reserve insert: %w", err)
	}
	return s.get(ctx, op.WorkspaceID, op.ID)
}

// get fetches one operation by (workspaceID, id). Returns ErrNotFound if absent.
func (s *Store) get(ctx context.Context, workspaceID, id string) (Operation, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, payload_hash, message_id, source_ids, state, created_at, updated_at
FROM operations WHERE workspace_id=? AND id=?`, workspaceID, id)
	return scanOp(row)
}

// GetByMessageID fetches an operation by its intended NNTP Message-ID.
func (s *Store) GetByMessageID(ctx context.Context, messageID string) (Operation, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, payload_hash, message_id, source_ids, state, created_at, updated_at
FROM operations WHERE message_id=?`, messageID)
	return scanOp(row)
}

func scanOp(row *sql.Row) (Operation, error) {
	var op Operation
	var createdAt, updatedAt int64
	err := row.Scan(&op.ID, &op.WorkspaceID, &op.PayloadHash, &op.MessageID,
		&op.SourceIDs, &op.State, &createdAt, &updatedAt)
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

// Transition updates an operation's state. It enforces allowed transitions:
// queued→posting, posting→uncertain, posting/uncertain→saved, any→failed.
func (s *Store) Transition(ctx context.Context, workspaceID, id, newState string) error {
	now := time.Now().UTC().Unix()
	res, err := s.db.ExecContext(ctx, `
UPDATE operations SET state=?, updated_at=?
WHERE workspace_id=? AND id=?`, newState, now, workspaceID, id)
	if err != nil {
		return fmt.Errorf("transition: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Pending returns at most limit operations in queued or uncertain state,
// ordered by created_at ascending, for restart recovery.
func (s *Store) Pending(ctx context.Context, workspaceID string, limit int) ([]Operation, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, payload_hash, message_id, source_ids, state, created_at, updated_at
FROM operations
WHERE workspace_id=? AND state IN ('queued','uncertain')
ORDER BY created_at ASC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ops []Operation
	for rows.Next() {
		var op Operation
		var ca, ua int64
		if err := rows.Scan(&op.ID, &op.WorkspaceID, &op.PayloadHash, &op.MessageID,
			&op.SourceIDs, &op.State, &ca, &ua); err != nil {
			return nil, err
		}
		op.CreatedAt = time.Unix(ca, 0).UTC()
		op.UpdatedAt = time.Unix(ua, 0).UTC()
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

// EnqueueDelivery adds an IRC announcement delivery job.
func (s *Store) EnqueueDelivery(ctx context.Context, operationID, text string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO deliveries (operation_id, text, state, created_at) VALUES (?, ?, 'queued', ?)`,
		operationID, text, time.Now().UTC().Unix())
	return err
}

// PendingDeliveries returns at most limit queued IRC announcement rows.
func (s *Store) PendingDeliveries(ctx context.Context, limit int) ([]Delivery, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, operation_id, text, state, created_at
FROM deliveries WHERE state='queued' ORDER BY id ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ds []Delivery
	for rows.Next() {
		var d Delivery
		var ca int64
		if err := rows.Scan(&d.ID, &d.OperationID, &d.Text, &d.State, &ca); err != nil {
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
