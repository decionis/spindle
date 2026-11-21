//go:build unix

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"spindle.local/spindle/internal/termshare/record"
)

// watchResize sends the terminal's size each time the window changes. It
// keeps only the latest size when the reader is slow.
func watchResize(ctx context.Context, t terminal) <-chan record.Size {
	ch := make(chan record.Size, 1)
	if t == nil {
		return ch
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGWINCH)
	go func() {
		defer signal.Stop(sig)
		for {
			select {
			case <-ctx.Done():
				return
			case <-sig:
				cols, rows, err := t.Size()
				if err != nil {
					continue
				}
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
