package wire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/textproto"
	"reflect"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

func TestIRCAccountTagsRequireNegotiatedCapability(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			cert, roots := testCertificate(t, false, false)
			endpoint := transcriptServer(t, cert, func(p *textproto.Conn) error {
				for _, line := range []string{"CAP LS 302", "NICK tester", "USER tester 0 * :Spindle client"} {
					if err := expectLine(p, line); err != nil {
						return err
					}
				}
				caps := "message-tags echo-message"
				if enabled {
					caps += " account-tag"
				}
				_ = p.PrintfLine(":server CAP * LS :%s", caps)
				if err := expectLine(p, "CAP REQ :"+caps); err != nil {
					return err
				}
				_ = p.PrintfLine(":server CAP * ACK :%s", caps)
				if err := expectLine(p, "CAP END"); err != nil {
					return err
				}
				_ = p.PrintfLine(":server 001 tester :Welcome")
				if err := expectLine(p, "JOIN "+domain.Channel); err != nil {
					return err
				}
				_ = p.PrintfLine(":server 366 tester %s :End of names", domain.Channel)
				for i, nick := range []string{"mira", "renamed", "anonymous"} {
					account := "stable_account"
					if i == 2 {
						account = "*"
					}
					_ = p.PrintfLine("@msgid=ID%d;account=%s :%s!u@host PRIVMSG %s :Context", i, account, nick, domain.Channel)
				}
				_, _ = p.ReadLine()
				return nil
			})
			messages := make(chan domain.Message, 3)
			c, err := ConnectIRCWithOptions(t.Context(), "ircs://"+endpoint, "tester", IRCOptions{NetworkID: "stable-network", RootCAs: roots}, nil, func(m domain.Message) { messages <- m }, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			for range 3 {
				select {
				case m := <-messages:
					if m.EventID != domain.SourceEventID("stable-network", m.ID) || m.NetworkID != "stable-network" {
						t.Fatal("unstable network identity")
					}
					want := ""
					if enabled && m.Author != "anonymous" {
						want = domain.IRCActorID("stable-network", "stable_account")
					}
					if m.ActorID != want {
						t.Fatalf("actor for %s: %q, want %q", m.Author, m.ActorID, want)
					}
				case <-time.After(time.Second):
					t.Fatal("missing tagged message")
				}
			}
		})
	}
}

func envelopeArticle() domain.Article {
	source := domain.Message{ID: "Ab/Cd+Ef==", Author: "Mélodie", Channel: domain.Channel, Text: "Keep the Unicode context 日本語.", Time: time.Now().UTC()}.WithIdentity("stable-network")
	ref := domain.MediaRef{AssetID: "asset-test", Hash: strings.Repeat("a", 64), MIMEType: "image/png", Bytes: 123, Width: 20, Height: 10, Filename: "diagram 日本語.png", AltText: "A café’s deployment diagram", AuthorID: "workspace-owner:test", Scope: "private", Locator: "spindle://workspace/asset-test"}
	return domain.Article{ID: domain.ArticleID("envelope", domain.NewID()), Subject: "Unicode envelope", Author: "Mélodie", Body: "Text remains useful without media.", Group: domain.Group, Origin: "test", Time: time.Now(), SourceIDs: []string{source.ID}, Sources: []domain.Message{source}, Attachments: []domain.MediaRef{ref}}
}

func TestFoldedNNTPEnvelopePreservesUnicodeAndIdentity(t *testing.T) {
	a := envelopeArticle()
	b := EncodeArticle(a)
	header, _, _ := bytes.Cut(b, []byte("\r\n\r\n"))
	for _, line := range bytes.Split(header, []byte("\r\n")) {
		if len(line) > 998 {
			t.Fatal("oversized header line")
		}
		for _, ch := range line {
			if ch > 127 {
				t.Fatal("raw Unicode leaked into a MIME header")
			}
		}
	}
	got, err := DecodeArticle(b)
	if err != nil || !reflect.DeepEqual(got.Sources, a.Sources) || !reflect.DeepEqual(got.Attachments, a.Attachments) {
		t.Fatalf("envelope changed: %+v %v", got, err)
	}
	// The in-progress revision briefly emitted raw JSON; retain readable imports.
	var legacy bytes.Buffer
	raw, _ := json.Marshal(a.Attachments[0])
	fmt.Fprintf(&legacy, "X-Spindle-Attachment: %s\r\n", raw)
	a.Attachments = nil
	got, err = DecodeArticle(append(legacy.Bytes(), EncodeArticle(a)...))
	if err != nil || len(got.Attachments) != 1 || got.Attachments[0].AltText != "A café’s deployment diagram" {
		t.Fatal("legacy attachment envelope no longer readable", err)
	}
}

func TestInvalidMediaKeepsArticleTextAndInvalidSourceIsRejected(t *testing.T) {
	a := envelopeArticle()
	a.Attachments = nil
	got, err := DecodeArticle(append([]byte("X-Spindle-Attachment: b64:INVALID!\r\n"), EncodeArticle(a)...))
	if err != nil || !got.MediaWarning || got.Body != a.Body || len(got.Attachments) != 0 {
		t.Fatal("invalid media hid the decision", err)
	}
	a.Sources[0].EventID = domain.SourceEventID("elsewhere", a.Sources[0].ID)
	if _, err = DecodeArticle(EncodeArticle(a)); err == nil {
		t.Fatal("mismatched provenance accepted")
	}
}
