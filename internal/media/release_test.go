package media

import (
	"context"
	"errors"
	"testing"
)

// A finished job must have freed its worker by the time its caller sees the
// result, so the caller's next job never gets ErrBusy from its own last one.
func TestFinishedJobFreesItsWorkerBeforeReturning(t *testing.T) {
	s, _ := Open("", "test")
	hold := make(chan struct{})
	started := make(chan struct{})
	defer close(hold)
	go func() {
		_, _ = s.job(context.Background(), func(context.Context) (asset, error) { close(started); <-hold; return asset{}, nil })
	}()
	<-started // one of the two workers is now taken for the whole test
	for i := range 2000 {
		if _, err := s.job(context.Background(), func(context.Context) (asset, error) { return asset{}, nil }); errors.Is(err, ErrBusy) {
			t.Fatalf("job %d got ErrBusy from the previous, finished job", i)
		}
	}
}
