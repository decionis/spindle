package web_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const restartedText = "The gateway restarted; this share has ended."

// N2: share state is in memory, so a restart loses the share. A viewer who
// comes back with its old session reads an ended event with a clear reason,
// not a 403.
func TestViewerReconnectingAfterARestartReadsAnEndedEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shares.json")
	e := newShareEnv(t, shareOpts{sharesPath: path})
	id := e.create()
	v := e.viewer(id)
	live := e.watch(v, id)
	if _, ok := live.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}

	e.restart()

	// The owner's routes no longer know the share.
	if resp, _ := e.json(e.owner, "GET", "/api/shares/"+id, nil); resp.StatusCode != 404 {
		t.Fatalf("status of the lost share: %d", resp.StatusCode)
	}
	// The viewer reconnects with the cookie it already has.
	s := e.watch(v, id)
	ev, ok := s.next(t, 2*time.Second)
	if !ok || ev.Kind != "ended" || ev.Reason != restartedText {
		t.Fatalf("first event after the restart = %+v (ok=%v), want ended %q", ev, ok, restartedText)
	}
	s.drain(t)
	// It is the same answer on every further try, so a retrying page settles.
	again := e.watch(v, id)
	if ev, ok := again.next(t, 2*time.Second); !ok || ev.Reason != restartedText {
		t.Fatalf("second try = %+v", ev)
	}
}

// The record holds hashes of session tokens and share ids, never a token, a
// link code or a share's content, and only the owner's account can read it.
func TestRestartRecordHoldsNoSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shares.json")
	e := newShareEnv(t, shareOpts{sharesPath: path})
	id := e.create()
	code := e.link(id)
	resp, _ := e.redeem(code)
	var token string
	for _, c := range resp.Cookies() {
		if strings.Contains(c.Name, "viewer") {
			token = c.Value
		}
	}
	if token == "" {
		t.Fatal("no viewer cookie")
	}
	if resp, _ := e.output(id, []byte("SECRET-OUTPUT\r\n")); resp.StatusCode != 204 {
		t.Fatalf("output: %d", resp.StatusCode)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no record file: %v", err)
	}
	for _, secret := range []string{token, code, "SECRET-OUTPUT"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("the record contains %q:\n%s", secret, data)
		}
	}
	if !strings.Contains(string(data), id) {
		t.Fatalf("the record does not name the share:\n%s", data)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("record mode: %v %v", info, err)
	}
}

// The ended answer reveals nothing about which shares exist: it needs a session
// token the old process issued for exactly that share id. Everything else gets
// the 403 it always got, and the 403 is the same whether or not the id exists.
func TestRestartAnswerDoesNotRevealWhichShareIDsExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shares.json")
	e := newShareEnv(t, shareOpts{sharesPath: path})
	old := e.create()
	v := e.viewer(old)
	e.json(e.owner, "POST", "/api/shares/"+old+"/stop", nil)
	// Wait for the first share to be fully gone before the next one starts.
	var other string
	deadline := time.Now().Add(5 * time.Second)
	for other == "" && time.Now().Before(deadline) {
		resp, out := e.json(e.owner, "POST", "/api/shares", map[string]int{"cols": 80, "rows": 24})
		if resp.StatusCode == 201 {
			other, _ = out["id"].(string)
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if other == "" {
		t.Fatal("second share did not start")
	}
	e.t.Cleanup(func() { e.json(e.owner, "POST", "/api/shares/"+other+"/stop", nil) })
	e.restart()
	now := e.create() // a share that exists in the new process

	probe := func(name string, a actor, id string) (int, string) {
		t.Helper()
		resp, body := e.do(a, "GET", "/api/shares/"+id+"/watch", nil, "")
		return resp.StatusCode, string(body)
	}
	bogus := actor{cookies: v.cookies}
	bogus.cookies = []*http.Cookie{{Name: v.cookies[0].Name, Value: strings.Repeat("ab", 32)}}
	noCookie := actor{}
	var seen []string
	for name, c := range map[string]struct {
		a  actor
		id string
	}{
		"bad cookie, share that exists now":          {bogus, now},
		"bad cookie, share that never existed":       {bogus, strings.Repeat("0", 32)},
		"no cookie, share that exists now":           {noCookie, now},
		"no cookie, share that never existed":        {noCookie, strings.Repeat("0", 32)},
		"old viewer's cookie, another share's id":    {v, other},
		"old viewer's cookie, share that exists now": {v, now},
		"old viewer's cookie, share that never was":  {v, strings.Repeat("1", 32)},
	} {
		status, body := probe(name, c.a, c.id)
		if status != 403 {
			t.Errorf("%s: status %d %s", name, status, body)
		}
		seen = append(seen, body)
	}
	for _, body := range seen[1:] {
		if body != seen[0] {
			t.Errorf("refusals differ:\n%s\n%s", seen[0], body)
		}
	}
	// The one that matches gets the ended event.
	if status, body := probe("old viewer, old share", v, old); status != 200 || !strings.Contains(body, restartedText) {
		t.Errorf("old viewer, old share: %d %s", status, body)
	}
}

// The viewer session lasts 10 minutes, and so does its record.
func TestRestartRecordExpiresWithTheSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shares.json")
	e := newShareEnv(t, shareOpts{sharesPath: path})
	id := e.create()
	v := e.viewer(id)
	e.restart()
	e.now.Add(11 * time.Minute)
	if _, err := e.watchErr(v, id); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("an expired session after a restart: %v", err)
	}
}
