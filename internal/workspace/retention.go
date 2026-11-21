package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"spindle.local/spindle/internal/domain"
)

// MaxSourceRetentionDays bounds the setting; 0 means keep forever.
const MaxSourceRetentionDays = 3650

// retentionInterval limits how often the purge runs from the refresh loop.
const retentionInterval = time.Hour

// Retention is what the workspace keeps locally, for the settings panel.
type Retention struct {
	SourceRetentionDays int `json:"source_retention_days"`
	JournalMessages     int `json:"journal_messages"`
	Hidden              int `json:"hidden_decisions"`
}

// ForgetResult says what was removed here and what remains elsewhere (D14).
type ForgetResult struct {
	ID                  string `json:"id"`
	RemovedReplies      int    `json:"removed_replies"`
	RemovedAttachments  int    `json:"removed_attachments"`
	EndedHandoffs       int    `json:"ended_handoffs"`
	RemainsOnNNTP       bool   `json:"remains_on_nntp"`
	RemainsWithHandoffs bool   `json:"remains_with_handoffs"`
	Notice              string `json:"notice"`
}

var ErrNotFound = errors.New("decision not found")

func (w *Workspace) hiddenLocked(id string) bool {
	return slices.Contains(w.data.Hidden, id)
}

// visibleArticlesLocked drops hidden decisions and every reply to them.
// Recording envelopes whose local bytes are gone are marked Unavailable on
// the copies returned here (S11); the stored articles are not edited.
func (w *Workspace) visibleArticlesLocked() []domain.Article {
	visible := make([]domain.Article, 0, len(w.data.Articles))
	for _, a := range w.data.Articles {
		if w.hiddenLocked(a.ID) || (len(a.References) > 0 && w.hiddenLocked(a.References[0])) {
			continue
		}
		visible = append(visible, w.markRecordings(a))
	}
	return visible
}

func (w *Workspace) markRecordings(a domain.Article) domain.Article {
	var copied bool
	for i, ref := range a.Attachments {
		if !ref.IsRecording() || w.media.Exists(ref.AssetID) {
			continue
		}
		if !copied {
			a.Attachments = slices.Clone(a.Attachments)
			copied = true
		}
		ref.Unavailable = true
		a.Attachments[i] = ref
	}
	return a
}

// Forget removes a decision thread from this workspace: it disappears from
// every view and export, its local attachment bytes are deleted, and its
// handoffs end. The NNTP articles are not touched, and copies already sent to
// a phone or Telegram chat stay there. Restore brings the text back; deleted
// attachment bytes cannot be restored.
func (w *Workspace) Forget(ctx context.Context, rootID string) (ForgetResult, error) {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hiddenLocked(rootID) {
		return ForgetResult{}, ErrNotFound
	}
	var thread []domain.Article
	for _, a := range w.data.Articles {
		if a.ID == rootID && len(a.References) == 0 {
			thread = append(thread, a)
		}
	}
	if len(thread) == 0 {
		return ForgetResult{}, ErrNotFound
	}
	for _, a := range w.data.Articles {
		if len(a.References) > 0 && a.References[0] == rootID {
			thread = append(thread, a)
		}
	}
	result := ForgetResult{ID: rootID, RemovedReplies: len(thread) - 1, RemainsOnNNTP: true}
	next := w.data
	next.Hidden = append(slices.Clone(w.data.Hidden), rootID)
	next.Handoffs = slices.Clone(w.data.Handoffs)
	for i, h := range next.Handoffs {
		if h.ThreadID != rootID {
			continue
		}
		result.RemainsWithHandoffs = true
		if h.Status != "revoked" {
			next.Handoffs[i].Status = "revoked"
			result.EndedHandoffs++
		}
	}
	// Persist the hidden list first. If deleting bytes fails afterwards, the
	// decision is still gone from view and the error is reported.
	if err := w.saveCache(next); err != nil {
		return ForgetResult{}, err
	}
	w.data = next
	var deleteErr error
	for _, a := range thread {
		for _, ref := range a.Attachments {
			if err := w.media.Delete(ref.AssetID); err != nil {
				deleteErr = errors.Join(deleteErr, err)
				continue
			}
			result.RemovedAttachments++
		}
	}
	result.Notice = "Removed from this workspace. The NNTP server still has the decision and its replies; ask the server's operator to cancel them if they must go."
	if result.RemainsWithHandoffs {
		result.Notice += " Copies already sent to a phone or Telegram chat stay there."
	}
	w.notifyLocked()
	if deleteErr != nil {
		return result, fmt.Errorf("decision removed, but some attachment files could not be deleted: %w", deleteErr)
	}
	return result, nil
}

