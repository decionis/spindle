package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxLedgerEntries = 256

// viewerLedger is the one thing about live shares that survives a gateway
// restart (N2). Shares, links and viewer sessions stay in memory. The ledger
// keeps, for each viewer session, the SHA-256 of its token, the id of the share
// it belonged to and when the session ends. After a restart a viewer that
// reconnects with that token reads "the gateway restarted; this share has
// ended" instead of a 403.
//
// The answer needs a token this gateway issued for exactly that share id, so it
// never says whether some other id exists. The file holds no token, link code
// or share content, is written with mode 0600, and an entry is dropped when its
// session would have ended anyway. An empty path keeps the ledger in memory,
// where it still works but does not outlive the process.
type viewerLedger struct {
	mu      sync.Mutex
	path    string
	now     func() time.Time
	entries map[string]ledgerEntry // by session-token hash
}

type ledgerEntry struct {
	ShareID string    `json:"share"`
	Expires time.Time `json:"expires"`
}

// openLedger reads the file if there is one. A missing, unreadable or corrupt
// file starts an empty ledger: the ledger only improves a message, so it must
// never stop the gateway from starting.
func openLedger(path string, now func() time.Time) *viewerLedger {
	l := &viewerLedger{path: path, now: now, entries: map[string]ledgerEntry{}}
	if path == "" {
		return l
	}
	var file struct {
		Sessions map[string]ledgerEntry `json:"sessions"`
	}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &file) == nil {
		for key, entry := range file.Sessions {
			if entry.ShareID != "" && len(l.entries) < maxLedgerEntries {
				l.entries[key] = entry
			}
		}
	}
	l.pruneLocked()
	return l
}

func (l *viewerLedger) pruneLocked() {
	now := l.now()
	for key, entry := range l.entries {
		if !now.Before(entry.Expires) {
			delete(l.entries, key)
		}
	}
}

// add records a viewer session. A failure to write is ignored for the same
// reason a failure to read is.
func (l *viewerLedger) add(key, shareID string, expires time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked()
	for len(l.entries) >= maxLedgerEntries { // drop the one that ends first
		var oldest string
		for k, e := range l.entries {
			if oldest == "" || e.Expires.Before(l.entries[oldest].Expires) {
				oldest = k
			}
		}
		delete(l.entries, oldest)
	}
	l.entries[key] = ledgerEntry{ShareID: shareID, Expires: expires}
	l.saveLocked()
}

// remove forgets a viewer session, for a viewer the owner removed.
func (l *viewerLedger) remove(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.entries[key]; ok {
		delete(l.entries, key)
		l.saveLocked()
	}
}

// shareOf returns the share a live record of this session names.
func (l *viewerLedger) shareOf(key string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok || !l.now().Before(entry.Expires) {
		return "", false
	}
	return entry.ShareID, true
}

func (l *viewerLedger) saveLocked() {
	if l.path == "" {
		return
	}
	data, err := json.Marshal(map[string]any{"sessions": l.entries})
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(l.path), ".shares-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name()) // does nothing after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	_ = os.Rename(tmp.Name(), l.path)
}
