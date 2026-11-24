package integration_tests

import (
	"bytes"
	"net"
	"net/mail"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"testing"

	"spindle.local/spindle/internal/domain"
)

// An independent reader (net/textproto and net/mail, not the wire decoder)
// finds the References header of a reply to a reply: root first, direct
// parent last, and the root and newest parents when the chain is cut.
func TestNestedReplyReferencesReadByAnIndependentReader(t *testing.T) {
	cfg, _, news := fixture(t)
	w := open(t, cfg)
	m := send(t, w, "Nested references source.")
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Nested thread", "Answer replies.")
	if err != nil {
		t.Fatal(err)
	}
	chain := []domain.Article{root}
	for i := 0; i < 24; i++ {
		next, err := w.ReplyTo(t.Context(), root.ID, chain[len(chain)-1].ID, "Deeper.", domain.NewID())
		if err != nil {
			t.Fatalf("reply %d: %v", i+1, err)
		}
		chain = append(chain, next)
	}
	u, _ := url.Parse(news.Endpoint())
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	p := textproto.NewConn(conn)
	defer p.Close()
	if code, _, err := p.ReadCodeLine(0); err != nil || (code != 200 && code != 201) {
		t.Fatal("NNTP greeting:", code, err)
	}
	references := func(id string) []string {
		t.Helper()
		_ = p.PrintfLine("ARTICLE %s", id)
		if _, _, err := p.ReadCodeLine(220); err != nil {
			t.Fatal(err)
		}
		raw := new(bytes.Buffer)
		if _, err := raw.ReadFrom(p.DotReader()); err != nil {
			t.Fatal(err)
		}
		msg, err := mail.ReadMessage(raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(msg.Header["References"]) > 1 {
			t.Fatal("References must be one header")
		}
		return strings.Fields(msg.Header.Get("References"))
	}
	if got := references(chain[1].ID); !slices.Equal(got, []string{root.ID}) {
		t.Fatalf("first reply References = %v", got)
	}
	if got := references(chain[3].ID); !slices.Equal(got, []string{root.ID, chain[1].ID, chain[2].ID}) {
		t.Fatalf("third reply References = %v; want root, then each parent in order", got)
	}
	deepest := chain[len(chain)-1]
	got := references(deepest.ID)
	want := append([]string{root.ID}, ids(chain[len(chain)-20:len(chain)-1])...)
	if !slices.Equal(got, want) || got[len(got)-1] != chain[len(chain)-2].ID {
		t.Fatalf("deepest References = %v; want the root and the newest 19 parents", got)
	}
}

func ids(list []domain.Article) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.ID
	}
	return out
}