// Restore shows a forgotten decision again. Its attachment bytes stay deleted.
func (w *Workspace) Restore(rootID string) error {
	w.op.Lock()
	defer w.op.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.Index(w.data.Hidden, rootID)
	if i < 0 {
		return ErrNotFound
	}
	next := w.data
	next.Hidden = slices.Delete(slices.Clone(w.data.Hidden), i, i+1)
	if err := w.saveCache(next); err != nil {
		return err
	}
	w.data = next
	w.notifyLocked()
	return nil
}

// HiddenDecisions lists forgotten decisions with their subjects, for undo.
func (w *Workspace) HiddenDecisions() []domain.Article {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []domain.Article
	for _, id := range w.data.Hidden {
		for _, a := range w.data.Articles {
			if a.ID == id {
				out = append(out, domain.Article{ID: a.ID, Subject: a.Subject, Time: a.Time})
			}
		}
	}
	return out
}

// SetSourceRetention stores the setting and applies it immediately.
func (w *Workspace) SetSourceRetention(ctx context.Context, days int) (Retention, error) {
	if days < 0 || days > MaxSourceRetentionDays {
		return Retention{}, fmt.Errorf("retention must be 0 (keep forever) to %d days", MaxSourceRetentionDays)
	}
	w.op.Lock()
	w.mu.Lock()
	next := w.data
	next.SourceRetentionDays = days
	err := w.saveCache(next)
	if err == nil {
		w.data = next
		w.lastRetention = time.Time{}
	}
	w.mu.Unlock()
	if err == nil {
		_, err = w.applyRetention(ctx, time.Now())
	}
	w.op.Unlock()
	if err != nil {
		return Retention{}, err
	}
	return w.Retention(ctx)
}

// Retention reports the setting and what is currently kept.
func (w *Workspace) Retention(ctx context.Context) (Retention, error) {
	n, err := w.db.CountSources(ctx, w.config.WorkspaceID)
	if err != nil {
		return Retention{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return Retention{SourceRetentionDays: w.data.SourceRetentionDays, JournalMessages: n, Hidden: len(w.data.Hidden)}, nil
}

// applyRetention purges received messages older than the setting, except any
// that a decision or an operation uses. It also trims the live window the same
// way. The caller holds w.op. It returns how many journal rows were removed.
func (w *Workspace) applyRetention(ctx context.Context, now time.Time) (int, error) {
	w.mu.Lock()
	days := w.data.SourceRetentionDays
	due := days > 0 && now.Sub(w.lastRetention) >= retentionInterval
	keep := map[string]bool{}
	for _, a := range w.data.Articles {
		for _, id := range a.SourceIDs {
			keep[id] = true
		}
	}
	w.mu.Unlock()
	if !due {
		return 0, nil
	}
	ops, err := w.db.OperationSourceIDs(ctx, w.config.WorkspaceID)
	if err != nil {
		return 0, err
	}
	for id := range ops {
		keep[id] = true
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	removed, err := w.db.PurgeSources(ctx, w.config.WorkspaceID, cutoff, keep)
	if err != nil {
		return 0, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastRetention = now
	kept := w.data.Messages[:0:0]
	for _, m := range w.data.Messages {
		if keep[m.ID] || !m.Time.Before(cutoff) {
			kept = append(kept, m)
		}
	}
	if len(kept) != len(w.data.Messages) {
		next := w.data
		next.Messages = kept
		if err := w.saveCache(next); err != nil {
			return removed, err
		}
		w.data = next
		w.notifyLocked()
	}
	return removed, nil
}
