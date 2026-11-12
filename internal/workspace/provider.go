package workspace

import (
	"context"
	"errors"

	"spindle.local/spindle/internal/domain"
)

func (w *Workspace) LoadProvider(ctx context.Context, provider string) ([]byte, error) {
	return w.db.LoadProvider(ctx, w.config.WorkspaceID, provider)
}
func (w *Workspace) SaveProvider(ctx context.Context, provider string, payload []byte) error {
	return w.db.SaveProvider(ctx, w.config.WorkspaceID, provider, payload)
}
func (w *Workspace) ProviderThread(ticket string) (domain.Thread, error) {
	state, err := w.PhoneState(ticket)
	return state.Thread, err
}
func (w *Workspace) TelegramReply(ctx context.Context, ticket, text, requestID string) error {
	_, err := w.phoneReply(ctx, ticket, text, requestID, "telegram")
	var queued *QueuedError
	if errors.As(err, &queued) {
		return nil
	} // The NNTP operation is already durable.
	return err
}
