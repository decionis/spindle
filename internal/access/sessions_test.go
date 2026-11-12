package access

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionRestartRevocationRotationAndNoPlaintextSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	owner := strings.Repeat("owner-token-", 4)
	m, err := Open(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	raw, _, err := m.OwnerSession()
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := m.DeviceCode("ticket-one")
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{owner, raw, code} {
		if strings.Contains(string(bytes), secret) {
			t.Fatal("plaintext credential persisted")
		}
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("session file is not private")
	}
	reopened, err := Open(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Lookup(raw); err != nil {
		t.Fatal("session did not survive restart", err)
	}
	if err := reopened.Revoke(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Lookup(raw); err == nil {
		t.Fatal("revoked session accepted")
	}
	second, _, _ := reopened.OwnerSession()
	if _, err := Open(path, strings.Repeat("rotated-", 5)); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Lookup(second); err == nil {
		t.Fatal("token rotation resurrected a prior session")
	}
}

func TestDevicePairingIsAtomicSingleUseAndExpires(t *testing.T) {
	m, err := Open(filepath.Join(t.TempDir(), "sessions.json"), strings.Repeat("x", 40))
	if err != nil {
		t.Fatal(err)
	}
	code, _, _ := m.DeviceCode("allowed-ticket")
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			raw, session, err := m.Redeem(code, func(ticket string) bool { return ticket == "allowed-ticket" })
			if err == nil {
				if session.Kind != "device" || session.Ticket != "allowed-ticket" || raw == code {
					t.Error("incorrect scoped session")
				}
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("a code was redeemed %d times", successes.Load())
	}
	code, _, _ = m.DeviceCode("revoked-ticket")
	if _, _, err := m.Redeem(code, func(string) bool { return false }); err == nil {
		t.Fatal("revoked handoff paired")
	}
	code, _, _ = m.DeviceCode("allowed-ticket")
	now := time.Now()
	m.now = func() time.Time { return now.Add(11 * time.Minute) }
	if _, _, err := m.Redeem(code, func(string) bool { return true }); err == nil {
		t.Fatal("expired code accepted")
	}
}

func TestFailedPersistenceDoesNotConsumePairingCode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.json")
	m, err := Open(path, strings.Repeat("x", 40))
	if err != nil {
		t.Fatal(err)
	}
	code, _, _ := m.DeviceCode("ticket")
	m.path = dir // Renaming a file onto a directory fails.
	if _, _, err := m.Redeem(code, func(string) bool { return true }); err == nil {
		t.Fatal("simulated persistence failure was hidden")
	}
	m.path = path
	if _, _, err := m.Redeem(code, func(string) bool { return true }); err != nil {
		t.Fatal("failed write consumed the code", err)
	}
}
