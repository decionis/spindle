package main

import (
	"context"
	"time"

	"spindle.local/spindle/internal/termshare/record"
)

// pollResize reports the terminal's size each time it differs from the last
// size it saw, checking every interval. Windows has no SIGWINCH, so the
// console size is polled. It keeps only the latest size when the reader is
// slow, and closes the channel when ctx ends.
func pollResize(ctx context.Context, t terminal, interval time.Duration) <-chan record.Size {
	ch := make(chan record.Size, 1)
	go func() {
		defer close(ch)
		if t == nil {
			<-ctx.Done()
			return
		}
		lastCols, lastRows, _ := t.Size()
		tk := time.NewTicker(interval)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				cols, rows, err := t.Size()
				if err != nil || (cols == lastCols && rows == lastRows) {
					continue
				}
				lastCols, lastRows = cols, rows
				sz := record.Size{Cols: cols, Rows: rows}
				select {
				case ch <- sz:
				default:
					select {
					case <-ch:
					default:
					}
					select {
					case ch <- sz:
					default:
					}
				}
			}
		}
	}()
	return ch
}
