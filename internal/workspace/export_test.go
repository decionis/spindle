package workspace

import (
	"context"
	"time"

	"spindle.local/spindle/internal/domain"
)

// Test-only hooks; this file is compiled only for tests.

// ApplyRetentionAt runs the retention purge as if the clock read now.
func (w *Workspace) ApplyRetentionAt(ctx context.Context, now time.Time) (int, error) {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	w.lastRetention = time.Time{}
	w.mu.Unlock()
	return w.applyRetention(ctx, now)
}

// SourcesForTest reads source messages straight from the journal.
func (w *Workspace) SourcesForTest(ctx context.Context, ids []string) ([]domain.Message, error) {
	return w.db.SourceMessages(ctx, w.config.WorkspaceID, receiptNetwork(w.config), ids)
}
