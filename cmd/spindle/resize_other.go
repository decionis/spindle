//go:build !unix && !windows

package main

import (
	"context"

	"spindle.local/spindle/internal/termshare/record"
)

// There is no recording on this platform, so there is no window to watch.
var watchResize func(context.Context, terminal) <-chan record.Size
