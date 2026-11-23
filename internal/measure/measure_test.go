// Package measure — P6 latency and interoperability tests.
//
// Exit criteria (brief.implement.md P6):
//   - Cold start: workspace.Open + first IRC/NNTP ready within 3 s on loopback
//   - Send latency: single IRC Send round-trip < 1 s on loopback
//   - Resurrect latency: full NNTP post + refresh < 2 s on loopback
//   - Reconnect recovery: IRC and NNTP restart on the same address; measured, each within 10 s
//   - Independent NNTP reader: an NNTP client not using workspace can read
//     a posted article by Message-ID (independent reader check)
//
// All timings are on a loopback lab fixture. Document actual hardware when
// reporting for submission. These are measured results, not performance claims.
package measure_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/measure"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func openWS(t *testing.T, dir, irc, nntp string) *workspace.Workspace {
	t.Helper()
	// Open ties the background reconnect and refresh loop to ctx, so ctx must
	// live as long as the test. A timeout context cancelled on return stops
	// that loop and the workspace never reconnects.
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // runs after w.Close (cleanups run last-in, first-out)
	w, err := workspace.Open(ctx, workspace.Config{
		WorkspaceID: "measure-ws",
		IRC:         irc,
		NNTP:        nntp,
		Nick:        "measurer",
		Cache:       filepath.Join(dir, "ws.json"),
		Store:       filepath.Join(dir, "outbox.db"),
		Lab:         true,
	})
	if err != nil {
		t.Fatal("open workspace:", err)
	}
	t.Cleanup(w.Close)
	return w
}

// ── Cold start ────────────────────────────────────────────────────────────────

func TestMeasure_ColdStart(t *testing.T) {
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)

	s := measure.Time("cold_start", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		w, err := workspace.Open(ctx, workspace.Config{
			WorkspaceID: "cs-ws",
			IRC:         irc.Endpoint(),
			NNTP:        news.Endpoint(),
			Nick:        "coldstart",
			Cache:       filepath.Join(dir, "cs.json"),
			Store:       filepath.Join(dir, "cs.db"),
			Lab:         true,
		})
		if err != nil {
			return err
		}
		defer w.Close()
		// Wait for both IRC and NNTP to become online.
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			snap := w.Snapshot()
			if snap.IRCOnline && snap.NNTPOnline {
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		snap := w.Snapshot()
		if !snap.IRCOnline || !snap.NNTPOnline {
			return fmt.Errorf("not ready after 3 s: IRC=%v NNTP=%v", snap.IRCOnline, snap.NNTPOnline)
		}
		return nil
	})
	measure.Report(os.Stdout, []measure.Sample{s})
	if s.Err != nil {
		t.Fatal("cold start:", s.Err)
	}
	if s.Duration > 3*time.Second {
		t.Errorf("cold start %v exceeds 3 s target on loopback", s.Duration)
	}
	t.Logf("cold_start = %v", s.Duration)
}

// ── Send latency ──────────────────────────────────────────────────────────────

func TestMeasure_SendLatency(t *testing.T) {
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)

	w := openWS(t, dir, irc.Endpoint(), news.Endpoint())
	time.Sleep(150 * time.Millisecond)

	s := measure.TimeCtx("send_latency", context.Background(), func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, err := w.Send(ctx, "latency test message", domain.NewID())
		return err
	})
	measure.Report(os.Stdout, []measure.Sample{s})
	if s.Err != nil {
		t.Fatal("Send:", s.Err)
	}
	if s.Duration > time.Second {
		t.Errorf("Send latency %v exceeds 1 s target on loopback", s.Duration)
	}
	t.Logf("send_latency = %v", s.Duration)
}

// ── Resurrect latency ─────────────────────────────────────────────────────────

