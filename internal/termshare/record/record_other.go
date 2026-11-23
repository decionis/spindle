//go:build !unix && !windows

package record

import "context"

// Available reports that recording does not work on this platform.
func Available() error { return ErrUnsupported{} }

// Record is not available on this platform (S12).
func Record(ctx context.Context, cfg Config) (Result, error) {
	return Result{}, ErrUnsupported{}
}
