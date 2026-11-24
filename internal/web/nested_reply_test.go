package web_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

func postReply(t *testing.T, base string, body map[string]any) (int, domain.Article) {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp := do(t, "POST", base+"/api/replies", string(raw))
	defer resp.Body.Close()
	var a domain.Article
	if resp.StatusCode == 200 {
		readJSON(t, resp.Body, &a)
	}
	return resp.StatusCode, a
}

func TestHandler_ReplyParentIsOptionalValidatedAndExposed(t *testing.T) {
	srv, w := openTestServer(t)
	msg, err := w.Send(t.Context(), "nested api source", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{msg.ID}, "API root", "Body.")
	if err != nil {
		t.Fatal(err)
	}
	status, first := postReply(t, srv.URL, map[string]any{"thread_id": root.ID, "request_id": domain.NewID(), "text": "old client"})
	if status != 200 || !slices.Equal(first.References, []string{root.ID}) {
		t.Fatalf("no parent: status %d References %v; want the root", status, first.References)
	}
	status, nested := postReply(t, srv.URL, map[string]any{"thread_id": root.ID, "parent": first.ID, "request_id": domain.NewID(), "text": "answers the first"})
	if status != 200 || !slices.Equal(nested.References, []string{root.ID, first.ID}) {
		t.Fatalf("parent: status %d References %v", status, nested.References)
	}
	for name, parent := range map[string]string{"unknown": domain.ArticleID("reply:terminal", "x", "none"), "malformed": "<bad id>"} {
		if status, _ := postReply(t, srv.URL, map[string]any{"thread_id": root.ID, "parent": parent, "request_id": domain.NewID(), "text": "x"}); status != 400 {
			t.Fatalf("%s parent: status %d; want 400", name, status)
		}
	}
	rid := domain.NewID()
	postReply(t, srv.URL, map[string]any{"thread_id": root.ID, "parent": first.ID, "request_id": rid, "text": "same"})
	if status, _ := postReply(t, srv.URL, map[string]any{"thread_id": root.ID, "request_id": rid, "text": "same"}); status != 409 {
		t.Fatalf("changed parent under one request ID: status %d; want 409", status)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		resp := do(t, "GET", srv.URL+"/api/state", "")
		var state struct {
			Threads []struct {
				Replies []struct {
					ID     string `json:"id"`
					Parent string `json:"parent"`
				} `json:"replies"`
			} `json:"threads"`
		}
		readJSON(t, resp.Body, &state)
		resp.Body.Close()
		parents := map[string]string{}
		for _, r := range state.Threads[0].Replies {
			parents[r.ID] = r.Parent
		}
		if parents[first.ID] == root.ID && parents[nested.ID] == first.ID {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state did not expose parents: %v", parents)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
