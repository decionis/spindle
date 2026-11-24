//go:build interop

package integration_tests

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/wire"
)

func independentConnection(t *testing.T, endpoint string, roots *x509.CertPool) *textproto.Conn {
	t.Helper()
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		t.Fatal("run bash scripts/test-interop.sh to supply independent endpoints")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: time.Second}, Config: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	for {
		conn, err := dialer.DialContext(ctx, "tcp", u.Host)
		if err == nil {
			_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
			return textproto.NewConn(conn)
		}
		select {
		case <-ctx.Done():
			t.Fatal(err)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func TestIndependentServers(t *testing.T) {
	pem, err := os.ReadFile(os.Getenv("SPINDLE_TEST_CA"))
	if err != nil {
		t.Fatal("run bash scripts/test-interop.sh: ", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		t.Fatal("invalid test CA")
	}
	ircEndpoint, newsEndpoint := os.Getenv("SPINDLE_TEST_IRC"), os.Getenv("SPINDLE_TEST_NNTP")
	nick := "spindle" + domain.NewID()[:8]
	password := "spindle-integration-only"
	// Register a fresh exact account with the independent server, then reconnect
	// using SASL. No server database or authentication fixture is substituted.
	p := independentConnection(t, ircEndpoint, roots)
	_ = p.PrintfLine("NICK %s", nick)
	_ = p.PrintfLine("USER %s 0 * :Spindle interoperability test", nick)
	registered := false
	for !registered {
		line, err := p.ReadLine()
		if err != nil {
			t.Fatal("IRC registration: ", err)
		}
		m, err := wire.ParseIRC(line)
		if err != nil {
			t.Fatal(err)
		}
		switch m.Command {
		case "PING":
			_ = p.PrintfLine("PONG :%s", m.Params[len(m.Params)-1])
		case "001":
			_ = p.PrintfLine("PRIVMSG NickServ :REGISTER %s", password)
		case "900":
			registered = true
		case "NOTICE":
			text := strings.ToLower(strings.Join(m.Params, " "))
			registered = strings.Contains(text, "account created") || strings.Contains(text, "successfully registered")
		}
	}
	_ = p.PrintfLine("QUIT :reconnect with SASL")
	_ = p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := wire.ConnectIRCWithOptions(ctx, ircEndpoint, nick, wire.IRCOptions{NetworkID: "independent-ergo", Auth: wire.Credentials{Username: nick, Password: password}, RootCAs: roots}, nil, nil, nil)
	if err != nil {
		t.Fatal("Ergo SASL: ", err)
	}
	defer c.Close()
	m, err := c.Send(ctx, "Keep the same retry key — verified with Ergo", "interop", domain.NewID())
	if err != nil || !domain.ValidSourceID(m.ID) {
		t.Fatalf("Ergo receipt: %+v %v", m, err)
	}
	if m.ActorID != domain.IRCActorID("independent-ergo", nick) || m.EventID != domain.SourceEventID("independent-ergo", m.ID) {
		t.Fatal("Ergo authenticated source identity did not survive")
	}
	n := wire.NNTP{Endpoint: newsEndpoint, Auth: wire.Credentials{Username: "spindle", Password: password}, RootCAs: roots}
	ready := independentConnection(t, newsEndpoint, roots)
	code, message, err := ready.ReadCodeLine(0)
	if err != nil || (code != 200 && code != 201) {
		t.Fatalf("INN2 readiness: %d %s %v", code, message, err)
	}
	_ = ready.Close()
	root := domain.Article{ID: domain.ArticleID("independent", domain.NewID()), Group: domain.Group, Subject: "Independent server decision — résumé", Author: nick, Body: "Keep the key.\n. Preserve dot-stuffing.\nUnicode: 日本語", Time: time.Now().UTC().Truncate(time.Second), SourceIDs: []string{m.ID}, Origin: "interop"}
	root.Sources = []domain.Message{m}
	// A terminal recording travels as an envelope only (S7): kind, hash, size,
	// duration, cells and caption. Its bytes never go to NNTP.
	recording := domain.MediaRef{Kind: domain.KindTerminalRecording, AssetID: "interop-recording", Hash: strings.Repeat("b", 64), MIMEType: domain.RecordingMIMEType, Bytes: 4096, DurationMS: 12500, Cols: 120, Rows: 36, Filename: "terminal-recording.cast", AltText: "Migration stalls at step 3 — café", AuthorID: "workspace-owner:interop", Scope: "private", Locator: "spindle://interop/interop-recording"}
	root.Attachments = []domain.MediaRef{{AssetID: "interop-image", Hash: strings.Repeat("a", 64), MIMEType: "image/png", Bytes: 123, Width: 20, Height: 10, Filename: "diagram 日本語.png", AltText: "Café deployment diagram", AuthorID: "workspace-owner:interop", Scope: "private", Locator: "https://assets.example.invalid/interop-image"}, recording}
	if err := n.Post(ctx, root); err != nil {
		t.Fatal("INN2 POST: ", err)
	}
	replyRecording := recording
	replyRecording.AssetID, replyRecording.Locator, replyRecording.Hash = "interop-reply-recording", "spindle://interop/interop-reply-recording", strings.Repeat("c", 64)
	reply := domain.Article{ID: domain.ArticleID("independent-reply", domain.NewID()), Group: domain.Group, Subject: "Re: " + root.Subject, Author: nick, Body: "The reply stays attached.", Time: root.Time, References: []string{root.ID}, Origin: "interop", Attachments: []domain.MediaRef{replyRecording}}
	if err := n.Post(ctx, reply); err != nil {
		t.Fatal("INN2 reply: ", err)
	}
	nested := domain.Article{ID: domain.ArticleID("independent-nested", domain.NewID()), Group: domain.Group, Subject: reply.Subject, Author: nick, Body: "A reply to the reply.", Time: root.Time, References: []string{root.ID, reply.ID}, Origin: "interop"}
	if err := n.Post(ctx, nested); err != nil {
		t.Fatal("INN2 nested reply: ", err)
	}
	for {
		got, err := n.Article(ctx, reply.ID)
		if err == nil {
			if got.ID != reply.ID || len(got.References) != 1 || got.References[0] != root.ID {
				t.Fatal("reply identity changed")
			}
			if len(got.Attachments) != 1 || got.Attachments[0] != replyRecording {
				t.Fatalf("INN2 changed the reply's recording envelope: %+v", got.Attachments)
			}
			break
		}
		if !errors.Is(err, wire.ErrArticleNotFound) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	// A separate reader uses standard textproto/mail, independently of our NNTP
	// adapter and decoder, to verify the actual archived headers and provenance.
	reader := independentConnection(t, newsEndpoint, roots)
	defer reader.Close()
	if _, _, err := reader.ReadCodeLine(200); err != nil {
		t.Fatal(err)
	}
	_ = reader.PrintfLine("AUTHINFO USER spindle")
	if _, _, err := reader.ReadCodeLine(381); err != nil {
		t.Fatal(err)
	}
	_ = reader.PrintfLine("AUTHINFO PASS %s", password)
	if _, _, err := reader.ReadCodeLine(281); err != nil {
		t.Fatal(err)
	}
	_ = reader.PrintfLine("ARTICLE %s", root.ID)
	if _, _, err := reader.ReadCodeLine(220); err != nil {
		t.Fatal(err)
	}
	article, err := mail.ReadMessage(reader.DotReader())
	if err != nil {
		t.Fatal(err)
	}
	if article.Header.Get("Message-ID") != root.ID || article.Header.Get("X-Spindle-Source-IDs") != m.ID {
		t.Fatal("independent reader lost identity or source ID")
	}
	decodeHeader := func(name, header string, target any) {
		t.Helper()
		raw, err := base64.RawStdEncoding.DecodeString(strings.Join(strings.Fields(strings.TrimPrefix(header, "b64:")), ""))
		if err != nil || json.Unmarshal(raw, target) != nil {
			t.Fatal("independent reader lost folded metadata", name, err)
		}
	}
	var source domain.Message
	decodeHeader("X-Spindle-Source-Event", article.Header.Get("X-Spindle-Source-Event"), &source)
	if source.EventID != m.EventID || source.ActorID != m.ActorID || source.NetworkID != m.NetworkID {
		t.Fatal("independent reader lost source identity")
	}
	// Every attachment header, in order: the image, then the recording.
	headers := article.Header["X-Spindle-Attachment"]
	if len(headers) != len(root.Attachments) {
		t.Fatalf("independent reader found %d attachment envelopes, want %d", len(headers), len(root.Attachments))
	}
	for i, header := range headers {
		var got domain.MediaRef
		decodeHeader("X-Spindle-Attachment", header, &got)
		if got != root.Attachments[i] {
			t.Fatalf("independent reader changed attachment envelope %d: %+v", i, got)
		}
	}
	body, err := io.ReadAll(article.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "asciicast") || strings.Contains(string(body), `"version": 2`) {
		t.Fatal("recording bytes reached the NNTP article body")
	}
	// The reply to a reply keeps both Message-IDs, root first, parent last.
	_ = reader.PrintfLine("ARTICLE %s", nested.ID)
	if _, _, err := reader.ReadCodeLine(220); err != nil {
		t.Fatal(err)
	}
	nestedArticle, err := mail.ReadMessage(reader.DotReader())
	if err != nil {
		t.Fatal(err)
	}
	if refs := strings.Fields(nestedArticle.Header.Get("References")); len(refs) != 2 || refs[0] != root.ID || refs[1] != reply.ID {
		t.Fatalf("INN2 changed the nested reply's References: %v", refs)
	}
	fmt.Println("Verified folded Unicode source/attachment envelopes (image and terminal recording on root and reply), Ergo authenticated actor + SASL + server msgid, INN2 AUTHINFO + Unicode POST/reply, independent NNTP reader, verified TLS")
}
