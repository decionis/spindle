package workspace

import (
	"context"
	"encoding/json"

	"spindle.local/spindle/internal/domain"
)

// The archive (articles and sync cursor) lives in SQLite. The JSON cache keeps
// only small, often-changed state: live messages, handoffs, hidden decisions
// and settings. Before this split, every chat message rewrote every article.

// saveCache writes the JSON cache without the archive.
func (w *Workspace) saveCache(next cache) error {
	next.Articles = nil
	next.Archive = ArchiveSync{}
	return domain.SaveJSON(w.config.Cache, next)
}

// saveArchiveLocked stores new or changed articles and the cursor in one
// transaction. The caller holds w.mu and updates w.data only on success.
func (w *Workspace) saveArchiveLocked(ctx context.Context, articles []domain.Article, sync ArchiveSync) error {
	if w.failArchiveWrite != nil {
		if err := w.failArchiveWrite(); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(sync)
	if err != nil {
		return err
	}
	return w.db.SaveArchive(ctx, w.config.WorkspaceID, articles, raw)
}

// loadArchive reads the archive from SQLite. A workspace that still has its
// archive in the JSON cache is migrated once: SQLite first, then the JSON
// file is rewritten without it. A crash in between repeats the migration,
// which is an idempotent upsert.
func (w *Workspace) loadArchive(ctx context.Context) error {
	articles, raw, found, err := w.db.LoadArchive(ctx, w.config.WorkspaceID)
	if err != nil {
		return err
	}
	if found {
		w.data.Articles = articles
		w.data.Archive = ArchiveSync{}
		return json.Unmarshal(raw, &w.data.Archive)
	}
	if len(w.data.Articles) == 0 && w.data.Archive == (ArchiveSync{}) {
		w.data.Articles = []domain.Article{}
		return nil
	}
	if err := w.saveArchiveLocked(ctx, w.data.Articles, w.data.Archive); err != nil {
		return err
	}
	return w.saveCache(w.data)
}
