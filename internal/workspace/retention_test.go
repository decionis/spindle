package workspace_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{200, 10, 10, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// R17: forgetting a decision hides it and its replies everywhere, deletes its
// local image bytes, ends its handoffs, survives restart and archive sync,
// and leaves the NNTP articles untouched. Restore brings the text back.
func TestForgetHidesThreadEverywhereButLeavesNNTP(t *testing.T) {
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
	cfg := workspace.Config{WorkspaceID: "forget-ws", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "tester", Cache: filepath.Join(dir, "ws.json"), Store: filepath.Join(dir, "outbox.db"), Lab: true}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w, err := workspace.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	msg := sendMsg(t, w, "Decide the cache policy.")
	ref, err := w.AddAttachment(ctx, bytes.NewReader(pngBytes(t)), "chart.png", "cache hit chart", "", "image/png")
	if err != nil {
		t.Fatal(err)
	}
	root, err := w.Resurrect(ctx, domain.NewID(), []string{msg.ID}, "Cache policy", "Keep 30 days.", workspace.ResurrectionOptions{Attachments: []domain.MediaRef{ref}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Reply(ctx, root.ID, "Agreed.", domain.NewID()); err != nil {
		t.Fatal(err)
	}
	h, err := w.Handoff(root.ID)
	if err != nil {
		t.Fatal(err)
	}

	result, err := w.Forget(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.RemovedReplies != 1 || result.RemovedAttachments != 1 || result.EndedHandoffs != 1 || !result.RemainsOnNNTP || !result.RemainsWithHandoffs {
		t.Fatalf("unexpected result %+v", result)
	}
	check := func(w *workspace.Workspace, label string) {
		t.Helper()
		for _, th := range w.Snapshot().Threads {
			if th.Root.ID == root.ID {
				t.Fatalf("%s: forgotten thread still shown", label)
			}
		}
		if _, err := w.Export(root.ID); err == nil {
			t.Fatalf("%s: forgotten thread still exports", label)
		}
		if _, err := w.PhoneState(h.ID); err == nil {
			t.Fatalf("%s: handoff still open", label)
		}
		if _, err := w.Reply(ctx, root.ID, "late", domain.NewID()); err == nil {
			t.Fatalf("%s: reply to a forgotten thread accepted", label)
		}
	}
	check(w, "after forget")
	if _, err := w.Attachment(root.ID, ref.AssetID); err == nil {
		t.Fatal("attachment still resolvable")
	}
	if _, err := w.Forget(ctx, root.ID); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatal("second forget should report not found", err)
	}

	// The NNTP server still has both articles.
	all, err := (wire.NNTP{Endpoint: news.Endpoint()}).Articles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	onServer := 0
	for _, a := range all {
		if a.ID == root.ID || (len(a.References) > 0 && a.References[0] == root.ID) {
			onServer++
		}
	}
	if onServer != 2 {
		t.Fatalf("NNTP has %d of 2 thread articles", onServer)
	}

	// Restart and a full archive rescan must not bring it back.
	w.Close()
	w, err = workspace.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { w.Close() }()
	if err := w.RescanArchive(ctx); err != nil {
		t.Fatal(err)
	}
	for w.ArchiveBehind() {
		if err := w.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
	}
	check(w, "after restart and rescan")
	if got := w.HiddenDecisions(); len(got) != 1 || got[0].Subject != "Cache policy" {
		t.Fatalf("hidden list = %+v", got)
	}

	if err := w.Restore(root.ID); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, th := range w.Snapshot().Threads {
		if th.Root.ID == root.ID && len(th.Replies) == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("restore did not bring the thread and its reply back")
	}
}

// R18: retention removes old received messages that no decision or operation
// uses, keeps the ones that are used, and is off (0) by default.
func TestSourceRetentionKeepsDecisionSources(t *testing.T) {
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
	w := openWorkspace(t, dir, irc.Endpoint(), news.Endpoint())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	used := sendMsg(t, w, "This one becomes a source.")
	sendMsg(t, w, "This one is just chat.")
	if _, err := w.Resurrect(ctx, domain.NewID(), []string{used.ID}, "Kept", "Its source must survive."); err != nil {
		t.Fatal(err)
	}
	before, err := w.Retention(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.SourceRetentionDays != 0 || before.JournalMessages < 2 {
		t.Fatalf("default retention = %+v", before)
	}
	if _, err := w.SetSourceRetention(ctx, -1); err == nil {
		t.Fatal("negative retention accepted")
	}
	// One day of retention removes nothing that is a day newer.
	after, err := w.SetSourceRetention(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if after.JournalMessages != before.JournalMessages {
		t.Fatalf("fresh messages purged: %+v -> %+v", before, after)
	}
	// Apply the same setting as if two days had passed.
	removed, err := w.ApplyRetentionAt(ctx, time.Now().Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if removed < 1 {
		t.Fatal("old chat was not purged")
	}
	srcs, err := w.SourcesForTest(ctx, []string{used.ID})
	if err != nil || len(srcs) != 1 {
		t.Fatal("a decision's source was purged", err)
	}
	for _, m := range w.Snapshot().Messages {
		if m.Text == "This one is just chat." {
			t.Fatal("old chat still in the live window")
		}
	}
}
