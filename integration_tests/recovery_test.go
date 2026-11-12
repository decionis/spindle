package integration_tests

import (
	"errors"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func TestChatReceiptAndUnsubmittedSourcesSurviveEvictionAndRestart(t *testing.T) {
	cfg, _, _ := fixture(t)
	w, err := workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { w.Close() }()
	id := domain.NewID()
	original, err := w.Send(t.Context(), "Preserve this original source after eviction.", id)
	if err != nil {
		t.Fatal(err)
	}
	speaker, err := wire.ConnectIRC(t.Context(), cfg.IRC, "speaker", nil, func(domain.Message) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer speaker.Close()
	for range 205 {
		if _, err := speaker.Send(t.Context(), "Later room message", "terminal", domain.NewID()); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, func() bool { s := w.Snapshot(); return len(s.Messages) == 200 && s.Messages[0].ID != original.ID })
	w.Close()
	w, err = workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	before := w.Snapshot().Messages[199].ID
	repeated, err := w.Send(t.Context(), original.Text, id)
	if err != nil || repeated.ID != original.ID {
		t.Fatal("durable receipt lost", err)
	}
	if w.Snapshot().Messages[199].ID != before {
		t.Fatal("retry sent a duplicate IRC message")
	}
	if _, err := w.Send(t.Context(), "Changed payload", id); !errors.Is(err, workspace.ErrConflict) {
		t.Fatal("receipt failed to protect payload identity", err)
	}
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{original.ID}, "Resume an older unsent decision", "The source still exists in the durable journal.")
	if err != nil || !strings.Contains(root.Body, original.Text) {
		t.Fatal("unsent decision lost its selected source", err)
	}
}

func TestLegacyOriginalHashRecoveryAndAutomaticConfirmation(t *testing.T) {
	cfg, _, news := fixture(t)
	db, err := store.Open(cfg.Store)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	makeLegacy := func(id, title string) domain.Article {
		a := domain.Article{ID: domain.ArticleID("resurrect:op", cfg.WorkspaceID, id), Subject: title, Author: cfg.Nick, Group: domain.Group, Time: time.Now().UTC().Truncate(time.Second), Body: "Original decision.\n\n--- Context from #build-room ---\n\n[10:00:00 UTC] dev: Original source.", SourceIDs: []string{"original-source"}, Origin: "resurrected"}
		if _, err := db.Reserve(t.Context(), store.Operation{ID: id, WorkspaceID: cfg.WorkspaceID, MessageID: a.ID, SourceIDs: "original-source", PayloadHash: store.PayloadHash(a.ID, "original-source", a.Subject, a.Body)}); err != nil {
			t.Fatal(err)
		}
		return a
	}
	savedID := domain.NewID()
	saved := makeLegacy(savedID, "Accepted before legacy restart")
	if err := (wire.NNTP{Endpoint: news.Endpoint()}).Post(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	missingID := domain.NewID()
	missing := makeLegacy(missingID, "Needs the exact original")
	w := open(t, cfg)
	confirmed, err := db.Get(t.Context(), cfg.WorkspaceID, savedID)
	if err != nil || confirmed.State != store.StateSaved || confirmed.Payload == "" {
		t.Fatal("legacy remote article was not verified and upgraded", err)
	}
	if len(w.Snapshot().Pending) != 1 || !w.Snapshot().Pending[0].NeedsOriginal {
		t.Fatal("legacy missing payload not shown truthfully")
	}
	changed := missing
	changed.Body += " altered"
	if _, err := w.RecoverLegacy(t.Context(), missingID, workspace.LegacyDraft{Article: changed}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatal("mismatched original accepted", err)
	}
	after, _ := db.Get(t.Context(), cfg.WorkspaceID, missingID)
	if after.Payload != "" {
		t.Fatal("failed recovery modified the original")
	}
	base := api(t, w)
	request(t, base, "/api/operations/recover", map[string]any{"operation_id": missingID, "draft": workspace.LegacyDraft{Article: missing}}, 200, nil)
	request(t, base, "/api/operations/recover", map[string]any{"operation_id": missingID, "draft": workspace.LegacyDraft{Article: missing}}, 200, nil)
	all, err := (wire.NNTP{Endpoint: news.Endpoint()}).Articles(t.Context())
	if err != nil || len(all) != 2 {
		t.Fatal("legacy recovery duplicated or lost articles", len(all), err)
	}
}
