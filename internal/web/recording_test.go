package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

const heavyMessage = "This recording is too heavy to play back; record a shorter or quieter session."

// recEnv is a workspace on lab servers with a handler built from config.
type recEnv struct {
	srv *httptest.Server
	w   *workspace.Workspace
	dir string
}

func openRecWorkspace(t *testing.T) (*workspace.Workspace, string) {
	t.Helper()
	w, dir, _ := openRecWorkspaceNews(t)
	return w, dir
}

// openRecWorkspaceNews also returns the news fixture, so a test can stop and
// restart it.
func openRecWorkspaceNews(t *testing.T) (*workspace.Workspace, string, *lab.News) {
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
	// Open ties the background reconnect, refresh and retry loop to ctx, so ctx
	// must live as long as the test. Cancel it after w.Close (cleanups run
	// last-in, first-out).
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w, err := workspace.Open(ctx, workspace.Config{WorkspaceID: "rec-web", IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "recweb", Cache: filepath.Join(dir, "ws.json"), Store: filepath.Join(dir, "outbox.db"), Lab: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, dir, news
}

func openRecEnv(t *testing.T, deadline time.Duration) recEnv {
	t.Helper()
	w, dir := openRecWorkspace(t)
	h, err := web.NewHandler(w, web.Config{RecordingDeadline: deadline})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return recEnv{srv, w, dir}
}

// stored counts the files kept in the workspace's private asset directory.
func (e recEnv) stored(t *testing.T) int {
	n := 0
	_ = filepath.Walk(filepath.Join(e.dir, "outbox.db.assets"), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

type ev struct {
	t    float64
	code string
	data string
}

func castFile(t *testing.T, cols, rows int, events ...ev) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := cast.NewWriter(&b, cast.Header{Version: 2, Width: cols, Height: rows, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if err := w.WriteEvent(cast.Event{Time: e.t, Code: e.code, Data: e.data}); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

func normalCast(t *testing.T) []byte {
	return castFile(t, 80, 24, ev{0.1, "o", "$ make\r\n"}, ev{1.0, "o", "ok\r\n"})
}

func postRecording(t *testing.T, base, caption string, body []byte) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest("POST", base+"/api/recordings?caption="+url.QueryEscape(caption), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Spindle-Client", "1")
	req.Header.Set("Content-Type", "application/x-asciicast")
	resp, err := (&http.Client{Timeout: 40 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func getJSON(t *testing.T, target string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

type uploadReply struct {
	domain.MediaRef
	Hits []map[string]any `json:"hits"`
}

func errorText(data []byte) string {
	var m map[string]string
	_ = json.Unmarshal(data, &m)
	return m["error"]
}

type frameSpan struct {
	Text  string         `json:"text"`
	Attrs []string       `json:"attrs"`
	FG    map[string]any `json:"fg"`
	BG    map[string]any `json:"bg"`
}
type framesReply struct {
	Frames []struct {
		MS    int           `json:"ms"`
		Cols  int           `json:"cols"`
		Rows  int           `json:"rows"`
		Lines [][]frameSpan `json:"lines"`
	} `json:"frames"`
}

func TestRecordingUploadReturnsRefAndScanHits(t *testing.T) {
	e := openRecEnv(t, 0)
	// Built at runtime so no secret-looking literal is in the source.
	header := "-----BEGIN " + "RSA PRIVATE" + " KEY-----"
	body := castFile(t, 80, 24, ev{0.2, "o", "$ cat key\r\n"}, ev{0.8, "o", header + "\r\nMIIB\r\n"})
	resp, data := postRecording(t, e.srv.URL, "Leaky session", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, data)
	}
	var out uploadReply
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !out.IsRecording() || out.AltText != "Leaky session" || out.Cols != 80 || out.Bytes != int64(len(body)) {
		t.Fatalf("unexpected ref %+v", out.MediaRef)
	}
	if len(out.Hits) == 0 {
		t.Fatalf("no hits returned: %s", data)
	}
	for _, h := range out.Hits {
		for k := range h {
			if k != "time_ms" && k != "line" && k != "rule" {
				t.Fatalf("hit exposes %q; only time, line and rule are allowed", k)
			}
		}
	}
	if strings.Contains(string(data), "MIIB") || strings.Contains(string(data), header) {
		t.Fatal("response contains the matched value")
	}
	if e.stored(t) == 0 {
		t.Fatal("recording was not stored")
	}
}

func TestRecordingUploadRejectsBadInputAndStoresNothing(t *testing.T) {
	e := openRecEnv(t, 0)
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewGray(image.Rect(0, 0, 4, 4)))
	input := []byte(`{"version":2,"width":80,"height":24,"timestamp":1}` + "\n" + `[0.5,"i","secret typed"]` + "\n")
	for name, body := range map[string][]byte{"input event": input, "invalid json": []byte("{not json"), "png": pic.Bytes(), "empty": nil} {
		resp, data := postRecording(t, e.srv.URL, "Bad", body)
		if resp.StatusCode != 400 {
			t.Fatalf("%s: status %d: %s", name, resp.StatusCode, data)
		}
	}
	resp, data := postRecording(t, e.srv.URL, "", normalCast(t))
	if resp.StatusCode != 400 {
		t.Fatalf("missing caption: status %d: %s", resp.StatusCode, data)
	}
	resp, data = postRecording(t, e.srv.URL, "Too big", bytes.Repeat([]byte("x"), cast.MaxFileBytes+10))
	if resp.StatusCode != 413 {
		t.Fatalf("oversized: status %d: %s", resp.StatusCode, data)
	}
	if n := e.stored(t); n != 0 {
		t.Fatalf("%d files stored after rejected uploads", n)
	}
}

// heavyCast is a recording of only line feeds that fills the 2 MiB budget as
// far as JSON escaping allows (each line feed is two bytes in the file).
func heavyCast(t *testing.T) []byte {
	t.Helper()
	chunk := strings.Repeat("\n", 32*1024)
	var events []ev
	for i := 0; i < 32; i++ {
		events = append(events, ev{float64(i) / 10, "o", chunk})
	}
	body := castFile(t, 300, 100, events...)
	if len(body) < 2<<20-(128<<10) || len(body) > cast.MaxFileBytes {
		t.Fatalf("heavy recording is %d bytes", len(body))
	}
	return body
}

func TestHeavyRecordingIsRefusedWithShortDeadline(t *testing.T) {
	e := openRecEnv(t, 500*time.Millisecond)
	start := time.Now()
	resp, data := postRecording(t, e.srv.URL, "Heavy", heavyCast(t))
	if resp.StatusCode != 422 || errorText(data) != heavyMessage {
		t.Fatalf("status %d: %s", resp.StatusCode, data)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("refusal took %s", time.Since(start))
	}
	if n := e.stored(t); n != 0 {
		t.Fatalf("%d files stored for a refused recording", n)
	}
	if resp, data := postRecording(t, e.srv.URL, "Normal", normalCast(t)); resp.StatusCode != 201 {
		t.Fatalf("normal recording after a refusal: %d %s", resp.StatusCode, data)
	}
}

func TestHeavyRecordingIsRefusedAtTenSeconds(t *testing.T) {
	if testing.Short() {
		t.Skip("uses the real 10 s render deadline")
	}
	e := openRecEnv(t, 0) // zero selects the design default of 10 s
	start := time.Now()
	resp, data := postRecording(t, e.srv.URL, "Heavy", heavyCast(t))
	elapsed := time.Since(start)
	if resp.StatusCode != 422 || errorText(data) != heavyMessage {
		t.Fatalf("status %d after %s: %s", resp.StatusCode, elapsed, data)
	}
	if elapsed < 9*time.Second || elapsed > 14*time.Second {
		t.Fatalf("refused after %s, want about 10 s", elapsed)
	}
	if n := e.stored(t); n != 0 {
		t.Fatalf("%d files stored for a refused recording", n)
	}
	// The abandoned render must give its worker back soon after the deadline.
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, data := postRecording(t, e.srv.URL, "Normal", normalCast(t))
		if resp.StatusCode == 201 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("workers stayed busy: %d %s", resp.StatusCode, data)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func uploadOK(t *testing.T, base string, body []byte) domain.MediaRef {
	t.Helper()
	resp, data := postRecording(t, base, "Session", body)
	if resp.StatusCode != 201 {
		t.Fatalf("upload: %d %s", resp.StatusCode, data)
	}
	var out uploadReply
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out.MediaRef
}

func TestRecordingFramesAreJSONTextOnly(t *testing.T) {
	e := openRecEnv(t, 0)
	body := castFile(t, 80, 24, ev{0.1, "o", "\x1b[1;31m<script>alert(1)</script>\x1b[0m\r\n"}, ev{0.5, "o", `<img src=x onerror="alert(2)">` + "\r\n"})
	ref := uploadOK(t, e.srv.URL, body)
	resp, data := getJSON(t, e.srv.URL+"/api/recordings/frames?from=0&to=1000&asset="+ref.AssetID)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, data)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type %q", ct)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	var out framesReply
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Frames) < 2 || len(out.Frames) > 600 {
		t.Fatalf("%d frames", len(out.Frames))
	}
	for i := 1; i < len(out.Frames); i++ {
		if out.Frames[i].MS-out.Frames[i-1].MS > 250 {
			t.Fatalf("frames %d and %d are %d ms apart", i-1, i, out.Frames[i].MS-out.Frames[i-1].MS)
		}
	}
	var script, img, bold bool
	last := out.Frames[len(out.Frames)-1]
	for _, line := range last.Lines {
		for _, s := range line {
			script = script || strings.Contains(s.Text, "<script>alert(1)</script>")
			img = img || strings.Contains(s.Text, `<img src=x onerror="alert(2)">`)
			for _, a := range s.Attrs {
				bold = bold || a == "bold"
			}
		}
	}
	if !script || !img || !bold {
		t.Fatalf("script=%v img=%v bold=%v in %s", script, img, bold, data)
	}
	// The first frame (before any event after 0.1 s) must not show the later text.
	if strings.Contains(string(mustJSON(out.Frames[0])), "onerror") {
		t.Fatal("frame at from=0 already shows output from 500 ms")
	}
	// Only the allowlisted keys are present in a span.
	var raw struct {
		Frames []struct {
			Lines [][]map[string]any `json:"lines"`
		} `json:"frames"`
	}
	_ = json.Unmarshal(data, &raw)
	for _, f := range raw.Frames {
		for _, l := range f.Lines {
			for _, s := range l {
				for k := range s {
					if k != "text" && k != "attrs" && k != "fg" && k != "bg" {
						t.Fatalf("unexpected span key %q", k)
					}
				}
			}
		}
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestRecordingFramesWindowBoundsAndKinds(t *testing.T) {
	e := openRecEnv(t, 0)
	ref := uploadOK(t, e.srv.URL, normalCast(t))
	base := e.srv.URL + "/api/recordings/frames?asset=" + ref.AssetID
	for name, q := range map[string]string{
		"over 60 s":       "&from=0&to=60001",
		"from after to":   "&from=2000&to=1000",
		"negative":        "&from=-5&to=100",
		"not a number":    "&from=a&to=100",
		"shifted over 60": "&from=10000&to=70001",
	} {
		if resp, data := getJSON(t, base+q); resp.StatusCode != 400 {
			t.Fatalf("%s: %d %s", name, resp.StatusCode, data)
		}
	}
	if resp, data := getJSON(t, base+"&from=0&to=60000"); resp.StatusCode != 200 {
		t.Fatalf("exactly 60 s: %d %s", resp.StatusCode, data)
	} else {
		var out framesReply
		_ = json.Unmarshal(data, &out)
		if len(out.Frames) == 0 || len(out.Frames) > 600 {
			t.Fatalf("%d frames", len(out.Frames))
		}
	}
	if resp, _ := getJSON(t, e.srv.URL+"/api/recordings/frames?asset=nope&from=0&to=10"); resp.StatusCode != 404 {
		t.Fatalf("unknown asset: %d", resp.StatusCode)
	}
	if resp, _ := getJSON(t, e.srv.URL+"/api/recordings/frames?asset="+ref.AssetID+"&article=missing&from=0&to=10"); resp.StatusCode != 404 {
		t.Fatalf("unknown article: %d", resp.StatusCode)
	}
}

func TestRecordingRoutesRefuseImagesAndImageRoutesRefuseRecordings(t *testing.T) {
	e := openRecEnv(t, 0)
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewGray(image.Rect(0, 0, 8, 8)))
	image, err := e.w.AddAttachment(t.Context(), bytes.NewReader(pic.Bytes()), "p.png", "picture", "", "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if resp, data := getJSON(t, e.srv.URL+"/api/recordings/frames?from=0&to=10&asset="+image.AssetID); resp.StatusCode != 400 {
		t.Fatalf("image asset on frames: %d %s", resp.StatusCode, data)
	}
	ref := uploadOK(t, e.srv.URL, normalCast(t))
	for _, route := range []string{"/api/media/preview?asset=", "/api/media/original?asset="} {
		resp, data := getJSON(t, e.srv.URL+route+ref.AssetID)
		if resp.StatusCode != 400 {
			t.Fatalf("%s: %d %s", route, resp.StatusCode, data)
		}
	}
}

func TestRecordingFramesFromArticleScope(t *testing.T) {
	e := openRecEnv(t, 0)
	ref := uploadOK(t, e.srv.URL, normalCast(t))
	ctx := t.Context()
	m, err := e.w.Send(ctx, "source", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.w.Resurrect(ctx, domain.NewID(), []string{m.ID}, "Decision with recording", "Body.", workspace.ResurrectionOptions{Attachments: []domain.MediaRef{ref}})
	if err != nil {
		t.Fatal(err)
	}
	resp, data := getJSON(t, e.srv.URL+"/api/recordings/frames?from=0&to=500&asset="+ref.AssetID+"&article="+url.QueryEscape(a.ID))
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, data)
	}
	// An article that does not carry the asset must not resolve it.
	other, err := e.w.Resurrect(ctx, domain.NewID(), []string{m.ID}, "No recording", "Body.")
	if err != nil {
		t.Fatal(err)
	}
	if resp, _ := getJSON(t, e.srv.URL+"/api/recordings/frames?from=0&to=500&asset="+ref.AssetID+"&article="+url.QueryEscape(other.ID)); resp.StatusCode != 404 {
		t.Fatalf("other article: %d", resp.StatusCode)
	}
}

func TestRecordingRoutesInHostedMode(t *testing.T) {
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
	file := normalCast(t)
	upload := "/api/recordings?caption=Hosted"
	if resp, _ := do("POST", upload, file, nil, nil); resp.StatusCode != 401 {
		t.Fatalf("anonymous upload: %d", resp.StatusCode)
	}
	if resp, _ := do("GET", "/api/recordings/frames?asset=x&from=0&to=1", nil, nil, nil); resp.StatusCode != 401 {
		t.Fatalf("anonymous frames: %d", resp.StatusCode)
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
	if resp, _ := do("POST", upload, file, owner, nil); resp.StatusCode != 403 {
		t.Fatalf("owner without CSRF: %d", resp.StatusCode)
	}
	resp, data = do("POST", upload, file, owner, csrf)
	if resp.StatusCode != 201 {
		t.Fatalf("owner upload: %d %s", resp.StatusCode, data)
	}
	var ref domain.MediaRef
	_ = json.Unmarshal(data, &ref)
	if resp, data := do("GET", "/api/recordings/frames?from=0&to=500&asset="+ref.AssetID, nil, owner, nil); resp.StatusCode != 200 {
		t.Fatalf("owner frames: %d %s", resp.StatusCode, data)
	}

	// A device session paired to a handoff must be refused on both routes.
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
	if resp, _ := do("POST", upload, file, device, dh); resp.StatusCode != 403 {
		t.Fatalf("device upload: %d", resp.StatusCode)
	}
	if resp, _ := do("GET", "/api/recordings/frames?from=0&to=500&asset="+ref.AssetID, nil, device, dh); resp.StatusCode != 403 {
		t.Fatalf("device frames: %d", resp.StatusCode)
	}
}

func TestRecordingWorkspaceQueuedDecisionIsPostedOnceByBackgroundLoop(t *testing.T) {
	w, dir, news := openRecWorkspaceNews(t)
	newsPath := filepath.Join(dir, "news.json")
	addr := strings.TrimPrefix(news.Endpoint(), "nntp://")
	m, err := w.Send(t.Context(), "source for the loop test", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	news.Close()
	deadline := time.Now().Add(10 * time.Second)
	for w.Snapshot().NNTPOnline {
		if time.Now().After(deadline) {
			t.Fatal("NNTP still online after the news fixture stopped")
		}
		_ = w.Refresh(context.Background())
		time.Sleep(25 * time.Millisecond)
	}
	art, err := w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Queued decision", "Saved while the archive was down.")
	var queued *workspace.QueuedError
	if !errors.As(err, &queued) {
		t.Fatalf("want QueuedError while NNTP is down, got %v", err)
	}
	news2, err := lab.StartNewsAt(newsPath, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(news2.Close)
	count := func() int {
		list, err := (wire.NNTP{Endpoint: news2.Endpoint()}).Articles(context.Background())
		if err != nil {
			return -1
		}
		n := 0
		for _, a := range list {
			if a.ID == art.ID {
				n++
			}
		}
		return n
	}
	for deadline := time.Now().Add(10 * time.Second); count() != 1 || len(w.Snapshot().Pending) != 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("background loop did not post the queued decision: copies=%d pending=%d", count(), len(w.Snapshot().Pending))
		}
	}
	if n := count(); n != 1 {
		t.Fatalf("want exactly one article, got %d", n)
	}
}
