package screen

import (
	"hash/fnv"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// feedChunks writes data in pieces. size > 0 uses fixed pieces, size == 0
// uses the whole slice, and size < 0 uses random split points from r.
func feedChunks(s Screen, data []byte, size int, r *rand.Rand) {
	for len(data) > 0 {
		n := len(data)
		switch {
		case size > 0:
			n = min(size, len(data))
		case size < 0:
			n = 1 + r.Intn(len(data))
			if n > 64 {
				n = 1 + r.Intn(64)
			}
		}
		s.Write(data[:n])
		data = data[n:]
	}
}

// renderChunked runs one full scenario: write the first part, resize, write
// the rest, take a Frame. The resize always happens at the same byte offset,
// so only the chunking differs between runs.
func renderChunked(t *testing.T, c candidate, data []byte, size int, seed int64, cut int, cols, rows int) Frame {
	t.Helper()
	s := c.new(testCols, testRows)
	if cl, ok := s.(io.Closer); ok {
		defer cl.Close()
	}
	r := rand.New(rand.NewSource(seed))
	feedChunks(s, data[:cut], size, r)
	s.Resize(cols, rows)
	feedChunks(s, data[cut:], size, r)
	return s.Frame()
}

// FuzzScreenWrite checks S8: whatever bytes arrive, however they are split,
// the Frame stays inside the allowlist and the size limits, and the text does
// not depend on how the bytes were chunked.
func FuzzScreenWrite(f *testing.F) {
	seeds, _ := filepath.Glob(filepath.Join("testdata", "*.in"))
	for _, p := range seeds {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			t.Skip()
		}
		h := fnv.New64a()
		h.Write(data)
		sum := h.Sum64()
		cut := 0
		if len(data) > 0 {
			cut = int(sum % uint64(len(data)+1))
		}
		// Sizes from the hash, including values past the limits, which Resize clamps.
		cols := 1 + int((sum>>8)%uint64(MaxCols+20))
		rows := 1 + int((sum>>24)%uint64(MaxRows+20))

		for _, c := range candidates() {
			var ref string
			for i, size := range []int{0, 1, -1, -1, 7} {
				fr := renderChunked(t, c, data, size, int64(sum)+int64(i), cut, cols, rows)
				if err := fr.Validate(); err != nil {
					t.Fatalf("%s chunk=%d: %v", c.name, size, err)
				}
				if fr.Cols > MaxCols || fr.Rows > MaxRows {
					t.Fatalf("%s chunk=%d: frame %dx%d exceeds limit", c.name, size, fr.Cols, fr.Rows)
				}
				if i == 0 {
					ref = fr.Text()
				} else if got := fr.Text(); got != ref {
					t.Fatalf("%s: text depends on chunking (chunk=%d, cut=%d, resize %dx%d)\nwhole: %q\nchunk: %q",
						c.name, size, cut, cols, rows, ref, got)
				}
			}
		}
	})
}
