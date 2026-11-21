package integration_tests

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/mail"
	"net/textproto"
	"net/url"
	"strings"
	"testing"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

// An independent reader (net/textproto and net/mail, not the wire decoder)
// fetches the archived decision and finds the recording envelope but no bytes.
func TestRecordingEnvelopeSurvivesNNTPForAnIndependentReader(t *testing.T) {
	cfg, _, news := fixture(t)
	w := open(t, cfg)
	var file bytes.Buffer
	cw, err := cast.NewWriter(&file, cast.Header{Version: 2, Width: 100, Height: 30, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = cw.WriteOutput(2.25, "SECRET-TERMINAL-OUTPUT\r\n"); err != nil {
		t.Fatal(err)
	}
	ref, err := w.AddRecording(t.Context(), bytes.NewReader(file.Bytes()), "Deploy stalls at migration")
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.Send(t.Context(), "Migration stalls.", domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	root, err := w.Resurrect(t.Context(), domain.NewID(), []string{m.ID}, "Migration stall", "Run it off-peak.", workspace.ResurrectionOptions{Attachments: []domain.MediaRef{ref}})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := w.Reply(t.Context(), root.ID, "Same recording again.", domain.NewID(), ref)
	if err != nil {
		t.Fatal(err)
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
	for _, id := range []string{root.ID, reply.ID} {
		_ = p.PrintfLine("ARTICLE %s", id)
		if _, _, err = p.ReadCodeLine(220); err != nil {
			t.Fatal(err)
		}
		raw := new(bytes.Buffer)
		if _, err = raw.ReadFrom(p.DotReader()); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw.Bytes(), []byte("SECRET-TERMINAL-OUTPUT")) {
			t.Fatal("recording bytes travelled in the article")
		}
		msg, err := mail.ReadMessage(bytes.NewReader(raw.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		header := msg.Header.Get("X-Spindle-Attachment")
		decoded, err := base64.RawStdEncoding.DecodeString(strings.Join(strings.Fields(strings.TrimPrefix(header, "b64:")), ""))
		var got domain.MediaRef
		if err != nil || json.Unmarshal(decoded, &got) != nil {
			t.Fatal("independent reader cannot read the envelope", err)
		}
		if got != ref || got.Kind != "terminal-recording" || got.DurationMS != 2250 || got.Cols != 100 || got.Rows != 30 || got.AltText != "Deploy stalls at migration" {
			t.Fatalf("envelope changed in transit: %+v", got)
		}
		archived, err := (wire.NNTP{Endpoint: news.Endpoint()}).Article(t.Context(), id)
		if err != nil || len(archived.Attachments) != 1 || archived.Attachments[0] != ref {
			t.Fatal("adapter lost the recording envelope", err)
		}
	}
}
