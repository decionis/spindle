//go:build !unix

package record

import "context"

// Record is not available on this platform (S12).
func Record(ctx context.Context, cfg Config) (Result, error) {
	return Result{}, ErrUnsupported{}
}
