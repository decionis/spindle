package domain

import (
	"testing"
	"time"
)

func TestSourceIdentitySeparatesNetworksAndPreservesServerCase(t *testing.T) {
	m := Message{ID: "Ab/Cd+Ef==", Author: "mira", Channel: Channel, Text: "Keep the key.", Time: time.Now()}.WithIdentity("team-a")
	n := m.WithIdentity("team-b")
	if m.ID != n.ID || m.Key() == n.Key() || m.Key() == m.ID {
		t.Fatal("network and raw server identity were collapsed")
	}
	if SourceEventID("team-a", "ab/Cd+Ef==") == m.EventID {
		t.Fatal("case-sensitive server IDs were folded")
	}
	if err := ValidateSource(m); err != nil {
		t.Fatal(err)
	}
	m.EventID = n.EventID
	if ValidateSource(m) == nil {
		t.Fatal("mismatched event/network accepted")
	}
	if (Message{ID: "legacy"}).Key() != "legacy" {
		t.Fatal("legacy source lost its identity")
	}
}

func TestSourceActorRemainsUnknownWithoutAnAccount(t *testing.T) {
	a := Message{ID: "one", Author: "same_nick", Channel: Channel, Text: "Context.", Time: time.Now()}.WithIdentity("network")
	if a.ActorID != "" {
		t.Fatal("display nick became an authenticated actor")
	}
	if IRCActorID("network", "account") == IRCActorID("elsewhere", "account") {
		t.Fatal("actor escaped network scope")
	}
	a.ActorID = "same_nick"
	if ValidateSource(a) == nil {
		t.Fatal("display name accepted as account identity")
	}
}
