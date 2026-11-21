package media

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"spindle.local/spindle/internal/domain"
)

const scanSuffix = ".scan.json"

// ScanHit is where the upload scan saw a likely secret: a time, a line and a
// rule name. It never holds the matched text (S6).
type ScanHit struct {
	TimeMS int64  `json:"time_ms"`
	Line   int    `json:"line"`
	Rule   string `json:"rule"`
}

// RecordingScan is what is kept beside a recording when it is uploaded, so a
// list of recordings can show its hits without rendering anything again.
type RecordingScan struct {
	Created time.Time `json:"created"`
	Hits    []ScanHit `json:"hits"`
}

// SaveRecordingScan stores the upload scan of a recording that is already
// stored. The caller removes the recording when this fails, so a recording
// without a scan is never offered for attaching.
func (s *Service) SaveRecordingScan(id string, scan RecordingScan) error {
	if !domain.ValidAssetID(id) {
		return ErrUnavailable
	}
	scan.Hits = append([]ScanHit{}, scan.Hits...)
	scan.Created = scan.Created.UTC()
	if s.root == "" {
		s.mu.Lock()
		s.scans[id] = scan
		s.mu.Unlock()
		return nil
	}
	return domain.SaveJSON(filepath.Join(s.root, id+scanSuffix), scan)
}

// Recording is a stored recording and its upload scan.
type Recording struct {
	Ref  domain.MediaRef
	Scan RecordingScan
}

// Recordings returns the stored recordings that have a scan, newest first.
// Recordings whose bytes are gone, or that have no scan record, are left out:
// the first cannot be played and the second cannot be reviewed.
func (s *Service) Recordings() []Recording {
	var ids []string
	if s.root == "" {
		s.mu.Lock()
		for id := range s.scans {
			ids = append(ids, id)
		}
		s.mu.Unlock()
	} else {
		entries, err := os.ReadDir(s.root)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if name, ok := strings.CutSuffix(e.Name(), scanSuffix); ok && domain.ValidAssetID(name) {
				ids = append(ids, name)
			}
		}
	}
	var out []Recording
	for _, id := range ids {
		ref, err := s.Ref(id)
		if err != nil || !ref.IsRecording() || !s.Exists(id) {
			continue
		}
		scan, err := s.recordingScan(id)
		if err != nil {
			continue
		}
		out = append(out, Recording{ref, scan})
	}
	slices.SortFunc(out, func(a, b Recording) int {
		if c := b.Scan.Created.Compare(a.Scan.Created); c != 0 {
			return c
		}
		return strings.Compare(b.Ref.AssetID, a.Ref.AssetID)
	})
	return out
}

func (s *Service) recordingScan(id string) (RecordingScan, error) {
	if s.root == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		scan, ok := s.scans[id]
		if !ok {
			return RecordingScan{}, ErrUnavailable
		}
		return scan, nil
	}
	f, err := os.OpenInRoot(s.root, id+scanSuffix)
	if err != nil {
		return RecordingScan{}, ErrUnavailable
	}
	defer f.Close()
	var scan RecordingScan
	if err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&scan); err != nil {
		return RecordingScan{}, errors.New("recording scan record is unreadable")
	}
	return scan, nil
}
