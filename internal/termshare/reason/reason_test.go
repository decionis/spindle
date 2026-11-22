package reason_test

import (
	"slices"
	"strings"
	"testing"

	"spindle.local/spindle/internal/termshare/reason"
)

// The wording viewers read is fixed here, once. Changing a text is a visible
// change to this table.
func TestKeysMapToTheFixedTexts(t *testing.T) {
	want := map[string]string{
		"stopped":    "The owner stopped sharing.",
		"exited":     "The command exited.",
		"time_limit": "The 5-minute limit was reached.",
		"lost":       "The connection to the gateway was lost.",
		"behind":     "Sharing could not keep up.",
	}
	if got := reason.Keys(); !slices.Equal(got, []string{"behind", "exited", "lost", "stopped", "time_limit"}) {
		t.Fatalf("keys = %v", got)
	}
	for key, text := range want {
		got, ok := reason.Text(key)
		if !ok || got != text {
			t.Errorf("Text(%q) = %q, %v; want %q", key, got, ok, text)
		}
	}
	for _, key := range []string{"", "EXITED", "The command exited.", "removed", "<img>"} {
		if text, ok := reason.Text(key); ok {
			t.Errorf("Text(%q) = %q; an unknown key must not map", key, text)
		}
	}
}

func TestEveryTextIsFixedPlainAndUnique(t *testing.T) {
	texts := reason.Texts()
	if len(texts) < 9 {
		t.Fatalf("only %d texts: %q", len(texts), texts)
	}
	seen := map[string]bool{}
	for _, text := range texts {
		if seen[text] {
			t.Errorf("duplicate text %q", text)
		}
		seen[text] = true
		if !reason.Fixed(text) {
			t.Errorf("Fixed(%q) = false", text)
		}
		if !strings.HasSuffix(text, ".") || text[0] < 'A' || text[0] > 'Z' || strings.ContainsAny(text, "<>&\"\n") {
			t.Errorf("%q is not a plain sentence", text)
		}
	}
	for _, key := range reason.Keys() {
		text, _ := reason.Text(key)
		if !seen[text] {
			t.Errorf("the text of %q is missing from Texts()", key)
		}
	}
	for _, text := range []string{
		reason.TextRemoved, reason.TextGatewayRestarted, reason.TextSessionExpired, reason.TextUnsafeScreen,
		reason.TextTimeLimit, reason.TextBehind,
	} {
		if !seen[text] {
			t.Errorf("%q is not in Texts()", text)
		}
	}
	if reason.TextRemoved != "The owner removed you from this share." || reason.TextGatewayRestarted != "The gateway restarted; this share has ended." {
		t.Errorf("removed=%q restarted=%q", reason.TextRemoved, reason.TextGatewayRestarted)
	}
	for _, other := range []string{"", "time limit", "rendering could not keep up with the terminal output", "viewer session expired"} {
		if reason.Fixed(other) {
			t.Errorf("Fixed(%q) = true", other)
		}
	}
}
