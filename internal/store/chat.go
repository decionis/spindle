package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"spindle.local/spindle/internal/domain"
)

func (s *Store) ChatReceipt(ctx context.Context, workspace, network, request string) (domain.Message, error) {
	var message domain.Message
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT message FROM chat_receipts WHERE workspace_id=? AND network=? AND request_id=?", workspace, network, request).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return message, ErrNotFound
	}
	if err != nil {
		return message, err
	}
	err = json.Unmarshal(raw, &message)
	return message.WithIdentity(network), err
}

// RecordMessage commits source context and an own-message retry receipt together.
// The live window may evict it later; source selection and retries still work.
func (s *Store) RecordMessage(ctx context.Context, workspace, network string, m domain.Message, own bool) error {
	m = m.WithIdentity(network)
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO source_messages(workspace_id,network,message_id,event_id,message,received_at) VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING`, workspace, network, m.ID, m.EventID, raw, time.Now().Unix()); err != nil {
		return err
	}
	var oldRaw []byte
	if err = tx.QueryRowContext(ctx, "SELECT message FROM source_messages WHERE workspace_id=? AND network=? AND message_id=?", workspace, network, m.ID).Scan(&oldRaw); err != nil {
		return err
	}
	var old domain.Message
	if err = json.Unmarshal(oldRaw, &old); err != nil {
		return err
	}
	if old.Author != m.Author || old.Text != m.Text || (old.ActorID != "" && m.ActorID != "" && old.ActorID != m.ActorID) {
		return ErrConflict
	}
	if old.ActorID == "" && m.ActorID != "" {
		old.ActorID = m.ActorID
		updated, err := json.Marshal(old.WithIdentity(network))
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE source_messages SET message=? WHERE workspace_id=? AND network=? AND message_id=?`, updated, workspace, network, m.ID); err != nil {
			return err
		}
	}
	if own && domain.ValidRequestID(m.RequestID) {
		if _, err = tx.ExecContext(ctx, `INSERT INTO chat_receipts(workspace_id,network,request_id,message) VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, workspace, network, m.RequestID, raw); err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, "SELECT message FROM chat_receipts WHERE workspace_id=? AND network=? AND request_id=?", workspace, network, m.RequestID).Scan(&oldRaw); err != nil {
			return err
		}
		if err = json.Unmarshal(oldRaw, &old); err != nil {
			return err
		}
		if old.Text != m.Text {
			return ErrConflict
		}
	}
	return tx.Commit()
}
func (s *Store) SourceMessages(ctx context.Context, workspace, network string, ids []string) ([]domain.Message, error) {
	return s.sourceMessages(ctx, workspace, network, ids, false)
}

func (s *Store) SourceEvents(ctx context.Context, workspace string, ids []string) ([]domain.Message, error) {
	return s.sourceMessages(ctx, workspace, "", ids, true)
}

func (s *Store) sourceMessages(ctx context.Context, workspace, network string, ids []string, events bool) ([]domain.Message, error) {
	if len(ids) == 0 || len(ids) > 12 {
		return nil, errors.New("source selection must contain 1–12 messages")
	}
	args := []any{workspace}
	query := `SELECT message FROM source_messages WHERE workspace_id=? AND `
	if events {
		query += "event_id IN ("
	} else {
		query += "network=? AND message_id IN ("
		args = append(args, network)
	}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, query+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`) ORDER BY rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Message{}
	for rows.Next() {
		var raw []byte
		var m domain.Message
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

// Upgrade in bounded batches so older receipts retain their server IDs while
// gaining an indexed, network-scoped event identity.
func migrateSourceIdentities(db *sql.DB) error {
	for {
		rows, err := db.Query(`SELECT rowid, network, message FROM source_messages WHERE event_id='' ORDER BY rowid LIMIT 256`)
		if err != nil {
			return err
		}
		type update struct {
			id    int64
			event string
			raw   []byte
		}
		var updates []update
		for rows.Next() {
			var id int64
			var network string
			var raw []byte
			if err = rows.Scan(&id, &network, &raw); err != nil {
				break
			}
			var message domain.Message
			if err = json.Unmarshal(raw, &message); err != nil {
				break
			}
			message = message.WithIdentity(network)
			raw, err = json.Marshal(message)
			if err != nil {
				break
			}
			updates = append(updates, update{id, message.EventID, raw})
		}
		rowErr := rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if rowErr != nil {
			return rowErr
		}
		if len(updates) == 0 {
			break
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		for _, u := range updates {
			if _, err = tx.Exec(`UPDATE source_messages SET event_id=?, message=? WHERE rowid=?`, u.event, u.raw, u.id); err != nil {
				break
			}
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	_, err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_source_event ON source_messages(workspace_id,event_id) WHERE event_id!=''`)
	return err
}
