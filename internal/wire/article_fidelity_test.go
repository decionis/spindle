package wire_test

import (
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/wire"
)

// A title or body is human text. Whatever ValidateArticle accepts must come
// back from ARTICLE byte for byte, or the gateway reports a false conflict
// ("the archive contains different content") for its own article.
func TestEncodeDecodePreservesEveryAcceptedSubjectAndBody(t *testing.T) {
	t.Parallel()
	subjects := []string{
		"Plain title",
		"=?utf-8?q?looks_encoded?=",
		"=?UTF-8?B?aGk=?= and more",
		"Use =?us-ascii?q?x?= literally",
		"Café déjà vu \u00e9 vs e\u0301",
		"日本語のタイトル",
		"two  spaces inside",
		strings.Repeat("é", 85),
		strings.Repeat("word ", 30) + "end",
	}
	bodies := []string{
		"line\n.\nafter dot",
		"..double\n.\n..",
		"From someone\n>From quoted",
		"tab\there\ntrailing space \nend",
		"é e\u0301 ✓ \U0001F600",
		strings.Repeat("x", 5000),
		"a\n\n\n\nb",
		"=3D literal equals =\n= at end",
	}
	for _, s := range subjects {
		for _, b := range bodies {
			in := domain.Article{ID: "<aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@spindle.local>", Subject: s, Author: "tester",
				Group: domain.Group, Time: time.Unix(1700000000, 0).UTC(), Body: b, Origin: "resurrected"}
			if err := wire.ValidateArticle(in); err != nil {
				continue // not accepted, so no promise to keep it
			}
			out, err := wire.DecodeArticle(wire.EncodeArticle(in))
			if err != nil {
				t.Fatalf("decode subject %q: %v", s, err)
			}
			if out.Subject != in.Subject {
				t.Errorf("subject changed on the wire: sent %q, read back %q", in.Subject, out.Subject)
			}
			if out.Body != in.Body {
				t.Errorf("body changed on the wire: sent %q, read back %q", in.Body, out.Body)
			}
		}
	}
}
