package web_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/workspace"
)

// deviceEnv is a hosted gateway with an owner and a device paired to the
// handoff of one thread that carries a recording.
type deviceEnv struct {
	srv      *httptest.Server
	w        *workspace.Workspace
	owner    *http.Cookie
	ownerH   map[string]string
	device   *http.Cookie
	deviceH  map[string]string
	handoff  domain.Handoff
	article  domain.Article  // the handed-off thread's root, carries ref
	ref      domain.MediaRef // the recording in the handed-off thread
	other    domain.Article  // another thread, carries otherRef
	otherRef domain.MediaRef
	loose    domain.MediaRef // uploaded but attached to nothing
}

func (e *deviceEnv) do(method, path string, cookie *http.Cookie, headers map[string]string) (*http.Response, []byte) {
	r, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(nil))
	r.Header.Set("X-Spindle-Client", "1")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	client := e.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(r)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func (e *deviceEnv) post(path string, body any, cookie *http.Cookie, headers map[string]string) (*http.Response, []byte) {
	raw, _ := json.Marshal(body)
	r, _ := http.NewRequest("POST", e.srv.URL+path, bytes.NewReader(raw))
	r.Header.Set("X-Spindle-Client", "1")
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	resp, err := e.srv.Client().Do(r)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func (e *deviceEnv) pair(t *testing.T, ticket string) (*http.Cookie, map[string]string) {
	t.Helper()
	resp, data := e.post("/api/device-links", map[string]string{"ticket_id": ticket}, e.owner, e.ownerH)
	if resp.StatusCode != 200 {
		t.Fatalf("device link: %d %s", resp.StatusCode, data)
	}
	var link map[string]any
	_ = json.Unmarshal(data, &link)
	u, _ := url.Parse(link["url"].(string))
	resp, data = e.post("/api/device-session", map[string]string{"code": strings.TrimPrefix(u.Fragment, "pair=")}, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("device session: %d %s", resp.StatusCode, data)
	}
	var paired map[string]any
	_ = json.Unmarshal(data, &paired)
	return resp.Cookies()[0], map[string]string{"X-Spindle-CSRF": paired["csrf"].(string), "X-Spindle-Device": "1"}
}

func openDeviceEnv(t *testing.T) *deviceEnv {
	t.Helper()
	w, _ := openRecWorkspace(t)
	srv := httptest.NewUnstartedServer(nil)
	token := strings.Repeat("owner-access-token-", 3)
	h, err := web.NewHandler(w, web.Config{PublicURL: "https://" + srv.Listener.Addr().String(), OwnerToken: token, SessionsPath: filepath.Join(t.TempDir(), "sessions.json")})
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	srv.StartTLS()
	t.Cleanup(srv.Close)
	e := &deviceEnv{srv: srv, w: w}

	raw, _ := json.Marshal(map[string]string{"token": token})
	r, _ := http.NewRequest("POST", srv.URL+"/api/login", bytes.NewReader(raw))
	r.Header.Set("X-Spindle-Client", "1")
	r.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var login map[string]string
	_ = json.Unmarshal(data, &login)
	e.owner, e.ownerH = resp.Cookies()[0], map[string]string{"X-Spindle-CSRF": login["csrf"]}

	add := func(caption string) domain.MediaRef {
		ref, err := w.AddRecording(t.Context(), bytes.NewReader(normalCast(t)), caption)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	m, err := w.Send(t.Context(), "A fictional source line", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	e.ref, e.otherRef, e.loose = add("Handed-off run"), add("Other thread run"), add("Owner only run")
	if e.article, err = w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Handed-off thread", "Body.", workspace.ResurrectionOptions{Attachments: []domain.MediaRef{e.ref}}); err != nil {
		t.Fatal(err)
	}
	if e.other, err = w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Other thread", "Body.", workspace.ResurrectionOptions{Attachments: []domain.MediaRef{e.otherRef}}); err != nil {
		t.Fatal(err)
	}
	if e.handoff, err = w.Handoff(e.article.ID); err != nil {
		t.Fatal(err)
	}
	e.device, e.deviceH = e.pair(t, e.handoff.ID)
	return e
}

func (e *deviceEnv) frames(ticket, article, asset, window string) string {
	q := url.Values{"ticket": {ticket}, "article": {article}, "asset": {asset}}
	if window != "" {
		q.Set("from", "0")
		q.Set("to", window)
	}
	return "/api/handoff/recordings/frames?" + q.Encode()
}

func TestDeviceSessionPlaysOnlyTheHandedOffThreadsRecording(t *testing.T) {
	e := openDeviceEnv(t)
	ok := e.frames(e.handoff.ID, e.article.ID, e.ref.AssetID, "500")

	resp, data := e.do("GET", ok, e.device, e.deviceH)
	if resp.StatusCode != 200 {
		t.Fatalf("device frames for its own thread: %d %s", resp.StatusCode, data)
	}
	var out struct {
		AssetID string `json:"asset_id"`
		Frames  []any  `json:"frames"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out.AssetID != e.ref.AssetID || len(out.Frames) == 0 {
		t.Fatalf("no frames: %s", data)
	}
	// The same frames the owner's player gets, and nothing else.
	_, ownerData := e.do("GET", "/api/recordings/frames?from=0&to=500&asset="+e.ref.AssetID+"&article="+url.QueryEscape(e.article.ID), e.owner, nil)
	if !bytes.Equal(data, ownerData) {
		t.Fatalf("device frames differ from owner frames:\n%s\n%s", data, ownerData)
	}
	if bytes.Contains(data, []byte(e.ref.Hash)) || bytes.Contains(data, []byte("asciicast")) || bytes.Contains(data, []byte(`"version"`)) {
		t.Fatalf("response carries recording metadata or bytes: %s", data)
	}
	// The window bound still applies.
	if resp, _ := e.do("GET", e.frames(e.handoff.ID, e.article.ID, e.ref.AssetID, "60001"), e.device, e.deviceH); resp.StatusCode != 400 {
		t.Fatalf("window over 60 s: %d", resp.StatusCode)
	}

	for name, c := range map[string]struct {
		path   string
		cookie *http.Cookie
		h      map[string]string
		want   int
	}{
		"another thread's recording, its article": {e.frames(e.handoff.ID, e.other.ID, e.otherRef.AssetID, "500"), e.device, e.deviceH, 404},
		"another thread's recording, our article": {e.frames(e.handoff.ID, e.article.ID, e.otherRef.AssetID, "500"), e.device, e.deviceH, 404},
		"owner-only recording, our article":       {e.frames(e.handoff.ID, e.article.ID, e.loose.AssetID, "500"), e.device, e.deviceH, 404},
		"owner-only recording, no article":        {e.frames(e.handoff.ID, "", e.loose.AssetID, "500"), e.device, e.deviceH, 404},
		"another handoff's ticket on this device": {e.frames(e.other.ID, e.other.ID, e.otherRef.AssetID, "500"), e.device, e.deviceH, 403},
		"no ticket":                         {e.frames("", e.article.ID, e.ref.AssetID, "500"), e.device, e.deviceH, 403},
		"no session":                        {ok, nil, nil, 401},
		"owner route with a device session": {"/api/recordings/frames?from=0&to=500&asset=" + e.ref.AssetID + "&article=" + url.QueryEscape(e.article.ID), e.device, e.deviceH, 403},
		"owner route with a device session, no thing": {"/api/recordings/frames?from=0&to=500&asset=" + e.loose.AssetID, e.device, e.deviceH, 403},
	} {
		if resp, data := e.do("GET", c.path, c.cookie, c.h); resp.StatusCode != c.want {
			t.Errorf("%s: %d %s, want %d", name, resp.StatusCode, data, c.want)
		}
	}

	// A second device paired to the other thread cannot read this thread's
	// recording, and the first cannot read the second's.
	otherHandoff, err := e.w.Handoff(e.other.ID)
	if err != nil {
		t.Fatal(err)
	}
	cookie2, h2 := e.pair(t, otherHandoff.ID)
	if resp, _ := e.do("GET", e.frames(e.handoff.ID, e.article.ID, e.ref.AssetID, "500"), cookie2, h2); resp.StatusCode != 403 {
		t.Errorf("second device, first ticket: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", e.frames(otherHandoff.ID, e.article.ID, e.ref.AssetID, "500"), cookie2, h2); resp.StatusCode != 404 {
		t.Errorf("second device, first thread's recording: %d", resp.StatusCode)
	}

	// Revoking the handoff closes the route.
	if err := e.w.Revoke(e.handoff.ID); err != nil {
		t.Fatal(err)
	}
	if resp, _ := e.do("GET", ok, e.device, e.deviceH); resp.StatusCode != 403 {
		t.Errorf("revoked handoff: %d", resp.StatusCode)
	}
}
