package wire

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

func recordingArticle() domain.Article {
	a := envelopeArticle()
	a.Attachments = append(a.Attachments, domain.MediaRef{Kind: domain.KindTerminalRecording, AssetID: "rec-test", Hash: strings.Repeat("c", 64), MIMEType: domain.RecordingMIMEType, Bytes: 4096, DurationMS: 12500, Cols: 80, Rows: 24, Filename: "terminal-recording.cast", AltText: "Build fails — café step", AuthorID: "workspace-owner:test", Scope: "private", Locator: "spindle://workspace/rec-test"})
	a.Time = time.Now().UTC().Truncate(time.Second)
	return a
}

func TestRecordingEnvelopeRoundTripsWithoutBytes(t *testing.T) {
	a := recordingArticle()
	encoded := EncodeArticle(a)
	got, err := DecodeArticle(encoded)
	if err != nil || got.MediaWarning || !reflect.DeepEqual(got.Attachments, a.Attachments) {
		t.Fatalf("recording envelope changed: %+v %v", got.Attachments, err)
	}
	if got.Attachments[1].Kind != domain.KindTerminalRecording || got.Attachments[1].DurationMS != 12500 || got.Attachments[1].Cols != 80 || got.Attachments[1].Rows != 24 {
		t.Fatal("recording fields lost")
	}
	if bytes.Contains(encoded, []byte(`"version"`)) || len(encoded) > 8192 {
		t.Fatal("article carries more than an envelope")
	}
}

func TestInvalidRecordingEnvelopeIsDroppedWithWarning(t *testing.T) {
	a := recordingArticle()
	a.Attachments[1].Cols = 301
	// EncodeArticle does not validate; decode must reject the bad envelope and
	// keep the text and the good image envelope.
	got, err := DecodeArticle(EncodeArticle(a))
	if err != nil || !got.MediaWarning || len(got.Attachments) != 1 || got.Attachments[0].Kind == domain.KindTerminalRecording {
		t.Fatalf("bad recording envelope not dropped: %+v %v", got, err)
	}
}
