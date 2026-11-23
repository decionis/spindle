package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/record"
)

// sizedTerm is a terminal whose size a test can change.
type sizedTerm struct {
	fakeTerm
	sm         sync.Mutex
	c, r       int
	failSizeOn bool
}

func (s *sizedTerm) Size() (int, int, error) {
	s.sm.Lock()
	defer s.sm.Unlock()
	if s.failSizeOn {
		return 0, 0, context.DeadlineExceeded
	}
	return s.c, s.r, nil
}

func (s *sizedTerm) set(c, r int) {
	s.sm.Lock()
	defer s.sm.Unlock()
	s.c, s.r = c, r
}

func TestPollResizeReportsEachChangeOnceAndNothingWhileTheSizeIsSteady(t *testing.T) {
	term := &sizedTerm{c: 80, r: 24}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := pollResize(ctx, term, 5*time.Millisecond)

	select {
	case sz := <-ch:
		t.Fatalf("a steady size was reported: %+v", sz)
	case <-time.After(60 * time.Millisecond):
	}

	term.set(100, 30)
	select {
	case sz := <-ch:
		if sz != (record.Size{Cols: 100, Rows: 30}) {
			t.Fatalf("size = %+v", sz)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the change was not reported")
	}
	select {
	case sz := <-ch:
		t.Fatalf("the same size was reported twice: %+v", sz)
	case <-time.After(60 * time.Millisecond):
	}

	term.sm.Lock()
	term.failSizeOn = true // a failed read is skipped, not reported as a size
	term.sm.Unlock()
	term.set(90, 20)
	select {
	case sz := <-ch:
		t.Fatalf("a failed read produced %+v", sz)
	case <-time.After(60 * time.Millisecond):
	}
	term.sm.Lock()
	term.failSizeOn = false
	term.sm.Unlock()
	select {
	case sz := <-ch:
		if sz != (record.Size{Cols: 90, Rows: 20}) {
			t.Fatalf("size = %+v", sz)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the change after the failed read was not reported")
	}
}

func TestPollResizeStopsWhenTheContextEnds(t *testing.T) {
	term := &sizedTerm{c: 80, r: 24}
	ctx, cancel := context.WithCancel(context.Background())
	ch := pollResize(ctx, term, 5*time.Millisecond)
	cancel()
	term.set(120, 40)
	select {
	case sz, ok := <-ch:
		if ok {
			t.Fatalf("got %+v after cancel", sz)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the channel was not closed after cancel")
	}
}

func TestPollResizeWithNoTerminalReportsNothing(t *testing.T) {
	ch := pollResize(context.Background(), nil, time.Millisecond)
	select {
	case sz := <-ch:
		t.Fatalf("got %+v", sz)
	case <-time.After(30 * time.Millisecond):
	}
}
