package access

import (
	"errors"
	"sync"
	"time"
)

// Refusals from Links. They are told apart so the page can say why.
var (
	ErrLinkUnknown  = errors.New("link is unknown")
	ErrLinkExpired  = errors.New("link has expired")
	ErrLinkUsed     = errors.New("link was already used")
	ErrTooManyLinks = errors.New("too many unused links")
)

// linkMemory is how long a used or expired link stays known (as a hash, with
// no secret in it), so a late visitor hears "expired" and not "unknown".
const linkMemory = 24 * time.Hour

type linkRecord struct {
	scope   string
	expires time.Time
	used    bool
}

type viewerSession struct {
	scope   string
	data    any
	expires time.Time
}

// Links holds one-use links and the short sessions they are exchanged for.
// It works like the device grants in Manager: the code and the session token
// are random capabilities and only their hashes are kept. Unlike Manager it
// lives in memory only, because live shares do not survive a restart. The
// scope is an opaque label (a share ID) that ties a link and its session to
// one resource.
type Links struct {
	mu       sync.Mutex
	now      func() time.Time
	codes    map[string]*linkRecord
	sessions map[string]*viewerSession
}

// NewLinks returns an empty store. now is time.Now when nil.
func NewLinks(now func() time.Time) *Links {
	if now == nil {
		now = time.Now
	}
	return &Links{now: now, codes: map[string]*linkRecord{}, sessions: map[string]*viewerSession{}}
}

// Issue creates a one-use code for scope that works for ttl. At most maxLive
// unused, unexpired codes may exist for the scope.
func (l *Links) Issue(scope string, ttl time.Duration, maxLive int) (string, time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	live := 0
	for hash, rec := range l.codes {
		switch {
		case now.After(rec.expires.Add(linkMemory)):
			delete(l.codes, hash)
		case rec.scope == scope && !rec.used && now.Before(rec.expires):
			live++
		}
	}
	if live >= maxLive {
		return "", time.Time{}, ErrTooManyLinks
	}
	raw := token()
	expires := now.Add(ttl)
	l.codes[digest(raw)] = &linkRecord{scope: scope, expires: expires}
	return raw, expires, nil
}

// Redeem consumes a code and returns a session token. admit runs after the
// code has been checked and before it is consumed; it may refuse (the code
// then stays valid) or return data to keep with the session. admit must not
// call back into Links. The session works for sessionTTL.
func (l *Links) Redeem(code string, sessionTTL time.Duration, admit func(scope string) (any, error)) (string, string, time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	rec, ok := l.codes[digest(code)]
	switch {
	case !ok:
		return "", "", time.Time{}, ErrLinkUnknown
	case rec.used:
		return "", "", time.Time{}, ErrLinkUsed
	case !now.Before(rec.expires):
		return "", "", time.Time{}, ErrLinkExpired
	}
	data, err := admit(rec.scope)
	if err != nil {
		return "", "", time.Time{}, err
	}
	for hash, s := range l.sessions {
		if !now.Before(s.expires) {
			delete(l.sessions, hash)
		}
	}
	rec.used = true
	raw := token()
	expires := now.Add(sessionTTL)
	l.sessions[digest(raw)] = &viewerSession{scope: rec.scope, data: data, expires: expires}
	return raw, rec.scope, expires, nil
}

// Session looks up a session token. It returns ErrDenied when the token is
// unknown or expired.
func (l *Links) Session(raw string) (string, any, time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, ok := l.sessions[digest(raw)]
	if !ok || !l.now().Before(s.expires) {
		return "", nil, time.Time{}, ErrDenied
	}
	return s.scope, s.data, s.expires, nil
}

// Revoke ends every session whose data satisfies match and returns how many it
// ended. match must not call back into Links.
func (l *Links) Revoke(match func(data any) bool) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for hash, s := range l.sessions {
		if match(s.data) {
			delete(l.sessions, hash)
			n++
		}
	}
	return n
}

// SessionKey is the hash a session token is kept under. Callers that remember a
// session beyond this process store the hash and never the token.
func SessionKey(raw string) string { return digest(raw) }
