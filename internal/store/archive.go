package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"spindle.local/spindle/internal/domain"
)

// The archive cache: confirmed NNTP articles and the sync cursor. NNTP stays
// authoritative; this is the local offline copy. It used to live in the JSON
// workspace cache, which was rewritten whole on every chat message and every
// archive page.
const archiveSchema = `
CREATE TABLE IF NOT EXISTS archive_articles (
 workspace_id TEXT NOT NULL,
 message_id TEXT NOT NULL,
 seq INTEGER NOT NULL,
 article BLOB NOT NULL,
 PRIMARY KEY (workspace_id, message_id)
);
CREATE INDEX IF NOT EXISTS archive_articles_seq ON archive_articles(workspace_id, seq);
CREATE TABLE IF NOT EXISTS archive_sync (
 workspace_id TEXT PRIMARY KEY,
 sync BLOB NOT NULL
);`

// LoadArchive returns the cached articles in the order they were first stored
// and the raw sync cursor. found is false when this workspace has never saved
// an archive here (a new workspace, or one still in the old JSON cache).
func (s *Store) LoadArchive(ctx context.Context, workspace string) (articles []domain.Article, sync []byte, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT sync FROM archive_sync WHERE workspace_id=?`, workspace).Scan(&sync)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT article FROM archive_articles WHERE workspace_id=? ORDER BY seq`, workspace)
	if err != nil {
		return nil, nil, false, err
	}
	defer rows.Close()
	articles = []domain.Article{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, nil, false, err
		}
		var a domain.Article
		if err = json.Unmarshal(raw, &a); err != nil {
			return nil, nil, false, err
		}
		articles = append(articles, a)
	}
	return articles, sync, true, rows.Err()
}

// SaveArchive stores new or changed articles and the sync cursor in one
// transaction, so a page and its cursor are published together. A changed
// article keeps its original position. sync nil leaves the cursor as it is.
func (s *Store) SaveArchive(ctx context.Context, workspace string, articles []domain.Article, sync []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var seq int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM archive_articles WHERE workspace_id=?`, workspace).Scan(&seq); err != nil {
		return err
	}
	for _, a := range articles {
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		seq++
		if _, err = tx.ExecContext(ctx, `INSERT INTO archive_articles(workspace_id,message_id,seq,article) VALUES(?,?,?,?)
ON CONFLICT(workspace_id,message_id) DO UPDATE SET article=excluded.article`, workspace, a.ID, seq, raw); err != nil {
			return err
		}
	}
	if sync != nil {
		if _, err = tx.ExecContext(ctx, `INSERT INTO archive_sync(workspace_id,sync) VALUES(?,?)
ON CONFLICT(workspace_id) DO UPDATE SET sync=excluded.sync`, workspace, sync); err != nil {
			return err
		}
	} else if _, err = tx.ExecContext(ctx, `INSERT INTO archive_sync(workspace_id,sync) VALUES(?, '{}') ON CONFLICT DO NOTHING`, workspace); err != nil {
		return err
	}
	return tx.Commit()
}
