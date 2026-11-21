package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/workspace"
)

type listedRecording struct {
	ID         string           `json:"id"`
	Caption    string           `json:"caption"`
	DurationMS int              `json:"duration_ms"`
	Cols       int              `json:"cols"`
	Rows       int              `json:"rows"`
	Created    time.Time        `json:"created"`
	Hits       []map[string]any `json:"hits"`
	Ref        domain.MediaRef  `json:"ref"`
}

func listRecordings(t *testing.T, base string) []listedRecording {
	t.Helper()
	resp, data := getJSON(t, base+"/api/recordings")
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %s", resp.StatusCode, data)
	}
	var out struct {
		Recordings []listedRecording `json:"recordings"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return out.Recordings
}

func uploadCaption(t *testing.T, base, caption string, body []byte) domain.MediaRef {
	t.Helper()
	resp, data := postRecording(t, base, caption, body)
	if resp.StatusCode != 201 {
		t.Fatalf("upload: %d %s", resp.StatusCode, data)
	}
	var out uploadReply
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out.MediaRef
}

func TestRecordingListIsNewestFirstWithStoredHitsAndExcludesAttached(t *testing.T) {
	e := openRecEnv(t, 0)
	if got := listRecordings(t, e.srv.URL); len(got) != 0 {
		t.Fatalf("empty workspace listed %d recordings", len(got))
	}
	header := "-----BEGIN " + "RSA PRIVATE" + " KEY-----"
	leaky := castFile(t, 80, 24, ev{0.2, "o", "$ cat key\r\n"}, ev{0.8, "o", header + "\r\nMIIB\r\n"})
	first := uploadCaption(t, e.srv.URL, "First", normalCast(t))
	time.Sleep(10 * time.Millisecond)
	second := uploadCaption(t, e.srv.URL, "Second leaky", leaky)
	time.Sleep(10 * time.Millisecond)
	third := uploadCaption(t, e.srv.URL, "Third", castFile(t, 100, 30, ev{0.5, "o", "x"}, ev{2.5, "o", "y"}))

	got := listRecordings(t, e.srv.URL)
	if len(got) != 3 || got[0].ID != third.AssetID || got[1].ID != second.AssetID || got[2].ID != first.AssetID {
		t.Fatalf("not newest first: %+v", got)
	}
	if got[0].Caption != "Third" || got[0].Cols != 100 || got[0].Rows != 30 || got[0].DurationMS != 2500 || got[0].Created.IsZero() {
		t.Fatalf("fields: %+v", got[0])
	}
	if got[0].Ref != third {
		t.Fatal("list did not carry the full reference needed to attach")
	}
	if len(got[1].Hits) == 0 || len(got[0].Hits) != 0 {
		t.Fatalf("hits not stored with the recording: %+v / %+v", got[1].Hits, got[0].Hits)
	}
	for _, h := range got[1].Hits {
		for k := range h {
			if k != "time_ms" && k != "line" && k != "rule" {
				t.Fatalf("hit exposes %q", k)
			}
		}
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "MIIB") || strings.Contains(string(raw), header) {
		t.Fatal("list contains matched text")
	}

	// A recording that a saved decision carries is no longer offered.
	m, _ := e.w.Send(t.Context(), "A source", domain.NewID())
	if _, err := e.w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Thread", "Body.", workspace.ResurrectionOptions{Attachments: []domain.MediaRef{second}}); err != nil {
		t.Fatal(err)
	}
	got = listRecordings(t, e.srv.URL)
	if len(got) != 2 || got[0].ID != third.AssetID || got[1].ID != first.AssetID {
		t.Fatalf("attached recording still listed: %+v", got)
	}
}

func TestRecordingListIsCappedAtFifty(t *testing.T) {
	if testing.Short() {
		t.Skip("uploads 52 recordings")
	}
	e := openRecEnv(t, 0)
	body := normalCast(t)
	for i := 0; i < 52; i++ {
		uploadCaption(t, e.srv.URL, fmt.Sprintf("Take %02d", i), body)
	}
	got := listRecordings(t, e.srv.URL)
	if len(got) != 50 || got[0].Caption != "Take 51" || got[49].Caption != "Take 02" {
		t.Fatalf("%d listed, first %q", len(got), got[0].Caption)
	}
}

func TestRecordingListReadsStoredHitsFromASecondHandler(t *testing.T) {
	e := openRecEnv(t, 0)
	header := "-----BEGIN " + "RSA PRIVATE" + " KEY-----"
	ref := uploadCaption(t, e.srv.URL, "Leaky", castFile(t, 80, 24, ev{0.8, "o", header + "\r\n"}))
	again := listRecordings(t, e.srv.URL)
	if len(again) != 1 || len(again[0].Hits) == 0 || again[0].ID != ref.AssetID {
		t.Fatalf("%+v", again)
	}
	// A second handler on the same workspace reads the stored hits instead
	// of rendering the recording again.
	h, err := web.NewHandler(e.w, web.Config{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if got := listRecordings(t, srv.URL); len(got) != 1 || len(got[0].Hits) == 0 {
		t.Fatalf("hits lost: %+v", got)
	}
}

func TestRecordingListRoutesInHostedMode(t *testing.T) {
	w, _ := openRecWorkspace(t)
	srv := httptest.NewUnstartedServer(nil)
	ownerToken := strings.Repeat("owner-access-token-", 3)
	h, err := web.NewHandler(w, web.Config{PublicURL: "https://" + srv.Listener.Addr().String(), OwnerToken: ownerToken, SessionsPath: filepath.Join(t.TempDir(), "sessions.json")})
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	srv.StartTLS()
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	do := func(method, path string, body []byte, cookie *http.Cookie, headers map[string]string) (*http.Response, []byte) {
		t.Helper()
		r, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		r.Header.Set("X-Spindle-Client", "1")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp, data
	}
	if resp, _ := do("GET", "/api/recordings", nil, nil, nil); resp.StatusCode != 401 {
		t.Fatalf("anonymous list: %d", resp.StatusCode)
	}
	loginBody, _ := json.Marshal(map[string]string{"token": ownerToken})
	resp, data := do("POST", "/api/login", loginBody, nil, map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != 200 {
		t.Fatalf("login: %d %s", resp.StatusCode, data)
	}
	owner := resp.Cookies()[0]
	var login map[string]string
	_ = json.Unmarshal(data, &login)
	csrf := map[string]string{"X-Spindle-CSRF": login["csrf"]}
	if resp, data := do("POST", "/api/recordings?caption="+url.QueryEscape("Hosted"), normalCast(t), owner, csrf); resp.StatusCode != 201 {
		t.Fatalf("owner upload: %d %s", resp.StatusCode, data)
	}
	resp, data = do("GET", "/api/recordings", nil, owner, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(data), "Hosted") {
		t.Fatalf("owner list: %d %s", resp.StatusCode, data)
	}

	m, _ := w.Send(t.Context(), "A private source", domain.NewID())
	a, err := w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Thread", "Body.")
	if err != nil {
		t.Fatal(err)
	}
	handoff, err := w.Handoff(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	linkBody, _ := json.Marshal(map[string]string{"ticket_id": handoff.ID})
	resp, data = do("POST", "/api/device-links", linkBody, owner, map[string]string{"X-Spindle-CSRF": login["csrf"], "Content-Type": "application/json"})
	if resp.StatusCode != 200 {
		t.Fatalf("device link: %d %s", resp.StatusCode, data)
	}
	var link map[string]any
	_ = json.Unmarshal(data, &link)
	u, _ := url.Parse(link["url"].(string))
	codeBody, _ := json.Marshal(map[string]string{"code": strings.TrimPrefix(u.Fragment, "pair=")})
	resp, data = do("POST", "/api/device-session", codeBody, nil, map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != 200 {
		t.Fatalf("device session: %d %s", resp.StatusCode, data)
	}
	device := resp.Cookies()[0]
	var paired map[string]any
	_ = json.Unmarshal(data, &paired)
	dh := map[string]string{"X-Spindle-CSRF": paired["csrf"].(string), "X-Spindle-Device": "1"}
	if resp, _ := do("GET", "/api/recordings", nil, device, dh); resp.StatusCode != 403 {
		t.Fatalf("device list: %d", resp.StatusCode)
	}
}