func TestMeasure_ResurrectLatency(t *testing.T) {
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)

	w := openWS(t, dir, irc.Endpoint(), news.Endpoint())
	time.Sleep(150 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	msg, err := w.Send(ctx, "source for resurrect latency test", domain.NewID())
	cancel()
	if err != nil {
		t.Fatal("Send:", err)
	}

	s := measure.TimeCtx("resurrect_latency", context.Background(), func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		_, err := w.Resurrect(ctx, domain.NewID(), []string{msg.ID}, "Latency test", "Body.")
		return err
	})
	measure.Report(os.Stdout, []measure.Sample{s})
	if s.Err != nil {
		t.Fatal("Resurrect:", s.Err)
	}
	if s.Duration > 2*time.Second {
		t.Errorf("Resurrect latency %v exceeds 2 s target on loopback", s.Duration)
	}
	t.Logf("resurrect_latency = %v", s.Duration)
}

// ── Independent NNTP reader ───────────────────────────────────────────────────
//
// An NNTP client that is NOT the workspace must be able to read an article by
// its Message-ID. This proves the archive is portable (brief.implement.md P6:
// "an independent NNTP reader can read the archive").

func TestMeasure_IndependentNNTPReader(t *testing.T) {
	dir := t.TempDir()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(dir, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)

	w := openWS(t, dir, irc.Endpoint(), news.Endpoint())
	time.Sleep(150 * time.Millisecond)

	// Post a decision via the workspace.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	msg, err := w.Send(ctx, "independent reader test source", domain.NewID())
	cancel()
	if err != nil {
		t.Fatal("Send:", err)
	}
	opID := domain.NewID()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 4*time.Second)
	art, err := w.Resurrect(ctx2, opID, []string{msg.ID}, "Independent reader test", "Verify this article is readable.")
	cancel2()
	if err != nil {
		t.Fatal("Resurrect:", err)
	}

	// Now read it with a bare NNTP client — not through the workspace.
	reader := wire.NNTP{Endpoint: news.Endpoint()}
	ctx3, cancel3 := context.WithTimeout(context.Background(), 3*time.Second)
	articles, err := reader.Articles(ctx3)
	cancel3()
	if err != nil {
		t.Fatal("independent reader Articles:", err)
	}

	found := false
	for _, a := range articles {
		if a.ID == art.ID {
			found = true
			if a.Subject != art.Subject {
				t.Errorf("subject mismatch: workspace=%q, reader=%q", art.Subject, a.Subject)
			}
			if len(a.SourceIDs) != len(art.SourceIDs) {
				t.Errorf("source IDs count: workspace=%d, reader=%d", len(art.SourceIDs), len(a.SourceIDs))
			}
		}
	}
	if !found {
		t.Errorf("article %q not found by independent NNTP reader (found %d articles)", art.ID, len(articles))
	}
	t.Logf("independent reader: found article %q in %d article(s)", art.ID, len(articles))
}

// ── Reconnect recovery ────────────────────────────────────────────────────────
//
// Two outages, each ended by restarting the fixture on the SAME address so the
// workspace's configured endpoint comes back:
//
//	IRC:  the background loop reconnects on its next 3 s tick. A connect
//	      attempt that fails adds the IRC backoff (3 s base, +/-20% jitter,
//	      doubling) before the next one; the 10 s deadline allows for that.
//	NNTP: a decision saved while the archive is down is queued, and the next
//	      refresh posts it exactly once after the server returns.

const reconnectDeadline = 10 * time.Second

