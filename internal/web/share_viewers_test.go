package web_test

import (
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

const removedText = "The owner removed you from this share."

// viewerList reads the viewers array of the owner's share status.
func (e *shareEnv) viewerList(id string) []map[string]any {
	e.t.Helper()
	raw, _ := e.status(id)["viewers"].([]any)
	out := []map[string]any{}
	for _, v := range raw {
		out = append(out, v.(map[string]any))
	}
	return out
}

// viewerID is the id of the i-th viewer in joining order.
func (e *shareEnv) viewerID(id string, i int) string {
	e.t.Helper()
	list := e.viewerList(id)
	if i >= len(list) {
		e.t.Fatalf("viewer %d is not listed: %v", i, list)
	}
	vid, _ := list[i]["id"].(string)
	return vid
}

func (e *shareEnv) removeViewer(id, vid string) (*http.Response, map[string]any) {
	e.t.Helper()
	return e.json(e.owner, "POST", "/api/shares/"+id+"/viewers/"+vid+"/remove", nil)
}

func keysOf(m map[string]any) []string {
	var k []string
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

// N3: the owner sees each viewer as an opaque id with the time it joined, and
// nothing that identifies the person behind it.
func TestViewerListHasOpaqueIDsAndJoinTimeOnly(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	if got := e.viewerList(id); len(got) != 0 {
		t.Fatalf("viewers before anyone joined: %v", got)
	}
	a, b := e.viewer(id), e.viewer(id)
	sa, sb := e.watch(a, id), e.watch(b, id)
	for _, s := range []*stream{sa, sb} {
		if _, ok := s.next(t, 2*time.Second); !ok {
			t.Fatal("no first frame")
		}
	}
	e.waitAudience(id, 2)
	list := e.viewerList(id)
	if len(list) != 2 {
		t.Fatalf("viewers = %v", list)
	}
	ids := map[string]bool{}
	for _, v := range list {
		if got := keysOf(v); strings.Join(got, ",") != "id,joined,joined_ms,watching" {
			t.Errorf("a viewer has keys %v; want id, joined, joined_ms, watching and no address or agent", got)
		}
		vid, _ := v["id"].(string)
		if !regexp.MustCompile(`^[0-9a-f]{16,64}$`).MatchString(vid) {
			t.Errorf("viewer id %q is not an opaque hex id", vid)
		}
		for _, c := range append(a.cookies, b.cookies...) {
			if strings.Contains(vid, c.Value) || strings.Contains(c.Value, vid) {
				t.Errorf("viewer id %q is built from a session token", vid)
			}
		}
		ids[vid] = true
		if _, err := time.Parse(time.RFC3339Nano, v["joined"].(string)); err != nil {
			t.Errorf("joined: %v", err)
		}
		if v["watching"] != true {
			t.Errorf("watching = %v", v["watching"])
		}
	}
	if len(ids) != 2 {
		t.Fatalf("ids repeat: %v", list)
	}
	// Nothing from the request leaks into the reply, whatever the viewer sent.
	r := e.request(a, "GET", "/api/shares/"+id+"/watch", nil, "")
	r.Header.Set("User-Agent", "SECRET-AGENT/9")
	r.Header.Set("X-Forwarded-For", "203.0.113.77")
	ctxResp, err := e.client.Do(r)
	if err == nil {
		ctxResp.Body.Close()
	}
	_, data := e.do(e.owner, "GET", "/api/shares/"+id, nil, "")
	for _, secret := range []string{"SECRET-AGENT", "203.0.113.77", "127.0.0.1"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("the status reply contains %q: %s", secret, data)
		}
	}
}

func TestOwnerRemovesOneViewerAndTheOthersKeepWatching(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	a, b, c := e.viewer(id), e.viewer(id), e.viewer(id)
	sa, sb, sc := e.watch(a, id), e.watch(b, id), e.watch(c, id)
	for _, s := range []*stream{sa, sb, sc} {
		if _, ok := s.next(t, 2*time.Second); !ok {
			t.Fatal("no first frame")
		}
	}
	e.waitAudience(id, 3)

	// The list is in joining order, so the second entry is b.
	list := e.viewerList(id)
	if len(list) != 3 {
		t.Fatalf("viewers = %v", list)
	}
	victim := e.viewerID(id, 1)

	began := time.Now()
	resp, out := e.removeViewer(id, victim)
	if resp.StatusCode != 200 || out["removed"] != true {
		t.Fatalf("remove: %d %v", resp.StatusCode, out)
	}
	ev, ok := sb.next(t, time.Second)
	if !ok || ev.Kind != "ended" || ev.Reason != removedText {
		t.Fatalf("removed viewer got %+v (ok=%v), want ended %q", ev, ok, removedText)
	}
	if !strings.Contains(string(ev.Raw["ended"]), `"viewer_only":true`) {
		t.Errorf("a removed viewer must be told the share goes on: %s", ev.Raw["ended"])
	}
	still := []*stream{sa, sc}
	if d := time.Since(began); d > 1500*time.Millisecond {
		t.Errorf("removal took %v", d)
	}
	sb.drain(t)
	e.waitAudience(id, 2)
	if got := e.viewerList(id); len(got) != 2 {
		t.Fatalf("viewers after removal = %v", got)
	}
	for _, v := range e.viewerList(id) {
		if v["id"] == victim {
			t.Fatal("the removed viewer is still listed")
		}
	}

	// The others keep getting frames.
	if resp, _ := e.output(id, []byte("after the removal\r\n")); resp.StatusCode != 204 {
		t.Fatalf("output: %d", resp.StatusCode)
	}
	for i, s := range still {
		ev := s.until(t, 2*time.Second, func(ev watchEvent) bool { return ev.Kind == "ended" || strings.Contains(ev.Text, "after the removal") })
		if ev.Kind == "ended" {
			t.Fatalf("viewer %d was ended too: %q", i, ev.Reason)
		}
	}
	if st := e.status(id); st["ended"] != false {
		t.Fatalf("share: %v", st)
	}

	// Removing again, or a made-up id, is a plain 404.
	for _, vid := range []string{victim, "0123456789abcdef0123456789abcdef", "x"} {
		if resp, _ := e.removeViewer(id, vid); resp.StatusCode != 404 {
			t.Errorf("remove %q again: %d", vid, resp.StatusCode)
		}
	}
	if resp, _ := e.removeViewer(strings.Repeat("0", 32), victim); resp.StatusCode != 404 {
		t.Errorf("remove on a share that does not exist: %d", resp.StatusCode)
	}
}

func TestRemovedViewerCannotComeBackWithTheSameSessionOrLink(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	code := e.link(id)
	resp, _ := e.redeem(code)
	if resp.StatusCode != 200 {
		t.Fatalf("redeem: %d", resp.StatusCode)
	}
	removed := actor{cookies: resp.Cookies()}
	s := e.watch(removed, id)
	if _, ok := s.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}
	other := e.viewer(id)
	so := e.watch(other, id)
	if _, ok := so.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}
	e.waitAudience(id, 2)
	// The list is in joining order: the first entry is the viewer that redeemed first.
	if resp, _ := e.removeViewer(id, e.viewerID(id, 0)); resp.StatusCode != 200 {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	ev, ok := s.next(t, time.Second)
	if !ok || ev.Kind != "ended" || ev.Reason != removedText {
		t.Fatalf("removed viewer got %+v (ok=%v)", ev, ok)
	}
	if ev, ok := so.next(t, 300*time.Millisecond); ok {
		t.Fatalf("the other viewer got %+v", ev)
	}
	gone := removed

	// The same cookie cannot open a stream, whether the page retries at once or later.
	for range 3 {
		if _, err := e.watchErr(gone, id); err == nil || !strings.Contains(err.Error(), "403") {
			t.Fatalf("a removed session reconnected: %v", err)
		}
	}
	// The link it came in is used up, so it cannot be replayed either.
	if resp, out := e.redeem(code); resp.StatusCode != 410 || out["reason"] != "used" {
		t.Fatalf("replaying the link: %d %v", resp.StatusCode, out)
	}
	// The seat is free again for someone with a new link.
	e.waitAudience(id, 1)
	n := e.viewer(id)
	if _, err := e.watchErr(n, id); err != nil {
		t.Fatalf("a new viewer after a removal: %v", err)
	}
}

