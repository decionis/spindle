package media

import (
	"bytes"
	"testing"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
)

func castBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := cast.NewWriter(&b, cast.Header{Version: 2, Width: 80, Height: 24, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteEvent(cast.Event{Time: 0.5, Code: "o", Data: "hi"}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRecordingScanIsKeptWithTheRecordingAndDeletedWithIt(t *testing.T) {
	for name, root := range map[string]string{"disk": t.TempDir(), "memory": ""} {
		t.Run(name, func(t *testing.T) {
			s, err := Open(root, "test")
			if err != nil {
				t.Fatal(err)
			}
			first, err := s.ImportRecording(t.Context(), bytes.NewReader(castBytes(t)), "first", "owner")
			if err != nil {
				t.Fatal(err)
			}
			second, err := s.ImportRecording(t.Context(), bytes.NewReader(castBytes(t)), "second", "owner")
			if err != nil {
				t.Fatal(err)
			}
			if got := s.Recordings(); len(got) != 0 {
				t.Fatalf("recordings without a scan were listed: %d", len(got))
			}
			now := time.Now()
			if err := s.SaveRecordingScan(first.AssetID, RecordingScan{Created: now, Hits: []ScanHit{{TimeMS: 41000, Line: 3, Rule: "r"}}}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveRecordingScan(second.AssetID, RecordingScan{Created: now.Add(time.Second)}); err != nil {
				t.Fatal(err)
			}
			got := s.Recordings()
			if len(got) != 2 || got[0].Ref.AssetID != second.AssetID || len(got[1].Scan.Hits) != 1 || got[1].Scan.Hits[0].Line != 3 {
				t.Fatalf("%+v", got)
			}
			if err := s.Delete(second.AssetID); err != nil {
				t.Fatal(err)
			}
			if got := s.Recordings(); len(got) != 1 || got[0].Ref.AssetID != first.AssetID {
				t.Fatalf("deleted recording still listed: %+v", got)
			}
		})
	}
}
