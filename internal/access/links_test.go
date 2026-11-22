package access

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *testClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newTestLinks() (*Links, *testClock) {
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	return NewLinks(c.Now), c
}

func admitAll(scope string) (any, error) { return scope, nil }

func TestLinksAreOneUseExpiringAndStoredAsHashes(t *testing.T) {
	l, clk := newTestLinks()
	code, expires, err := l.Issue("share-1", 30*time.Minute, 8)
	if err != nil {
		t.Fatal(err)
	}
	if !expires.Equal(clk.Now().Add(30 * time.Minute)) {
		t.Fatalf("expires %v", expires)
	}
	l.mu.Lock()
	for key := range l.codes {
		if strings.Contains(key, code) || key == code {
			t.Fatal("link code stored in plain text")
		}
	}
	l.mu.Unlock()

	raw, scope, _, err := l.Redeem(code, time.Hour, admitAll)
	if err != nil || scope != "share-1" || raw == "" {
		t.Fatalf("redeem: %q %q %v", raw, scope, err)
	}
	l.mu.Lock()
	for key := range l.sessions {
		if strings.Contains(key, raw) || key == raw {
			t.Fatal("session token stored in plain text")
		}
	}
	l.mu.Unlock()
	if _, _, _, err := l.Redeem(code, time.Hour, admitAll); !errors.Is(err, ErrLinkUsed) {
		t.Fatalf("second use: %v", err)
	}
	if _, _, _, err := l.Redeem("no-such-code", time.Hour, admitAll); !errors.Is(err, ErrLinkUnknown) {
		t.Fatalf("unknown: %v", err)
	}

	late, _, _ := l.Issue("share-1", 30*time.Minute, 8)
	clk.Add(30 * time.Minute) // exactly at expiry counts as expired
	if _, _, _, err := l.Redeem(late, time.Hour, admitAll); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("expired: %v", err)
	}
	// An expired code is still told apart from an unknown one for a day.
	clk.Add(time.Hour)
	if _, _, _, err := l.Redeem(late, time.Hour, admitAll); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("expired later: %v", err)
	}
}

func TestLinkIsNotConsumedWhenAdmissionFails(t *testing.T) {
	l, _ := newTestLinks()
	code, _, _ := l.Issue("s", time.Minute, 8)
	full := errors.New("full")
	if _, _, _, err := l.Redeem(code, time.Hour, func(string) (any, error) { return nil, full }); !errors.Is(err, full) {
		t.Fatalf("got %v", err)
	}
	if _, _, _, err := l.Redeem(code, time.Hour, admitAll); err != nil {
		t.Fatalf("link should still work: %v", err)
	}
}

func TestLinkRedeemedOnceUnderConcurrency(t *testing.T) {
	l, _ := newTestLinks()
	code, _, _ := l.Issue("s", time.Minute, 8)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, _, err := l.Redeem(code, time.Hour, admitAll); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d redemptions", wins.Load())
	}
}

func TestSessionsExpireAndCarryTheirData(t *testing.T) {
	l, clk := newTestLinks()
	code, _, _ := l.Issue("s", time.Minute, 8)
	raw, _, _, err := l.Redeem(code, 10*time.Minute, func(scope string) (any, error) { return "seat-for-" + scope, nil })
	if err != nil {
		t.Fatal(err)
	}
	scope, data, _, err := l.Session(raw)
	if err != nil || scope != "s" || data != "seat-for-s" {
		t.Fatalf("%q %v %v", scope, data, err)
	}
	if _, _, _, err := l.Session("forged"); !errors.Is(err, ErrDenied) {
		t.Fatalf("forged: %v", err)
	}
	clk.Add(10 * time.Minute)
	if _, _, _, err := l.Session(raw); !errors.Is(err, ErrDenied) {
		t.Fatalf("expired session: %v", err)
	}
}

func TestIssueLimitsLiveLinks(t *testing.T) {
	l, clk := newTestLinks()
	for range 3 {
		if _, _, err := l.Issue("s", time.Minute, 3); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := l.Issue("s", time.Minute, 3); !errors.Is(err, ErrTooManyLinks) {
		t.Fatalf("got %v", err)
	}
	// Another scope has its own allowance, and expiry frees the old one.
	if _, _, err := l.Issue("other", time.Minute, 3); err != nil {
		t.Fatal(err)
	}
	clk.Add(time.Minute)
	if _, _, err := l.Issue("s", time.Minute, 3); err != nil {
		t.Fatal(err)
	}
}

// N3: the owner can end one viewer's session without touching the others.
func TestRevokeEndsOnlyTheMatchingSessions(t *testing.T) {
	l, _ := newTestLinks()
	redeem := func(data string) string {
		code, _, err := l.Issue("share-1", 30*time.Minute, 8)
		if err != nil {
			t.Fatal(err)
		}
		raw, _, _, err := l.Redeem(code, 10*time.Minute, func(string) (any, error) { return data, nil })
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	a, b := redeem("a"), redeem("b")
	if n := l.Revoke(func(data any) bool { return data == "a" }); n != 1 {
		t.Fatalf("revoked %d sessions, want 1", n)
	}
	if _, _, _, err := l.Session(a); !errors.Is(err, ErrDenied) {
		t.Fatalf("the revoked session still works: %v", err)
	}
	if _, data, _, err := l.Session(b); err != nil || data != "b" {
		t.Fatalf("the other session: %v %v", data, err)
	}
	if n := l.Revoke(func(any) bool { return false }); n != 0 {
		t.Fatalf("revoked %d", n)
	}
	if SessionKey(b) == b || len(SessionKey(b)) != 64 {
		t.Fatalf("SessionKey must be a hash: %q", SessionKey(b))
	}
}
