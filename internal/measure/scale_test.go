package measure_test

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/workspace"
)

// TestMeasure_ArchiveScale records start time, full-sync time, cache size and
// Go heap at several archive sizes (requirement R12). It fails if articles are
// lost or a limit below is exceeded. "Manual" sync calls Refresh in a loop;
// "background" sync measures the gateway's own catch-up with no help.
//
// Heap numbers are runtime.MemStats.HeapAlloc after a forced GC, taken in the
// test process. They include the lab servers and the test's own article slice,
// so they overstate the gateway alone. They are not process RSS.
// R12 limits, set on 21 November 2026 from the first measurement (darwin/arm64,
// 8 CPUs, Go 1.26.4, loopback). Each is several times the value observed at
// 5,000 articles so slower CI machines pass; a breach means a real regression.
const (
	limitFirstPage      = 1 * time.Second
	limitRestart        = 1 * time.Second
	limitBackgroundSync = 60 * time.Second
	limitHeapMiB        = 64.0
)

func TestMeasure_ArchiveScale(t *testing.T) {
	sizes := []int{1000, 5000}
	if testing.Short() {
		sizes = sizes[:1]
	}
	t.Logf("machine: %s/%s, %d CPUs, %s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.Version())
	for _, n := range sizes {
		t.Run(fmt.Sprintf("articles_%d", n), func(t *testing.T) {
			dir := t.TempDir()
			at := time.Now().UTC().Truncate(time.Second)
			articles := make([]domain.Article, n)
			for i := range articles {
				articles[i] = domain.Article{ID: fmt.Sprintf("<scale-%06d@test>", i), Subject: fmt.Sprintf("Scale decision %06d", i), Author: "test", Group: domain.Group, Time: at, Body: "A retained archive decision for the scale measurement.", Origin: "nntp"}
			}
			newsPath := filepath.Join(dir, "news.json")
			if err := domain.SaveJSON(newsPath, articles); err != nil {
				t.Fatal(err)
			}
			articles = nil
			news, err := lab.StartNews(newsPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(news.Close)
			irc, err := lab.StartIRC()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(irc.Close)

			cfg := workspace.Config{WorkspaceID: "scale-ws", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "scale", Cache: filepath.Join(dir, "cache.json"), Store: filepath.Join(dir, "outbox.db")}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			start := time.Now()
			w, err := workspace.Open(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			firstPage := time.Since(start)
			for w.Snapshot().Archive.More {
				if err := w.Refresh(ctx); err != nil {
					t.Fatal(err)
				}
			}
			fullSync := time.Since(start)
			got := len(w.Snapshot().Threads)
			if got != n {
				t.Fatalf("archive lost articles: want %d, got %d", n, got)
			}
			w.Close()

			// Background catch-up: a fresh cache, no manual Refresh calls.
			bgCfg := cfg
			bgCfg.Cache, bgCfg.Store = filepath.Join(dir, "bg-cache.json"), filepath.Join(dir, "bg-outbox.db")
			bgStart := time.Now()
			w, err = workspace.Open(ctx, bgCfg)
			if err != nil {
				t.Fatal(err)
			}
			for w.ArchiveBehind() {
				if time.Since(bgStart) > limitBackgroundSync {
					t.Fatalf("background sync of %d articles exceeded %v", n, limitBackgroundSync)
				}
				time.Sleep(20 * time.Millisecond)
			}
			backgroundSync := time.Since(bgStart)
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			heapMiB := float64(m.HeapAlloc) / (1 << 20)
			w.Close()

			// Restart with the cache already populated.
			restart := time.Now()
			w2, err := workspace.Open(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			reopen := time.Since(restart)
			if len(w2.Snapshot().Threads) == 0 {
				t.Fatal("restart showed no threads from cache")
			}
			w2.Close()

			t.Logf("articles=%d first_page_ms=%d manual_sync_ms=%d background_sync_ms=%d restart_ms=%d heap_alloc_mib=%.1f",
				n, firstPage.Milliseconds(), fullSync.Milliseconds(), backgroundSync.Milliseconds(), reopen.Milliseconds(), heapMiB)
			checks := []struct {
				name     string
				got, max float64
			}{
				{"first page ms", float64(firstPage.Milliseconds()), float64(limitFirstPage.Milliseconds())},
				{"restart ms", float64(reopen.Milliseconds()), float64(limitRestart.Milliseconds())},
				{"heap MiB", heapMiB, limitHeapMiB},
			}
			for _, c := range checks {
				if c.got > c.max {
					t.Errorf("R12 limit exceeded at %d articles: %s = %.0f, limit %.0f", n, c.name, c.got, c.max)
				}
			}
		})
	}
}
