package main

import (
	"testing"

	"spindle.local/spindle/internal/termshare/record"
)

// S12: the platform-independent part. On a platform without pseudo-terminals
// the command fails with exactly this text, which also says playback works.
func TestUnsupportedPlatformMessageIsTheS12Text(t *testing.T) {
	const want = "Recording is not available on this platform in this release. Playback works."
	if record.UnsupportedMessage != want || (record.ErrUnsupported{}).Error() != want {
		t.Fatalf("record's message = %q", record.UnsupportedMessage)
	}
	if got := errUnsupportedRecording().Error(); got != want {
		t.Fatalf("the CLI says %q", got)
	}
}
