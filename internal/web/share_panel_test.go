package web_test

import (
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/hub"
)

// N4: the workspace panel asks one owner route whether a share is active, and
// gets everything it shows (audience, elapsed and remaining time, viewers).
func TestCurrentShareRouteDescribesTheActiveShare(t *testing.T) {
	clk := newHubClock()
	e := newShareEnv(t, shareOpts{clock: clk})
	get := func() map[string]any {
		t.Helper()
		resp, out := e.json(e.owner, "GET", "/api/shares", nil)
		if resp.StatusCode != 200 {
			t.Fatalf("GET /api/shares: %d %v", resp.StatusCode, out)
		}
		return out
	}
	if out := get(); out["active"] != false || len(out) != 1 {
		t.Fatalf("idle: %v", out)
	}
	id := e.create()
	v := e.viewer(id)
	s := e.watch(v, id)
	if _, ok := s.next(t, 2*time.Second); !ok {
		t.Fatal("no first frame")
	}
	e.waitAudience(id, 1)
	clk.Advance(90 * time.Second)
	out := get()
	if out["active"] != true || out["id"] != id || out["audience"].(float64) != 1 {
		t.Fatalf("active: %v", out)
	}
	if got := out["elapsed_ms"].(float64); got != 90_000 {
		t.Errorf("elapsed_ms = %v", got)
	}
	if got, want := out["remaining_ms"].(float64), float64((hub.TimeLimit - 90*time.Second).Milliseconds()); got != want {
		t.Errorf("remaining_ms = %v, want %v", got, want)
	}
	if got := out["viewers"].([]any); len(got) != 1 {
		t.Errorf("viewers = %v", got)
	}
	// The same numbers are on the per-share status.
	if st := e.status(id); st["remaining_ms"] != out["remaining_ms"] {
		t.Errorf("status remaining_ms = %v", st["remaining_ms"])
	}
	e.post(id, "stop", nil)
	if out := get(); out["active"] != false {
		t.Fatalf("after stop: %v", out)
	}
	if st := e.status(id); st["remaining_ms"].(float64) != 0 {
		t.Errorf("an ended share has time left: %v", st["remaining_ms"])
	}
}

func TestCurrentShareRouteIsOwnerOnly(t *testing.T) {
	e := newShareEnv(t, shareOpts{hosted: true})
	id := e.create()
	v := e.viewer(id)
	v.headers = map[string]string{"X-Spindle-CSRF": "x"}
	for name, a := range map[string]actor{"viewer": v, "anonymous": {}} {
		resp, data := e.do(a, "GET", "/api/shares", nil, "")
		if resp.StatusCode != 401 && resp.StatusCode != 403 || strings.Contains(string(data), id) {
			t.Errorf("%s: %d %s", name, resp.StatusCode, data)
		}
	}
}

// N8: a test can shorten the link lifetime. Production keeps 30 minutes.
func TestLinkLifetimeIsThirtyMinutesUnlessATestShortensIt(t *testing.T) {
	expiry := func(e *shareEnv, id string) time.Duration {
		t.Helper()
		resp, out := e.post(id, "links", nil)
		if resp.StatusCode != 200 {
			t.Fatalf("link: %d %v", resp.StatusCode, out)
		}
		at, err := time.Parse(time.RFC3339Nano, out["expires"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return at.Sub(e.now.Now())
	}
	e := newShareEnv(t, shareOpts{})
	if got := expiry(e, e.create()); got != 30*time.Minute {
		t.Fatalf("default lifetime = %v, want 30m", got)
	}

	short := newShareEnv(t, shareOpts{linkTTL: 2 * time.Minute})
	id := short.create()
	if got := expiry(short, id); got != 2*time.Minute {
		t.Fatalf("shortened lifetime = %v, want 2m", got)
	}
	code := short.link(id)
	short.now.Add(2*time.Minute + time.Second)
	if resp, out := short.redeem(code); resp.StatusCode != 410 || out["reason"] != "expired" {
		t.Fatalf("redeeming after the shortened lifetime: %d %v", resp.StatusCode, out)
	}
	// A link made in time still works.
	fresh := short.link(id)
	if resp, out := short.redeem(fresh); resp.StatusCode != 200 {
		t.Fatalf("a fresh link: %d %v", resp.StatusCode, out)
	}

	// A zero or negative value is not a lifetime.
	for _, ttl := range []time.Duration{0, -time.Minute} {
		env := newShareEnv(t, shareOpts{linkTTL: ttl})
		if got := expiry(env, env.create()); got != 30*time.Minute {
			t.Errorf("ttl %v gave %v, want 30m", ttl, got)
		}
	}
}
