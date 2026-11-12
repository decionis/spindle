package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/web"
)

func TestHostedOwnerAndOneUseDeviceJourney(t *testing.T) {
	_, w := openTestServer(t)
	ctx := context.Background()
	m, err := w.Send(ctx, "A private source", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	a, err := w.Resurrect(ctx, domain.NewID(), []string{m.ID}, "Selected private thread", "Only this thread is shared.")
	if err != nil {
		t.Fatal(err)
	}
	other, err := w.Resurrect(ctx, domain.NewID(), []string{m.ID}, "Unrelated private thread", "Must not reach the phone.")
	if err != nil {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 12, 8))); err != nil {
		t.Fatal(err)
	}
	asset, err := w.AddAttachment(t.Context(), bytes.NewReader(picture.Bytes()), "private.png", "Private thread diagram", "", "image/png")
	if err != nil {
		t.Fatal(err)
	}
	attached, err := w.Reply(t.Context(), a.ID, "The image belongs to this thread.", domain.NewID(), asset)
	if err != nil {
		t.Fatal(err)
	}
	handoff, _ := w.Handoff(a.ID)
	otherHandoff, _ := w.Handoff(other.ID)
	srv := httptest.NewUnstartedServer(nil)
	ownerToken := strings.Repeat("owner-access-token-", 3)
	config := web.Config{PublicURL: "https://" + srv.Listener.Addr().String(), OwnerToken: ownerToken, SessionsPath: filepath.Join(t.TempDir(), "sessions.json")}
	handler, err := web.NewHandler(w, config)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = handler
	srv.StartTLS()
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	request := func(method, path string, body any, cookie *http.Cookie, headers map[string]string, want int) (*http.Response, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		r, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Spindle-Client", "1")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		if want != 0 && response.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, response.StatusCode, want, data)
		}
		var result map[string]any
		_ = json.Unmarshal(data, &result)
		return response, result
	}
	for _, path := range []string{"/api/state", "/api/events", "/api/export?id=" + url.QueryEscape(a.ID), "/api/handoff?ticket=" + handoff.ID} {
		request("GET", path, nil, nil, nil, 401)
	}
	request("GET", "/app", nil, nil, nil, 303)
	request("POST", "/api/login", map[string]string{"token": "incorrect"}, nil, nil, 401)
	response, login := request("POST", "/api/login", map[string]string{"token": ownerToken}, nil, nil, 200)
	owner := response.Cookies()[0]
	if !owner.Secure || !owner.HttpOnly || owner.SameSite != http.SameSiteStrictMode || owner.Path != "/" {
		t.Fatal("unsafe session cookie")
	}
	ownerHeaders := map[string]string{"X-Spindle-CSRF": login["csrf"].(string)}
	request("GET", "/api/state", nil, owner, nil, 200)
	request("POST", "/api/messages", map[string]string{"text": "denied", "request_id": domain.NewID()}, owner, nil, 403)
	request("GET", "/api/state", nil, owner, map[string]string{"Origin": "https://foreign.invalid"}, 403)
	_, link := request("POST", "/api/device-links", map[string]string{"ticket_id": handoff.ID}, owner, ownerHeaders, 200)
	u, _ := url.Parse(link["url"].(string))
	if u.RawQuery != "" || !strings.HasPrefix(u.Fragment, "pair=") {
		t.Fatal("pairing credential must only appear in the fragment")
	}
	code := strings.TrimPrefix(u.Fragment, "pair=")
	response, paired := request("POST", "/api/device-session", map[string]string{"code": code}, nil, nil, 200)
	device := response.Cookies()[0]
	deviceHeaders := map[string]string{"X-Spindle-CSRF": paired["csrf"].(string), "X-Spindle-Device": "1"}
	if device.Name == owner.Name || paired["ticket_id"] != handoff.ID {
		t.Fatal("owner and scoped device sessions were mixed")
	}
	request("POST", "/api/device-session", map[string]string{"code": code}, nil, nil, 410)
	for _, path := range []string{"/api/state", "/api/events", "/api/export?id=" + url.QueryEscape(other.ID), "/api/handoff?ticket=" + otherHandoff.ID} {
		request("GET", path, nil, device, deviceHeaders, 403)
	}
	request("POST", "/api/handoff", map[string]string{"thread_id": other.ID}, device, deviceHeaders, 403)
	mediaPath := "/api/handoff/media/preview?" + url.Values{"ticket": {handoff.ID}, "article": {attached.ID}, "asset": {asset.AssetID}, "mode": {"ascii"}}.Encode()
	request("GET", mediaPath, nil, device, deviceHeaders, 200)
	request("GET", "/api/media/original?asset="+asset.AssetID, nil, device, deviceHeaders, 403)
	request("POST", "/api/media", nil, device, deviceHeaders, 403)
	request("GET", "/api/handoff/media/original?"+url.Values{"ticket": {handoff.ID}, "article": {other.ID}, "asset": {asset.AssetID}}.Encode(), nil, device, deviceHeaders, 404)
	request("GET", "/api/handoff/media/preview?"+url.Values{"ticket": {otherHandoff.ID}, "article": {attached.ID}, "asset": {asset.AssetID}}.Encode(), nil, device, deviceHeaders, 403)
	_, phone := request("GET", "/api/handoff?ticket="+handoff.ID, nil, device, deviceHeaders, 200)
	thread := phone["thread"].(map[string]any)
	if thread["root"].(map[string]any)["id"] != a.ID || len(phone) != 3 {
		t.Fatal("phone scope mismatch")
	}
	_, posted := request("POST", "/api/handoff/reply", map[string]string{"ticket_id": handoff.ID, "text": "A scoped phone reply", "request_id": domain.NewID()}, device, deviceHeaders, 200)
	if posted["origin"] != "phone" {
		t.Fatal("real device reply is mislabeled as a simulator")
	}
	_, unopened := request("POST", "/api/device-links", map[string]string{"ticket_id": handoff.ID}, owner, ownerHeaders, 200)
	request("POST", "/api/handoff/revoke", map[string]string{"ticket_id": handoff.ID}, owner, ownerHeaders, 200)
	request("GET", "/api/handoff?ticket="+handoff.ID, nil, device, deviceHeaders, 403)
	request("GET", mediaPath, nil, device, deviceHeaders, 403)
	request("POST", "/api/handoff/reply", map[string]string{"ticket_id": handoff.ID, "text": "revoked", "request_id": domain.NewID()}, device, deviceHeaders, 403)
	u, _ = url.Parse(unopened["url"].(string))
	request("POST", "/api/device-session", map[string]string{"code": strings.TrimPrefix(u.Fragment, "pair=")}, nil, nil, 410)
	request("POST", "/api/logout", nil, owner, ownerHeaders, 200)
	request("GET", "/api/state", nil, owner, nil, 401)
	request("GET", "/api/state", nil, nil, map[string]string{"Authorization": "Bearer " + ownerToken}, 200)
	limited := false
	for range 12 {
		response, _ := request("POST", "/api/login", map[string]string{"token": "incorrect"}, nil, nil, 0)
		if response.StatusCode == 429 {
			limited = true
			break
		}
		if response.StatusCode != 401 {
			t.Fatal("unexpected login status", response.StatusCode)
		}
	}
	if !limited {
		t.Fatal("login attempts were not bounded")
	}
}
