package lab

import (
	"context"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/wire"
)

// Seed uses real registered IRC clients. Names and dialogue are fictional and
// explicitly labeled as sample data in the product.
func Seed(ctx context.Context, endpoint string) error {
	mira, err := wire.ConnectIRC(ctx, endpoint, "mira", nil, nil, nil)
	if err != nil {
		return err
	}
	defer mira.Close()
	sol, err := wire.ConnectIRC(ctx, endpoint, "sol", nil, nil, nil)
	if err != nil {
		return err
	}
	defer sol.Close()
	for _, item := range []struct {
		client *wire.IRCClient
		text   string
	}{
		{mira, "The deploy worker retries a job when its acknowledgement times out. Could that deploy twice?"},
		{sol, "Yes, if we mint a new job key. Keep the original idempotency key on every retry."},
		{mira, "Agreed: three attempts, exponential backoff, and the same key. Let's make that the decision."},
		{sol, "Save the why, too. The next person on call should not need to dig through this channel."},
		{mira, "I'm heading out. Keep this thread going and I'll review the edge cases from my phone."},
	} {
		if _, err := item.client.Send(ctx, item.text, "sample", domain.NewID()); err != nil {
			return err
		}
	}
	return nil
}
