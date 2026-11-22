//go:build windows

package main

import "testing"

func TestShareOnWindowsFailsWithTheUnsupportedMessage(t *testing.T) {
	err := run([]string{"share", "--", "cmd"})
	if err == nil || err.Error() != shareUnsupportedMessage {
		t.Fatalf("error = %v", err)
	}
}
