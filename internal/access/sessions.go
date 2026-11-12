// Package access manages the single owner's expiring browser/device grants.
// Tokens are random capabilities; only their hashes are persisted.
package access

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
)

var ErrDenied = errors.New("session or pairing link is invalid, expired or already used")

type Session struct {
	Kind    string    `json:"kind"`
	Ticket  string    `json:"ticket,omitempty"`
	Expires time.Time `json:"expires"`
}
type snapshot struct {
	Generation string             `json:"generation"`
	Sessions   map[string]Session `json:"sessions"`
	Codes      map[string]Session `json:"codes"`
}
type Manager struct {
	mu              sync.Mutex
	path, ownerHash string
	state           snapshot
	now             func() time.Time
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
func token() string            { return domain.NewID() + domain.NewID() }
func CSRF(token string) string { return digest("csrf\x00" + token) }

func Open(path, ownerToken string) (*Manager, error) {
	if path == "" || len(ownerToken) < 32 || len(ownerToken) > 512 || strings.ContainsAny(ownerToken, "\r\n\x00") {
		return nil, errors.New("hosted access requires a session file and an owner token of 32–512 bytes")
	}
	m := &Manager{path: path, ownerHash: digest(ownerToken), now: time.Now}
	if err := domain.LoadJSON(path, &m.state); err != nil {
		return nil, err
	}
	rotated := m.state.Generation != m.ownerHash
	if rotated {
		m.state = snapshot{Generation: m.ownerHash}
	}
	if m.state.Sessions == nil {
		m.state.Sessions = map[string]Session{}
	}
	if m.state.Codes == nil {
		m.state.Codes = map[string]Session{}
	}
	if rotated {
		if err := m.save(m.state); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Manager) IsOwner(value string) bool {
	return subtle.ConstantTimeCompare([]byte(digest(value)), []byte(m.ownerHash)) == 1
}

func (m *Manager) clone() snapshot {
	next := snapshot{Generation: m.ownerHash, Sessions: map[string]Session{}, Codes: map[string]Session{}}
	for hash, session := range m.state.Sessions {
		if m.now().Before(session.Expires) {
			next.Sessions[hash] = session
		}
	}
	for hash, code := range m.state.Codes {
		if m.now().Before(code.Expires) {
			next.Codes[hash] = code
		}
	}
	return next
}

func (m *Manager) save(next snapshot) error {
	if err := domain.SaveJSON(m.path, next); err != nil {
		return err
	}
	m.state = next
	return nil
}

func (m *Manager) OwnerSession() (string, Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	if len(next.Sessions) >= 1024 {
		return "", Session{}, errors.New("session limit reached")
	}
	raw := token()
	session := Session{Kind: "owner", Expires: m.now().Add(12 * time.Hour)}
	next.Sessions[digest(raw)] = session
	return raw, session, m.save(next)
}

func (m *Manager) Lookup(raw string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.state.Sessions[digest(raw)]
	if !ok || !m.now().Before(session.Expires) {
		return Session{}, ErrDenied
	}
	return session, nil
}

func (m *Manager) DeviceCode(ticket string) (string, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	if ticket == "" || len(next.Codes) >= 256 {
		return "", time.Time{}, errors.New("cannot create another device link")
	}
	raw := token()
	expires := m.now().Add(10 * time.Minute)
	next.Codes[digest(raw)] = Session{Kind: "device", Ticket: ticket, Expires: expires}
	return raw, expires, m.save(next)
}

// Redeem atomically consumes a code and persists the device session. The
// caller checks live thread revocation while the grant is being exchanged.
func (m *Manager) Redeem(code string, allowed func(string) bool) (string, Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	grant, ok := next.Codes[digest(code)]
	if !ok || !allowed(grant.Ticket) || len(next.Sessions) >= 1024 {
		return "", Session{}, ErrDenied
	}
	raw := token()
	grant.Expires = m.now().Add(4 * time.Hour)
	delete(next.Codes, digest(code))
	next.Sessions[digest(raw)] = grant
	return raw, grant, m.save(next)
}

func (m *Manager) Revoke(raw string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	delete(next.Sessions, digest(raw))
	return m.save(next)
}