func TestRemovingAViewerFreesItsSeatAtOnce(t *testing.T) {
	e := newShareEnv(t, shareOpts{})
	id := e.create()
	// Five sessions, none connected yet: each holds a seat.
	for range 5 {
		e.viewer(id)
	}
	if resp, out := e.redeem(e.link(id)); resp.StatusCode != 409 || out["reason"] != "full" {
		t.Fatalf("sixth: %d %v", resp.StatusCode, out)
	}
	list := e.viewerList(id)
	if len(list) != 5 {
		t.Fatalf("viewers = %v", list)
	}
	for _, v := range list {
		if v["watching"] != false {
			t.Errorf("a viewer that has not connected is watching: %v", v)
		}
	}
	if resp, _ := e.removeViewer(id, list[0]["id"].(string)); resp.StatusCode != 200 {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	if resp, out := e.redeem(e.link(id)); resp.StatusCode != 200 {
		t.Fatalf("a seat should be free: %d %v", resp.StatusCode, out)
	}
}

func TestOnlyTheOwnerCanListOrRemoveViewers(t *testing.T) {
	e := newShareEnv(t, shareOpts{hosted: true})
	id := e.create()
	v := e.viewer(id)
	s := e.watch(v, id)
	if _, ok := s.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}
	e.waitAudience(id, 1)
	vid := e.viewerID(id, 0)
	withCSRF := actor{cookies: v.cookies, headers: map[string]string{"X-Spindle-CSRF": "x"}}
	for name, a := range map[string]actor{"viewer": withCSRF, "anonymous": {}} {
		if resp, _ := e.json(a, "POST", "/api/shares/"+id+"/viewers/"+vid+"/remove", nil); resp.StatusCode != 401 && resp.StatusCode != 403 {
			t.Errorf("%s remove: %d", name, resp.StatusCode)
		}
		resp, data := e.do(a, "GET", "/api/shares/"+id, nil, "")
		if resp.StatusCode != 401 && resp.StatusCode != 403 || strings.Contains(string(data), vid) {
			t.Errorf("%s status: %d %s", name, resp.StatusCode, data)
		}
	}
	if got := e.viewerList(id); len(got) != 1 {
		t.Fatalf("a non-owner changed the audience: %v", got)
	}
}

// After a restart a removed viewer must not be told the gateway restarted: its
// session was revoked, so the record of it is gone too.
func TestRemovedViewerGetsNoRestartMessage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shares.json")
	e := newShareEnv(t, shareOpts{sharesPath: path})
	id := e.create()
	v := e.viewer(id)
	s := e.watch(v, id)
	if _, ok := s.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}
	e.waitAudience(id, 1)
	if resp, _ := e.removeViewer(id, e.viewerID(id, 0)); resp.StatusCode != 200 {
		t.Fatal("remove failed")
	}
	e.restart()
	if _, err := e.watchErr(v, id); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("a removed viewer after a restart: %v", err)
	}
}
