package web_test

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

func TestForgetRestoreAndRetentionRoutes(t *testing.T) {
	srv, w := openTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	msg, err := w.Send(ctx, "source for the data routes", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	art, err := w.Resurrect(ctx, domain.NewID(), []string{msg.ID}, "Data routes", "Body.")
	if err != nil {
		t.Fatal(err)
	}
	body := func(method, path, in string, want int) string {
		t.Helper()
		resp := do(t, method, srv.URL+path, in)
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: want %d, got %d: %s", method, path, want, resp.StatusCode, raw)
		}
		return string(raw)
	}
	idJSON, _ := json.Marshal(map[string]string{"id": art.ID})

	out := body("POST", "/api/decisions/forget", string(idJSON), 200)
	if !strings.Contains(out, `"remains_on_nntp":true`) || !strings.Contains(out, "NNTP server still has") {
		t.Fatalf("forget response does not say what remains: %s", out)
	}
	if strings.Contains(body("GET", "/api/state", "", 200), art.ID) {
		t.Fatal("forgotten decision still in state")
	}
	body("GET", "/api/export?id="+url.QueryEscape(art.ID), "", 404)
	body("POST", "/api/decisions/forget", string(idJSON), 404)
	if !strings.Contains(body("GET", "/api/decisions/hidden", "", 200), "Data routes") {
		t.Fatal("hidden list missing the decision")
	}
	body("POST", "/api/decisions/restore", string(idJSON), 200)
	body("POST", "/api/decisions/restore", string(idJSON), 404)

	if !strings.Contains(body("GET", "/api/settings/retention", "", 200), `"source_retention_days":0`) {
		t.Fatal("retention should default to keep forever")
	}
	body("POST", "/api/settings/retention", `{"source_retention_days":-3}`, 400)
	if !strings.Contains(body("POST", "/api/settings/retention", `{"source_retention_days":30}`, 200), `"source_retention_days":30`) {
		t.Fatal("retention not saved")
	}
}
