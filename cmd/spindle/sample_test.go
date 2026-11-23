package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/workspace"
)

func TestDemoHelpListsSample(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	_ = run([]string{"demo", "--help"})
	os.Stderr = old
	w.Close()
	help, _ := io.ReadAll(r)
	if !strings.Contains(string(help), "-sample") || !strings.Contains(string(help), "retry") || !strings.Contains(string(help), "cache") {
		t.Errorf("demo --help does not describe --sample:\n%s", help)
	}
	r, w, _ = os.Pipe()
	os.Stderr = w
	_ = run([]string{"serve", "--help"})
	os.Stderr = old
	w.Close()
	help, _ = io.ReadAll(r)
	if strings.Contains(string(help), "-sample") {
		t.Error("serve must not accept --sample")
	}
}

func TestUnknownSampleListsValidOnes(t *testing.T) {
	dir := t.TempDir()
	err := run([]string{"demo", "--sample", "bogus", "--data", filepath.Join(dir, "d")})
	if err == nil || !strings.Contains(err.Error(), `"bogus"`) || !strings.Contains(err.Error(), "retry") || !strings.Contains(err.Error(), "cache") {
		t.Fatalf("error = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "d")); statErr == nil {
		t.Error("an invalid --sample created the data folder")
	}
	if err := run([]string{"serve", "--sample", "retry"}); err == nil || !strings.Contains(err.Error(), "not defined") {
		t.Errorf("serve --sample: %v", err)
	}
}

func TestSampleDataFolderIsSeparatePerSample(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("HOME", base)
	t.Setenv("AppData", base)
	plain, _ := defaultDataDir("demo", "x")
	retry, cache := sampleDataDir("retry"), sampleDataDir("cache")
	if filepath.Base(retry) != "demo-sample-retry" || filepath.Base(cache) != "demo-sample-cache" {
		t.Errorf("folders: %s, %s", retry, cache)
	}
	if retry == cache || retry == plain || cache == plain {
		t.Errorf("folders overlap: %s %s %s", plain, retry, cache)
	}
	if filepath.Base(plain) != "demo" {
		t.Errorf("the plain demo folder changed: %s", plain)
	}
}

// startDemo opens a workspace over fresh lab servers, as serve does.
func startDemo(t *testing.T, data string) (*workspace.Workspace, *lab.IRC) {
	t.Helper()
	irc, err := lab.StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc.Close)
	news, err := lab.StartNews(filepath.Join(data, "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news.Close)
	// Open ties the background reconnect, refresh and retry loop to ctx, so ctx
	// must live as long as the test. Cancel it after w.Close (cleanups run
	// last-in, first-out).
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w, err := workspace.Open(ctx, workspace.Config{WorkspaceID: "spindle-local", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "you",
		Cache: filepath.Join(data, "workspace.json"), Store: filepath.Join(data, "outbox.db"), Lab: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	time.Sleep(200 * time.Millisecond)
	return w, irc
}

func seed(t *testing.T, w *workspace.Workspace, irc *lab.IRC, data, sample string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return seedDemo(ctx, w, irc, data, sample)
}

func TestDefaultDemoStillSeedsFiveMessagesAndNoMarker(t *testing.T) {
	data := t.TempDir()
	w, irc := startDemo(t, data)
	if err := seed(t, w, irc, data, ""); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return len(w.Snapshot().Messages) == 5 })
	if n := len(w.Snapshot().Threads); n != 0 {
		t.Errorf("default demo has %d decisions", n)
	}
	if _, err := os.Stat(filepath.Join(data, sampleMarker)); err == nil {
		t.Error("the default demo wrote a sample marker")
	}
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("condition not reached")
}

func TestSeedingASampleSavesHistoryDecisionsWithTheirSources(t *testing.T) {
	for _, name := range lab.SampleNames() {
		t.Run(name, func(t *testing.T) {
			s, _ := lab.LookupSample(name)
			data := t.TempDir()
			w, irc := startDemo(t, data)
			if err := seed(t, w, irc, data, name); err != nil {
				t.Fatal(err)
			}
			snap := w.Snapshot()
			if len(snap.Messages) != len(s.Lines)+len(s.History) { // plus one room announcement per saved decision
				t.Errorf("%d messages, want %d lines + %d announcements", len(snap.Messages), len(s.Lines), len(s.History))
			}
			if !snap.Lab {
				t.Error("the sample is not labeled as lab/sample data")
			}
			if len(snap.Threads) != len(s.History) {
				t.Fatalf("%d decisions, want %d", len(snap.Threads), len(s.History))
			}
			for _, d := range s.History {
				var found bool
				for _, th := range snap.Threads {
					if th.Root.Subject != d.Title {
						continue
					}
					found = true
					if th.Root.Origin != "resurrected" || len(th.Root.SourceIDs) != len(d.Sources) || len(th.Root.Sources) != len(d.Sources) {
						t.Errorf("%q: origin %q, %d source ids, %d snapshots; want %d", d.Title, th.Root.Origin, len(th.Root.SourceIDs), len(th.Root.Sources), len(d.Sources))
					}
					texts := map[string]bool{}
					for _, m := range th.Root.Sources {
						texts[m.Author+": "+m.Text] = true
						if m.EventID == "" || m.NetworkID == "" {
							t.Errorf("%q: a source snapshot has no event identity", d.Title)
						}
					}
					for _, i := range d.Sources {
						if want := s.Lines[i].Nick + ": " + s.Lines[i].Text; !texts[want] {
							t.Errorf("%q: source %q missing", d.Title, want)
						}
					}
					if !strings.Contains(th.Root.Body, s.Lines[d.Sources[0]].Text) {
						t.Errorf("%q: the NNTP body does not carry the source text", d.Title)
					}
				}
				if !found {
					t.Errorf("decision %q not saved", d.Title)
				}
			}
			for _, th := range snap.Threads {
				if th.Root.Subject == s.Live.Title {
					t.Error("the live decision was saved in advance")
				}
			}
			page, err := w.ArchivePage("", "", 50)
			if err != nil || page.Total != len(s.History) {
				t.Errorf("archive page: %+v %v", page, err)
			}
			if len(snap.Pending) != 0 || snap.PendingDeliveries != 0 {
				t.Errorf("pending work after seeding: %+v / %d", snap.Pending, snap.PendingDeliveries)
			}
			// Live lines carry the table's time, in order.
			last := snap.Messages[len(snap.Messages)-1]
			if last.Author == "you" {
				t.Errorf("the last message is an announcement, not live chat: %+v", last)
			}
		})
	}
}

func TestRestartOnASampleFolderDoesNotSeedTwice(t *testing.T) {
	data := t.TempDir()
	w, irc := startDemo(t, data)
	if err := seed(t, w, irc, data, "retry"); err != nil {
		t.Fatal(err)
	}
	before := w.Snapshot()
	w.Close()
	irc.Close()

	w2, irc2 := startDemo(t, data)
	if err := seed(t, w2, irc2, data, "retry"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	after := w2.Snapshot()
	if len(after.Messages) != len(before.Messages) || len(after.Threads) != len(before.Threads) {
		t.Errorf("restart changed the sample: %d/%d messages, %d/%d decisions", len(before.Messages), len(after.Messages), len(before.Threads), len(after.Threads))
	}
}

func TestSampleFolderRefusesAnotherSampleOrAUsedFolder(t *testing.T) {
	data := t.TempDir()
	w, irc := startDemo(t, data)
	if err := seed(t, w, irc, data, "retry"); err != nil {
		t.Fatal(err)
	}
	if err := seed(t, w, irc, data, "cache"); err == nil || !strings.Contains(err.Error(), "retry") {
		t.Errorf("cache over a retry folder: %v", err)
	}
	other := t.TempDir()
	w2, irc2 := startDemo(t, other)
	if err := seed(t, w2, irc2, other, ""); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return len(w2.Snapshot().Messages) == 5 })
	if err := seed(t, w2, irc2, other, "retry"); err == nil || !strings.Contains(err.Error(), "--data") {
		t.Errorf("sample over the plain demo folder: %v", err)
	}
	if n := len(w2.Snapshot().Messages); n != 5 {
		t.Errorf("the refused seed added messages: %d", n)
	}
}

// The decisions pane lists domain.Threads, newest first. The seed saves the
// decisions one after another, and an article time has one-second precision,
// so equal times would leave the order to random IDs and could show the task 1
// target first.
func TestSampleDecisionsListNewestFirstInReverseTableOrder(t *testing.T) {
	for _, name := range lab.SampleNames() {
		t.Run(name, func(t *testing.T) {
			s, _ := lab.LookupSample(name)
			want := make([]string, len(s.History))
			for i, d := range s.History {
				want[len(s.History)-1-i] = d.Title
			}
			target := s.History[s.Target].Title
			for run := 0; run < 2; run++ {
				data := t.TempDir()
				w, irc := startDemo(t, data)
				began := time.Now()
				if err := seed(t, w, irc, data, name); err != nil {
					t.Fatal(err)
				}
				t.Logf("seeded %s in %s", name, time.Since(began).Round(time.Millisecond))
				threads := w.Snapshot().Threads
				var got []string
				for i, th := range threads {
					got = append(got, th.Root.Subject)
					if i > 0 && !th.Root.Time.Before(threads[i-1].Root.Time) {
						t.Errorf("run %d: decision %d is not strictly older than the one before it", run, i+1)
					}
				}
				if strings.Join(got, "|") != strings.Join(want, "|") {
					t.Errorf("run %d: order\n got %q\nwant %q", run, got, want)
				}
				if len(got) > 0 && got[0] == target {
					t.Errorf("run %d: the task 1 target is listed first", run)
				}
				if len(got) > 0 && got[len(got)-1] == target {
					t.Errorf("run %d: the task 1 target is listed last", run)
				}
			}
		})
	}
}

func TestDemoWorkspaceReconnectsIRCByBackgroundLoop(t *testing.T) {
	w, irc := startDemo(t, t.TempDir())
	waitUntil(t, func() bool { return w.Snapshot().IRCOnline })
	addr := strings.TrimPrefix(irc.Endpoint(), "irc://")
	irc.Close()
	waitUntil(t, func() bool { return !w.Snapshot().IRCOnline })
	irc2, err := lab.StartIRCAt(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(irc2.Close)
	// Only the background loop can reconnect; nothing here calls Refresh.
	for deadline := time.Now().Add(10 * time.Second); !w.Snapshot().IRCOnline; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("IRC did not reconnect through the background loop")
		}
	}
}
