package domain

import (
	"encoding/json"
	"strings"
	"testing"

	"spindle.local/spindle/internal/termshare/cast"
)

func imageRef() MediaRef {
	return MediaRef{AssetID: "asset-1", Hash: strings.Repeat("a", 64), MIMEType: "image/png", Bytes: 123, Width: 20, Height: 10, Filename: "d.png", AltText: "A diagram", AuthorID: "workspace-owner:w", Scope: "private", Locator: "spindle://ns/asset-1"}
}

func recordingRef() MediaRef {
	return MediaRef{Kind: KindTerminalRecording, AssetID: "rec-1", Hash: strings.Repeat("b", 64), MIMEType: RecordingMIMEType, Bytes: 4096, DurationMS: 12500, Cols: 80, Rows: 24, Filename: "terminal-recording.cast", AltText: "Build fails on the cache step", AuthorID: "workspace-owner:w", Scope: "private", Locator: "spindle://ns/rec-1"}
}

// Old articles and caches have no kind. They decode as images and encode to
// exactly the same JSON as before, so payload hashes over them do not change.
func TestOldJSONWithoutKindDecodesAsImageAndKeepsItsBytes(t *testing.T) {
	old := `{"asset_id":"asset-1","hash":"` + strings.Repeat("a", 64) + `","mime_type":"image/png","alt_text":"A diagram","filename":"d.png","author_id":"workspace-owner:w","scope":"private","locator":"spindle://ns/asset-1","bytes":123,"width":20,"height":10}`
	var ref MediaRef
	if err := json.Unmarshal([]byte(old), &ref); err != nil {
		t.Fatal(err)
	}
	if ref.IsRecording() || ref.Kind != "" && ref.Kind != KindImage {
		t.Fatalf("old JSON must decode as an image, got kind %q", ref.Kind)
	}
	if err := ValidateMediaRef(ref); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(ref)
	if string(again) != old {
		t.Fatalf("image JSON changed (payload hash would change):\n%s\n%s", again, old)
	}
	explicit := ref
	explicit.Kind = KindImage
	if err := ValidateMediaRef(explicit); err != nil {
		t.Fatal("explicit image kind must validate: ", err)
	}
}

func TestRecordingValidation(t *testing.T) {
	if err := ValidateMediaRef(recordingRef()); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*MediaRef){
		"png MIME":          func(r *MediaRef) { r.MIMEType = "image/png" },
		"other MIME":        func(r *MediaRef) { r.MIMEType = "text/plain" },
		"oversize":          func(r *MediaRef) { r.Bytes = cast.MaxFileBytes + 1 },
		"empty":             func(r *MediaRef) { r.Bytes = 0 },
		"too long":          func(r *MediaRef) { r.DurationMS = cast.MaxDurationSec*1000 + 1 },
		"negative duration": func(r *MediaRef) { r.DurationMS = -1 },
		"too wide":          func(r *MediaRef) { r.Cols = cast.MaxCols + 1 },
		"too tall":          func(r *MediaRef) { r.Rows = cast.MaxRows + 1 },
		"zero cols":         func(r *MediaRef) { r.Cols = 0 },
		"zero rows":         func(r *MediaRef) { r.Rows = 0 },
		"empty caption":     func(r *MediaRef) { r.AltText = "" },
		"blank caption":     func(r *MediaRef) { r.AltText = "   " },
		"multi-line":        func(r *MediaRef) { r.AltText = "line one\nline two" },
		"long caption":      func(r *MediaRef) { r.AltText = strings.Repeat("x", 241) },
		"pixel size":        func(r *MediaRef) { r.Width = 10 },
		"unknown kind":      func(r *MediaRef) { r.Kind = "video" },
	}
	for name, mutate := range cases {
		ref := recordingRef()
		mutate(&ref)
		if ValidateMediaRef(ref) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	limits := recordingRef()
	limits.Bytes, limits.DurationMS, limits.Cols, limits.Rows = cast.MaxFileBytes, cast.MaxDurationSec*1000, 300, 100
	if err := ValidateMediaRef(limits); err != nil {
		t.Fatal("exact limits must be accepted: ", err)
	}
	// Recording fields on an image, and image MIME types on a recording, are not allowed.
	img := imageRef()
	img.DurationMS = 5
	if ValidateMediaRef(img) == nil {
		t.Error("image with duration accepted")
	}
	img = imageRef()
	img.MIMEType = RecordingMIMEType
	if ValidateMediaRef(img) == nil {
		t.Error("image kind with cast MIME accepted")
	}
}
