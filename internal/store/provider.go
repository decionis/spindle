package store

import (
	"context"
	"database/sql"
	"errors"
)

// Provider journals keep the receive cursor and unprocessed updates in one
// atomic SQLite value. A provider is acknowledged only after this commit.
func (s *Store) LoadProvider(ctx context.Context, workspace, provider string) ([]byte, error) {
	var payload []byte
	err := s.db.QueryRowContext(ctx, "SELECT payload FROM provider_journals WHERE workspace_id=? AND provider=?", workspace, provider).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return payload, err
}
func (s *Store) SaveProvider(ctx context.Context, workspace, provider string, payload []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO provider_journals(workspace_id,provider,payload) VALUES(?,?,?)
 ON CONFLICT(workspace_id,provider) DO UPDATE SET payload=excluded.payload`, workspace, provider, payload)
	return err
}
