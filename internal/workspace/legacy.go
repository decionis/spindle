package workspace

import (
	"context"
	"errors"
	"slices"
	"strings"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/wire"
)

type LegacyDraft struct {
	Article domain.Article `json:"article"`
	Ticket  string         `json:"ticket_id,omitempty"`
}

func (w *Workspace) LegacyTemplate(ctx context.Context, id string) (LegacyDraft, error) {
	op, err := w.db.Get(ctx, w.config.WorkspaceID, id)
	if err != nil {
		return LegacyDraft{}, err
	}
	if op.Payload != "" {
		return LegacyDraft{}, errors.New("this operation already has a saved draft; retry it directly")
	}
	return LegacyDraft{Article: domain.Article{ID: op.MessageID, Group: domain.Group, Author: w.config.Nick, Time: op.CreatedAt, SourceIDs: strings.Fields(op.SourceIDs), Origin: "resurrected"}}, nil
}
func (w *Workspace) RecoverLegacy(ctx context.Context, id string, draft LegacyDraft) (domain.Article, error) {
	w.op.Lock()
	defer w.op.Unlock()
	defer w.updatePending()
	op, err := w.db.Get(ctx, w.config.WorkspaceID, id)
	if err != nil {
		return domain.Article{}, err
	}
	if op.Payload != "" {
		return w.executeOperation(ctx, op)
	}
	return w.restoreLegacy(ctx, op, draft.Article, draft.Ticket)
}
func (w *Workspace) restoreLegacy(ctx context.Context, op store.Operation, a domain.Article, ticket string) (domain.Article, error) {
	if a.ID != op.MessageID || a.Author != w.config.Nick {
		return domain.Article{}, ErrConflict
	}
	if err := wire.ValidateArticle(a); err != nil {
		return domain.Article{}, err
	}
	if !slices.Equal(a.SourceIDs, strings.Fields(op.SourceIDs)) {
		return domain.Article{}, ErrConflict
	}
	var originalHash, newHash, announcement string
	origin := "archive"
	if len(a.References) == 0 {
		if a.Origin != "resurrected" {
			return domain.Article{}, ErrConflict
		}
		originalHash = store.PayloadHash(a.ID, strings.Join(a.SourceIDs, "\x00"), a.Subject, a.Body)
		ids := append([]string(nil), a.SourceIDs...)
		slices.Sort(ids)
		summary, _, found := strings.Cut(a.Body, "\n\n--- Context from ")
		if !found {
			return domain.Article{}, errors.New("original decision context is required")
		}
		newHash = store.PayloadHash(a.ID, strings.Join(ids, "\x00"), a.Subject, strings.TrimSpace(summary))
		announcement = "Saved decision: " + a.Subject
	} else {
		if len(a.References) != 1 || domain.ArticleID("reply:"+a.Origin, w.config.WorkspaceID, op.ID) != a.ID {
			return domain.Article{}, ErrConflict
		}
		if a.Origin != "terminal" {
			if ticket == "" || !w.validTicket(ticket) {
				return domain.Article{}, errors.New("a live original handoff is required to recover this provider reply")
			}
			scope, err := w.PhoneState(ticket)
			if err != nil || scope.Thread.Root.ID != a.References[0] {
				return domain.Article{}, ErrConflict
			}
		}
		originalHash = store.PayloadHash(a.ID, a.References[0], a.Body)
		newHash = originalHash
		origin = a.Origin
		announcement = "[" + origin + "] " + strings.ReplaceAll(a.Body, "\n", " / ") + " · " + strings.TrimPrefix(a.Subject, "Re: ")
	}
	if originalHash != op.PayloadHash {
		return domain.Article{}, ErrConflict
	}
	return w.reserveArticle(ctx, op.ID, newHash, op, pendingArticle{Article: a, Announcement: announcement, Origin: origin, TicketID: ticket})
}
