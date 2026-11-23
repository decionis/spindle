//go:build windows

package main

import (
	"context"
	"time"

	"spindle.local/spindle/internal/termshare/record"
)

// resizePollInterval is how often the console size is checked.
const resizePollInterval = 250 * time.Millisecond

// watchResize sends the console's size each time the window changes.
func watchResize(ctx context.Context, t terminal) <-chan record.Size {
	return pollResize(ctx, t, resizePollInterval)
}