// waitUntil polls cond every 20 ms until it is true or the deadline passes.
func waitUntil(t *testing.T, what string, limit time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not true within %v", what, limit)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMeasure_ReconnectRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("reconnect recovery waits on the 3 s refresh tick and possibly the 3 s IRC backoff; skipped under -short")
	}
	dir := t.TempDir()
	newsPath := filepath.Join(dir, "news.json")
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	ircClosed := false
	t.Cleanup(func() {
		if !ircClosed {
			irc.Close()
		}
	})
	news, err := lab.StartNews(newsPath)
	if err != nil {
		t.Fatal(err)
	}
	newsClosed := false
	t.Cleanup(func() {
		if !newsClosed {
			news.Close()
		}
	})
	ircAddr := strings.TrimPrefix(irc.Endpoint(), "irc://")
	newsAddr := strings.TrimPrefix(news.Endpoint(), "nntp://")

	w := openWS(t, dir, irc.Endpoint(), news.Endpoint())
	t.Logf("machine: %s/%s, %d CPUs, %s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.Version())
	waitUntil(t, "IRC and NNTP online at start", 5*time.Second, func() bool {
		s := w.Snapshot()
		return s.IRCOnline && s.NNTPOnline
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	msg, err := w.Send(ctx, "source for the reconnect test", domain.NewID())
	cancel()
	if err != nil {
		t.Fatal("Send:", err)
	}

	// a. IRC outage.
	irc.Close()
	ircClosed = true
	waitUntil(t, "IRCOnline false after the IRC fixture closed", reconnectDeadline, func() bool { return !w.Snapshot().IRCOnline })
	irc2, err := lab.StartIRCAt(ircAddr)
	if err != nil {
		t.Fatal("restart IRC on the same address:", err)
	}
	t0 := time.Now()
	t.Cleanup(irc2.Close)
	waitUntil(t, "IRCOnline true after the IRC fixture restarted", reconnectDeadline, func() bool { return w.Snapshot().IRCOnline })
	ircMS := time.Since(t0).Milliseconds()

	// b. NNTP outage.
	news.Close()
	newsClosed = true
	waitUntil(t, "NNTPOnline false after the news fixture closed", reconnectDeadline, func() bool {
		_ = w.Refresh(context.Background())
		return !w.Snapshot().NNTPOnline
	})
	opID := domain.NewID()
	ctx, cancel = context.WithTimeout(context.Background(), 4*time.Second)
	art, err := w.Resurrect(ctx, opID, []string{msg.ID}, "Reconnect test decision", "Saved while the archive was down.")
	cancel()
	var queued *workspace.QueuedError
	if !errors.As(err, &queued) {
		t.Fatalf("Resurrect while NNTP is down: want QueuedError, got %v", err)
	}
	snap := w.Snapshot()
	for _, th := range snap.Threads {
		if th.Root.ID == art.ID {
			t.Fatal("decision is shown as saved while the archive is down")
		}
	}
	if len(snap.Pending) != 1 || snap.Pending[0].MessageID != art.ID {
		t.Fatalf("want one pending operation for %s, got %+v", art.ID, snap.Pending)
	}
	news2, err := lab.StartNewsAt(newsPath, newsAddr)
	if err != nil {
		t.Fatal("restart news on the same address:", err)
	}
	t1 := time.Now()
	t.Cleanup(news2.Close)
	reader := wire.NNTP{Endpoint: news2.Endpoint()}
	count := func() int {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		list, err := reader.Articles(ctx)
		if err != nil {
			return -1
		}
		n := 0
		for _, a := range list {
			if a.ID == art.ID {
				n++
			}
		}
		return n
	}
	waitUntil(t, "NNTPOnline true after the news fixture restarted", reconnectDeadline, func() bool { return w.Snapshot().NNTPOnline })
	nntpMS := time.Since(t1).Milliseconds()
	waitUntil(t, "queued decision saved on the server", reconnectDeadline, func() bool { return count() >= 1 })
	savedMS := time.Since(t1).Milliseconds()
	if n := count(); n != 1 {
		t.Fatalf("want exactly one article for the decision on the server, got %d", n)
	}
	waitUntil(t, "pending queue empty", reconnectDeadline, func() bool { return len(w.Snapshot().Pending) == 0 })
	if n := count(); n != 1 {
		t.Fatalf("want exactly one article after the queue drained, got %d", n)
	}
	t.Logf("reconnect_irc_ms=%d reconnect_nntp_ms=%d decision_saved_after_restart_ms=%d", ircMS, nntpMS, savedMS)
}
