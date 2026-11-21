package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"spindle.local/spindle/internal/domain"
)

// OperationSourceIDs returns every source message ID any operation of this
// workspace refers to, in any state, so a queued or failed draft keeps them.
func (s *Store) OperationSourceIDs(ctx context.Context, workspace string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source_ids FROM operations WHERE workspace_id=?`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]bool{}
	for rows.Next() {
		var joined string
		if err := rows.Scan(&joined); err != nil {
			return nil, err
		}
		for _, id := range strings.Fields(joined) {
			ids[id] = true
		}
	}
	return ids, rows.Err()
}

// CountSources reports how many received messages the source journal holds.
func (s *Store) CountSources(ctx context.Context, workspace string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM source_messages WHERE workspace_id=?`, workspace).Scan(&n)
	return n, err
}

// PurgeSources deletes journal rows received before cutoff, except message IDs
// in keep. Callers pass every source a decision or a pending operation uses:
// once selected, a source belongs to that decision's provenance (D14).
// Rows from before received_at existed fall back to the message's own time.
// Own-message receipts (chat_receipts) are left alone; they are the
// deduplication ledger for retried sends.
func (s *Store) PurgeSources(ctx context.Context, workspace string, cutoff time.Time, keep map[string]bool) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT network, message_id, event_id, received_at, message FROM source_messages WHERE workspace_id=?`, workspace)
	if err != nil {
		return 0, err
	}
	type key struct{ network, id string }
	var expired []key
	for rows.Next() {
		var k key
		var event string
		var received int64
		var raw []byte
		if err = rows.Scan(&k.network, &k.id, &event, &received, &raw); err != nil {
			rows.Close()
			return 0, err
		}
		// Operations may name a source by server message ID or by event ID.
		if keep[k.id] || (event != "" && keep[event]) {
			continue
		}
		at := time.Unix(received, 0)
		if received == 0 {
			var m domain.Message
			if json.Unmarshal(raw, &m) != nil || m.Time.IsZero() {
				continue // Unknown age: keep rather than guess.
			}
			at = m.Time
		}
		if at.Before(cutoff) {
			expired = append(expired, k)
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(expired) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, k := range expired {
		if _, err = tx.ExecContext(ctx, `DELETE FROM source_messages WHERE workspace_id=? AND network=? AND message_id=?`, workspace, k.network, k.id); err != nil {
			return 0, err
		}
	}
	return len(expired), tx.Commit()
}
