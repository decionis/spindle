package integration_tests

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func TestMultiNetworkDecisionWithMediaSurvivesNNTPAndRestart(t *testing.T) {
	cfg, _, news := fixture(t)
	db, err := store.Open(cfg.Store)
	if err != nil {
		t.Fatal(err)
	}
	var sources []domain.Message
	for _, network := range []string{"east", "west"} {
		m := domain.Message{ID: "Same+/serverID=", Author: "mira", Channel: domain.Channel, Text: "Context from " + network, Time: time.Now().UTC()}.WithIdentity(network)
		m.ActorID = domain.IRCActorID(network, "mira-account")
		if err = db.RecordMessage(t.Context(), cfg.WorkspaceID, network, m, false); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, m)
	}
	_ = db.Close()
	w, err := workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { w.Close() }()
	server := httptest.NewServer(web.Handler(w))
	defer func() { server.Close() }()
	im := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	im.Set(2, 2, color.NRGBA{R: 255, A: 255})
	var imageData bytes.Buffer
	if err = png.Encode(&imageData, im); err != nil {
		t.Fatal(err)
	}
	query := url.Values{"filename": {"diagram.png"}, "alt": {"A deployment diagram"}}
	req, _ := http.NewRequest("POST", server.URL+"/api/media?"+query.Encode(), bytes.NewReader(imageData.Bytes()))
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("X-Spindle-Client", "1")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var refs []domain.MediaRef
	if response.StatusCode != 201 {
		t.Fatal("upload failed", response.Status)
	}
	var ref domain.MediaRef
	if err = json.NewDecoder(response.Body).Decode(&ref); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	refs = append(refs, ref)
	body := map[string]any{"operation_id": domain.NewID(), "source_event_ids": []string{sources[0].EventID, sources[1].EventID}, "title": "Both networks agreed", "summary": "Keep the original context and diagram.", "attachment_ids": []string{ref.AssetID}}
	var root, duplicate domain.Article
	request(t, server.URL, "/api/resurrect", body, 200, &root)
	request(t, server.URL, "/api/resurrect", body, 200, &duplicate)
	if root.ID != duplicate.ID || !reflect.DeepEqual(root.Attachments, refs) || len(root.Sources) != 2 || root.Sources[0].ID != root.Sources[1].ID || root.Sources[0].EventID == root.Sources[1].EventID {
		t.Fatal("source or attachment identity collapsed")
	}
	body["attachment_ids"] = []string{}
	request(t, server.URL, "/api/resurrect", body, 409, nil)
	var reply domain.Article
	request(t, server.URL, "/api/replies", map[string]any{"thread_id": root.ID, "text": "Only replies contain this recovery-needle.", "request_id": domain.NewID(), "attachment_ids": []string{ref.AssetID}}, 200, &reply)
	var page workspace.ThreadPage
	request(t, server.URL, "/api/archive?query=recovery-needle", nil, 200, &page)
	if len(page.Threads) != 1 || page.Threads[0].Root.ID != root.ID {
		t.Fatal("reply-only search lost the parent decision")
	}
	archived, err := (wire.NNTP{Endpoint: news.Endpoint()}).Article(t.Context(), root.ID)
	if err != nil || !reflect.DeepEqual(archived.Attachments, refs) || len(archived.Sources) != 2 {
		t.Fatal("NNTP envelope did not survive retrieval", err)
	}
	server.Close()
	w.Close()
	w, err = workspace.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	server = httptest.NewServer(web.Handler(w))
	var preview map[string]string
	request(t, server.URL, "/api/media/preview?"+url.Values{"article": {root.ID}, "asset": {ref.AssetID}, "mode": {"ascii"}, "width": {"40"}, "height": {"10"}}.Encode(), nil, 200, &preview)
	if preview["text"] == "" || strings.Contains(preview["text"], "\x1b") {
		t.Fatal("restart lost the NO_COLOR preview")
	}
	exported := request(t, server.URL, "/api/export?id="+url.QueryEscape(root.ID), nil, 200, nil)
	if !bytes.Contains(exported, []byte(ref.Hash)) || !bytes.Contains(exported, []byte(ref.AltText)) || bytes.Contains(exported, []byte(ref.Locator)) || !bytes.Contains(exported, []byte(sources[0].EventID)) {
		t.Fatal("export lost provenance or exposed a private locator")
	}
}
