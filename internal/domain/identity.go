package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// SourceEventID namespaces the original, case-sensitive server msgid without
// changing it. A nickname is display attribution, never an authenticated actor.
func SourceEventID(network, serverID string) string {
	sum := sha256.Sum256([]byte(network + "\x00" + serverID))
	return "irc-event:" + hex.EncodeToString(sum[:])
}

func IRCActorID(network, account string) string {
	sum := sha256.Sum256([]byte(network + "\x00" + account))
	return "irc-account:" + hex.EncodeToString(sum[:])
}

func (m Message) Key() string {
	if m.EventID != "" {
		return m.EventID
	}
	return m.ID
}

func (m Message) WithIdentity(network string) Message {
	m.NetworkID = network
	m.EventID = SourceEventID(network, m.ID)
	return m
}

func ValidateSource(m Message) error {
	if !ValidSourceID(m.ID) || ValidateText(m.NetworkID, 240, false) != nil || m.EventID != SourceEventID(m.NetworkID, m.ID) {
		return errors.New("invalid source event identity")
	}
	if m.ActorID != "" {
		raw, ok := strings.CutPrefix(m.ActorID, "irc-account:")
		b, err := hex.DecodeString(raw)
		if !ok || err != nil || len(b) != 32 {
			return errors.New("invalid source actor identity")
		}
	}
	if ValidateText(m.Author, 80, false) != nil || ValidateText(m.Channel, 120, false) != nil || ValidateText(m.Text, 4096, true) != nil || m.Time.IsZero() {
		return errors.New("invalid source event context")
	}
	return nil
}
