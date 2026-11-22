// Package reason holds the one wording of why a live share ended (N7). The
// hub, the web routes and the CLI all take the texts from here, so a viewer
// reads the same sentence whichever side stopped the share.
//
// The owner's CLI names a reason by key; the gateway maps the key to the text
// and never forwards client text (T14a).
package reason

import "slices"

// Keys are the wire values of POST /api/shares/{id}/stop.
const (
	KeyStopped   = "stopped"
	KeyExited    = "exited"
	KeyTimeLimit = "time_limit"
	KeyLost      = "lost"
	KeyBehind    = "behind"
)

// Texts viewers read. The first five belong to the keys above. The hub uses
// TextTimeLimit and TextBehind for its own stops (the 5-minute limit, a render
// that fell behind and an input queue that overflowed).
const (
	TextStopped   = "The owner stopped sharing."
	TextExited    = "The command exited."
	TextTimeLimit = "The 5-minute limit was reached."
	TextLost      = "The connection to the gateway was lost."
	TextBehind    = "Sharing could not keep up."

	// Reasons the gateway gives to one viewer without a key.
	TextRemoved          = "The owner removed you from this share."
	TextGatewayRestarted = "The gateway restarted; this share has ended."
	TextSessionExpired   = "Your viewing session expired."
	TextUnsafeScreen     = "The screen could not be shown safely."
)

var byKey = map[string]string{
	KeyStopped:   TextStopped,
	KeyExited:    TextExited,
	KeyTimeLimit: TextTimeLimit,
	KeyLost:      TextLost,
	KeyBehind:    TextBehind,
}

// Text returns the viewer text for a wire key.
func Text(key string) (string, bool) {
	text, ok := byKey[key]
	return text, ok
}

// Keys lists the wire keys in sorted order.
func Keys() []string {
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Texts lists every fixed text, including those that have no key.
func Texts() []string {
	out := []string{TextRemoved, TextGatewayRestarted, TextSessionExpired, TextUnsafeScreen}
	for _, k := range Keys() {
		out = append(out, byKey[k])
	}
	return out
}

// Fixed reports whether text is one of the fixed texts.
func Fixed(text string) bool { return slices.Contains(Texts(), text) }
