package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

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
	return message, err
}

// RecordMessage commits source context and an own-message retry receipt together.
// The live window may evict it later; source selection and retries still work.
func (s *Store) RecordMessage(ctx context.Context, workspace, network string, m domain.Message, own bool) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO source_messages(workspace_id,network,message_id,message) VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, workspace, network, m.ID, raw); err != nil {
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
	if old.Author != m.Author || old.Text != m.Text {
		return ErrConflict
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
	if len(ids) == 0 || len(ids) > 12 {
		return nil, errors.New("source selection must contain 1–12 messages")
	}
	args := []any{workspace, network}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT message FROM source_messages WHERE workspace_id=? AND network=? AND message_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`) ORDER BY rowid`, args...)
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
