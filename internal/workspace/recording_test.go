package workspace_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/media"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/workspace"
)

func castBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := cast.NewWriter(&b, cast.Header{Version: 2, Width: 80, Height: 24, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteOutput(0.5, "$ make\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteOutput(12.5, "FAIL cache\r\n"); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func openRec(t *testing.T) (*workspace.Workspace, workspace.Config, string) {
	t.Helper()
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
	cfg := workspace.Config{WorkspaceID: "rec-ws", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "tester", Cache: filepath.Join(dir, "ws.json"), Store: filepath.Join(dir, "outbox.db"), Lab: true}
	w, err := workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, cfg, dir
}

func filesUnder(t *testing.T, dir string) []string {
	var out []string
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func containsCast(t *testing.T, dir string, data []byte) bool {
	for _, p := range filesUnder(t, dir) {
		if strings.HasSuffix(p, ".db") || strings.HasSuffix(p, "-wal") || strings.HasSuffix(p, "-shm") {
			continue
		}
		b, _ := os.ReadFile(p)
		if bytes.Contains(b, data[:20]) {
			return true
		}
	}
	return false
}

func TestAddRecordingFillsEnvelopeFromFile(t *testing.T) {
	w, _, _ := openRec(t)
	data := castBytes(t)
	ref, err := w.AddRecording(t.Context(), bytes.NewReader(data), "Build fails on the cache step")
	if err != nil {
		t.Fatal(err)
	}
	if ref.Kind != domain.KindTerminalRecording || ref.MIMEType != "application/x-asciicast" || ref.Bytes != int64(len(data)) || ref.DurationMS != 12500 || ref.Cols != 80 || ref.Rows != 24 || ref.Scope != "private" || !strings.HasPrefix(ref.Locator, "spindle://") || ref.AltText != "Build fails on the cache step" {
		t.Fatalf("unexpected envelope %+v", ref)
	}
	if domain.ValidateMediaRef(ref) != nil {
		t.Fatal("stored ref does not validate")
	}
	got, err := w.AttachmentIDs([]string{ref.AssetID})
	if err != nil || len(got) != 1 || got[0] != ref {
		t.Fatal("recording is not resolvable as an attachment", err)
	}
}

func TestAddRecordingRejectsBadFilesAndStoresNothing(t *testing.T) {
	w, _, dir := openRec(t)
	good := castBytes(t)
	input := append(bytes.Clone(good), []byte("[1.0, \"i\", \"secret\"]\n")...)
	cases := map[string][]byte{
		"input event":  input,
		"invalid JSON": []byte("not json\n"),
		"png":          pngBytes(t),
		"empty":        nil,
		"oversize":     append(bytes.Clone(good), bytes.Repeat([]byte(" "), cast.MaxFileBytes)...),
	}
	before := len(filesUnder(t, dir))
	for name, data := range cases {
		if _, err := w.AddRecording(t.Context(), bytes.NewReader(data), "caption"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := w.AddRecording(t.Context(), bytes.NewReader(good), ""); err == nil {
		t.Error("empty caption accepted")
	}
	if _, err := w.AddRecording(t.Context(), bytes.NewReader(good), "two\nlines"); err == nil {
		t.Error("multi-line caption accepted")
	}
	// Only the files that existed before (databases and logs) may remain.
	for _, p := range filesUnder(t, dir) {
		if strings.HasSuffix(p, ".bin") || strings.HasSuffix(p, ".json") && strings.Contains(p, "media") {
			t.Errorf("rejected input left a stored file: %s", p)
		}
	}
	_ = before
}

func TestAddRecordingReadsAtMostTheLimit(t *testing.T) {
	w, _, _ := openRec(t)
	r := &countingReader{}
	if _, err := w.AddRecording(t.Context(), r, "caption"); err == nil {
		t.Fatal("endless input accepted")
	}
	if r.n > cast.MaxFileBytes+4096 {
		t.Fatalf("read %d bytes, limit is %d", r.n, cast.MaxFileBytes)
	}
}

type countingReader struct{ n int }

func (c *countingReader) Read(p []byte) (int, error) {
	c.n += len(p)
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

func TestRecordingIsNeverServedAsAnImage(t *testing.T) {
	w, _, _ := openRec(t)
	ref, err := w.AddRecording(t.Context(), bytes.NewReader(castBytes(t)), "caption")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.PreviewAttachment(t.Context(), ref, media.Options{Width: 40, Height: 10, Mode: "ascii"}); err == nil {
		t.Fatal("recording rendered as an image preview")
	}
	if _, err := w.OriginalAttachment(t.Context(), ref); err == nil {
		t.Fatal("recording served through the image original path")
	}
}

func resurrectWithRecording(t *testing.T, w *workspace.Workspace, ref domain.MediaRef) domain.Article {
	t.Helper()
	msg := sendMsg(t, w, "The cache step fails.")
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{msg.ID}, "Cache failure", "Pin the cache version.", workspace.ResurrectionOptions{Attachments: []domain.MediaRef{ref}})
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestExportShowsRecordingCaptionDurationHashNeverBytes(t *testing.T) {
	w, _, _ := openRec(t)
	data := castBytes(t)
	ref, err := w.AddRecording(t.Context(), bytes.NewReader(data), "Build fails on the cache step")
	if err != nil {
		t.Fatal(err)
	}
	root := resurrectWithRecording(t, w, ref)
	if len(root.Attachments) != 1 || root.Attachments[0] != ref {
		t.Fatal("envelope not carried on the decision")
	}
	out, err := w.Export(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Build fails on the cache step", "0:12", ref.Hash, "terminal recording kept in the workspace"} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"FAIL cache", "$ make", ref.Locator, "x-asciicast\"", "\"version\""} {
		if strings.Contains(out, bad) {
			t.Errorf("export leaks %q", bad)
		}
	}
	if strings.Contains(out, "pixels") {
		t.Error("recording described as an image")
	}
}

func TestForgetDeletesRecordingBytesAndKeepsReadableEnvelope(t *testing.T) {
	w, _, dir := openRec(t)
	data := castBytes(t)
	ref, err := w.AddRecording(t.Context(), bytes.NewReader(data), "Build fails on the cache step")
	if err != nil {
		t.Fatal(err)
	}
	root := resurrectWithRecording(t, w, ref)
	if !containsCast(t, dir, data) {
		t.Fatal("test bug: recording bytes not found on disk before Forget")
	}
	snapshotAvailable := func() bool {
		for _, th := range w.Snapshot().Threads {
			if th.Root.ID == root.ID {
				return !th.Root.Attachments[0].Unavailable
			}
		}
		t.Fatal("thread missing")
		return false
	}
	if !snapshotAvailable() {
		t.Fatal("recording reported unavailable before delete")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	result, err := w.Forget(ctx, root.ID)
	if err != nil || result.RemovedAttachments != 1 {
		t.Fatalf("forget: %+v %v", result, err)
	}
	if containsCast(t, dir, data) {
		t.Fatal("recording bytes remain on disk after Forget")
	}
	if _, err := w.AttachmentIDs([]string{ref.AssetID}); !errors.Is(err, media.ErrUnavailable) {
		t.Fatal("deleted recording still resolvable", err)
	}
	if err := w.Restore(root.ID); err != nil {
		t.Fatal(err)
	}
	if snapshotAvailable() {
		t.Fatal("thread data does not mark the deleted recording")
	}
	var got domain.MediaRef
	for _, th := range w.Snapshot().Threads {
		if th.Root.ID == root.ID {
			got = th.Root.Attachments[0]
		}
	}
	if got.AltText != ref.AltText || got.Hash != ref.Hash || got.Kind != domain.KindTerminalRecording {
		t.Fatalf("envelope lost caption or hash: %+v", got)
	}
	out, err := w.Export(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Terminal recording no longer available", ref.AltText, ref.Hash} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "kept in the workspace") {
		t.Error("export still claims the recording is kept")
	}
}
