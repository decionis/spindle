// Package scan looks for likely secrets in a terminal recording (S6).
//
// A recording is replayed through the screen package. Two texts are scanned:
// the screen text a viewer would see (sampled while the recording plays) and
// the raw output with escape sequences removed, because a secret can be
// printed and then cleared before anyone could see it on a frame.
//
// A Hit says when and where, and which rule matched. It never holds the
// matched text, a part of it, or a hash of it.
package scan

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/screen"
)

// NewScreen builds the emulator a recording is replayed through.
type NewScreen func(cols, rows int) screen.Screen

// Option changes how Scan runs.
type Option func(*config)

type config struct{ newScreen NewScreen }

// WithScreen replaces the default emulator, screen.New. Tests use it to
// substitute a fake.
func WithScreen(n NewScreen) Option { return func(c *config) { c.newScreen = n } }

// Hit is where a likely secret was seen.
type Hit struct {
	TimeMS int64  // recording time in milliseconds
	Line   int    // 1-based screen line; 0 means scrollback (raw output only)
	Rule   string // rule name, for example "private key header"
}

// Hits is a scan result, ordered by time and then line.
type Hits []Hit

// Time formats the hit time as mm:ss (minutes may exceed two digits).
func (h Hit) Time() string {
	s := h.TimeMS / 1000
	if s < 0 {
		s = 0
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

// Where formats the position as "line 3" or "scrollback".
func (h Hit) Where() string {
	if h.Line <= 0 {
		return "scrollback"
	}
	return "line " + strconv.Itoa(h.Line)
}

// String shows the time, position and rule.
func (h Hit) String() string {
	return h.Time() + " (" + h.Where() + "): " + h.Rule
}

const maxListed = 5

// String is the message the person sees (design.md, Failure states). It is
// empty when there are no hits.
func (hs Hits) String() string {
	if len(hs) == 0 {
		return ""
	}
	items := make([]string, 0, maxListed)
	for i, h := range hs {
		if i == maxListed {
			break
		}
		items = append(items, h.Time()+" ("+h.Where()+")")
	}
	if extra := len(hs) - len(items); extra > 0 {
		items = append(items, strconv.Itoa(extra)+" more")
	}
	list := items[0]
	if len(items) > 1 {
		list = strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
	}
	noun := "possible secrets"
	if len(hs) == 1 {
		noun = "possible secret"
	}
	return fmt.Sprintf("%d %s at %s. Review before attaching.", len(hs), noun, list)
}

const (
	// sampleGapMS is the least recording time between periodic screen
	// samples. A state that lasts at least this long is always sampled.
	// Anything shorter is covered by the raw scan.
	sampleGapMS = 250
	// rawLineMax bounds the raw line buffer. When it fills, the older half
	// is dropped, so a secret up to rawLineMax/2 bytes long is always seen.
	rawLineMax = 8192
	// rawScanEvery is how many new bytes may accumulate before a scan.
	rawScanEvery = 4096
	// rawOverlap is how far before the new bytes a raw scan starts, so a
	// secret split across scans is still whole. Longer matches are not
	// guaranteed to be found when they are split across events.
	rawOverlap = 2048
	// coverMS is how far after a raw hit a screen hit of the same rule
	// counts as the same secret.
	coverMS = 2 * sampleGapMS
)

// Scan replays the recording read from r and reports likely secrets. The
// recording is validated and bounded by the cast package. The emulator is
// screen.New unless WithScreen says otherwise; Scan closes it.
func Scan(r io.Reader, opts ...Option) (Hits, error) {
	cfg := config{newScreen: screen.New}
	for _, o := range opts {
		o(&cfg)
	}
	f, err := cast.Read(r)
	if err != nil {
		return nil, err
	}
	scr := cfg.newScreen(f.Header.Width, f.Header.Height)
	defer scr.Close()
	s := &scanner{scr: scr, seen: map[[2]int64]struct{}{}}
	s.raw.rep = map[repKey]struct{}{}

	var prevMS int64
	var lastSample int64
	dirty := false
	for _, e := range f.Events {
		ms := int64(e.Time*1000 + 0.5)
		if dirty && (ms-prevMS >= sampleGapMS || prevMS-lastSample >= sampleGapMS) {
			s.sampleScreen(prevMS)
			lastSample, dirty = prevMS, false
		}
		switch e.Code {
		case "o":
			scr.Write([]byte(e.Data))
			s.raw.feed(e.Data, ms, s)
			dirty = true
		case "r":
			var c, rw int
			if _, err := fmt.Sscanf(e.Data, "%dx%d", &c, &rw); err == nil {
				scr.Resize(c, rw)
			}
		}
		prevMS = ms
	}
	s.raw.flush(s)
	if dirty {
		s.sampleScreen(prevMS)
	}
	return s.result(), nil
}

type scanner struct {
	scr   screen.Screen
	prev  map[string]struct{} // line texts of the previous sampled frame
	seen  map[[2]int64]struct{}
	hits  Hits // screen hits
	rawHs Hits // raw hits
	raw   rawText
}

func (s *scanner) add(dst *Hits, ms int64, line int, rule string) {
	k := [2]int64{ms, int64(line)}
	if _, dup := s.seen[k]; dup {
		return
	}
	s.seen[k] = struct{}{}
	*dst = append(*dst, Hit{TimeMS: ms, Line: line, Rule: rule})
}

// sampleScreen scans the lines of the current frame that were not already on
// the previous sampled frame, so a secret that stays on screen, or scrolls,
// is reported once.
func (s *scanner) sampleScreen(ms int64) {
	fr := s.scr.Frame()
	cur := make(map[string]struct{}, len(fr.Lines))
	for i, l := range fr.Lines {
		text := l.Text()
		if text == "" {
			continue
		}
		cur[text] = struct{}{}
		if _, old := s.prev[text]; old {
			continue
		}
		for _, m := range matchLine([]byte(text)) {
			s.add(&s.hits, ms, i+1, ruleList[m.rule].name)
		}
	}
	s.prev = cur
}

// result merges the hits. A raw hit is dropped when a screen hit of the same
// rule was found shortly after it: that is the same secret seen on screen.
func (s *scanner) result() Hits {
	out := append(Hits(nil), s.hits...)
	for _, rh := range s.rawHs {
		covered := false
		for _, sh := range s.hits {
			if sh.Rule == rh.Rule && sh.TimeMS >= rh.TimeMS && sh.TimeMS-rh.TimeMS <= coverMS {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, rh)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.TimeMS != b.TimeMS {
			return a.TimeMS < b.TimeMS
		}
		if (a.Line == 0) != (b.Line == 0) {
			return b.Line == 0
		}
		return a.Line < b.Line
	})
	return out
}
