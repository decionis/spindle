//go:build windows

package main

import (
	"strings"
	"testing"

	"spindle.local/spindle/internal/termshare/record"
)

func TestRecordOnWindowsFailsWithTheS12Message(t *testing.T) {
	err := run([]string{"record", "--caption", "x", "--", "cmd"})
	if err == nil || err.Error() != record.UnsupportedMessage {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(err.Error(), "Playback works.") {
		t.Fatal("the message must say playback still works")
	}
}
