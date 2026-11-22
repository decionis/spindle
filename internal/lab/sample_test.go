package lab

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

var update = flag.Bool("update", false, "rewrite docs/study/*.txt from the sample tables")

func sampleFor(t *testing.T, name string) Sample {
	t.Helper()
	s, ok := LookupSample(name)
	if !ok {
		t.Fatalf("sample %q is not defined", name)
	}
	return s
}

func TestSampleNamesAreRetryAndCache(t *testing.T) {
	if got := strings.Join(SampleNames(), ","); got != "retry,cache" {
		t.Fatalf("SampleNames = %q", got)
	}
	if _, ok := LookupSample("nope"); ok {
		t.Fatal("unknown sample was found")
	}
}

// The transcript files are generated from the same table the seed uses. A hand
// edit of either one fails here. Run `go test ./internal/lab -run Transcript
// -update` after changing a table.
func TestTranscriptFilesMatchSeedTables(t *testing.T) {
	for _, name := range SampleNames() {
		path := filepath.Join("..", "..", "docs", "study", name+".txt")
		want := sampleFor(t, name).Transcript()
		if *update {
			if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s differs from the %s sample table; regenerate with -update", path, name)
		}
	}
}

func TestTranscriptHasNoHintsAndIsInTimeOrder(t *testing.T) {
	for _, name := range SampleNames() {
		s := sampleFor(t, name)
		lines := strings.Split(strings.TrimRight(s.Transcript(), "\n"), "\n")
		if len(lines) != len(s.Lines) {
			t.Fatalf("%s: %d transcript lines for %d messages", name, len(lines), len(s.Lines))
		}
		prev := ""
		for i, line := range lines {
			if len(line) < 20 || line[0] != '[' || line[17] != ']' || line[18] != ' ' {
				t.Fatalf("%s line %d is not '[YYYY-MM-DD HH:MM] nick: text': %q", name, i, line)
			}
			if line[1:17] < prev {
				t.Errorf("%s line %d is out of time order", name, i)
			}
			prev = line[1:17]
			if want := "[" + s.Lines[i].When + "] " + s.Lines[i].Nick + ": " + s.Lines[i].Text; line != want {
				t.Errorf("%s line %d carries more than time, nick and text: %q", name, i, line)
			}
		}
	}
}

func TestSampleTablesAreWellFormed(t *testing.T) {
	for _, name := range SampleNames() {
		s := sampleFor(t, name)
		if len(s.History) < 3 || len(s.History) > 4 {
			t.Errorf("%s: %d history decisions", name, len(s.History))
		}
		if s.Target < 0 || s.Target >= len(s.History) {
			t.Fatalf("%s: target %d", name, s.Target)
		}
		next := 0
		for i, d := range s.History {
			if len(d.Sources) < 3 || len(d.Sources) > 8 {
				t.Errorf("%s decision %d has %d sources", name, i, len(d.Sources))
			}
			if d.Title == "" || d.Summary == "" {
				t.Errorf("%s decision %d lacks a title or summary", name, i)
			}
			for _, src := range d.Sources {
				if src < next || src > d.Through || d.Through >= s.HistoryLines {
					t.Errorf("%s decision %d: source %d outside its day (%d..%d)", name, i, src, next, d.Through)
				}
			}
			next = d.Through + 1
		}
		if next != s.HistoryLines {
			t.Errorf("%s: decisions cover %d of %d history lines", name, next, s.HistoryLines)
		}
		if n := len(s.Live.Sources); n < 3 || n > 8 {
			t.Errorf("%s: live decision has %d sources", name, n)
		}
		for _, src := range s.Live.Sources {
			if src < s.HistoryLines || src >= len(s.Lines) {
				t.Errorf("%s: live source %d is not a live line", name, src)
			}
		}
		for i, l := range s.Lines {
			if !utf8.ValidString(l.Text) || len(l.Text) > 340 || strings.ContainsAny(l.Text, "\n\t\r") {
				t.Errorf("%s line %d is not a valid IRC message", name, i)
			}
			if i < s.HistoryLines && !strings.HasPrefix(l.When, "2026-11-1") {
				t.Errorf("%s line %d: history should be on earlier days: %s", name, i, l.When)
			}
		}
	}
}

func speakers(s Sample) map[string]bool {
	m := map[string]bool{}
	for _, l := range s.Lines {
		m[l.Nick] = true
	}
	return m
}

func within(a, b, pct float64) bool {
	if a < b {
		a, b = b, a
	}
	return a <= b*(1+pct/100)
}

func meanLen(lines []SampleLine) float64 {
	total := 0
	for _, l := range lines {
		total += utf8.RuneCountInString(l.Text)
	}
	return float64(total) / float64(len(lines))
}

func TestRetryAndCacheSamplesAreBalanced(t *testing.T) {
	a, b := sampleFor(t, "retry"), sampleFor(t, "cache")
	if len(speakers(a)) != len(speakers(b)) {
		t.Errorf("speakers: %d vs %d", len(speakers(a)), len(speakers(b)))
	}
	for nick := range speakers(a) {
		if speakers(b)[nick] {
			t.Errorf("both samples use the nick %q; participants would carry it over", nick)
		}
	}
	if len(a.History) != len(b.History) {
		t.Errorf("decisions: %d vs %d", len(a.History), len(b.History))
	}
	if !within(float64(len(a.Lines)), float64(len(b.Lines)), 10) {
		t.Errorf("messages: %d vs %d", len(a.Lines), len(b.Lines))
	}
	if !within(float64(len(a.Lines)-a.HistoryLines), float64(len(b.Lines)-b.HistoryLines), 10) {
		t.Errorf("live messages differ by more than 10%%")
	}
	if !within(float64(a.HistoryLines), float64(b.HistoryLines), 10) {
		t.Errorf("history messages differ by more than 10%%")
	}
	if !within(meanLen(a.Lines), meanLen(b.Lines), 10) {
		t.Errorf("mean line length: %.1f vs %.1f", meanLen(a.Lines), meanLen(b.Lines))
	}
	if !within(meanLen(a.Lines[a.HistoryLines:]), meanLen(b.Lines[b.HistoryLines:]), 10) {
		t.Errorf("mean live line length differs by more than 10%%")
	}
	if len(a.Live.Sources) != len(b.Live.Sources) {
		t.Errorf("live source counts: %d vs %d", len(a.Live.Sources), len(b.Live.Sources))
	}
	if len(a.History[a.Target].Sources) != len(b.History[b.Target].Sources) {
		t.Errorf("target source counts differ")
	}
	if a.Target != b.Target {
		t.Errorf("target is decision %d vs %d", a.Target, b.Target)
	}
}

func TestTargetReasonsAreBuried(t *testing.T) {
	var fractions []float64
	for _, name := range SampleNames() {
		s := sampleFor(t, name)
		srcs := s.History[s.Target].Sources
		for _, i := range srcs {
			if i < 5 || i >= len(s.Lines)-5 {
				t.Errorf("%s: target reason at line %d of %d is in the first or last 5", name, i, len(s.Lines))
			}
		}
		fractions = append(fractions, float64(srcs[0])/float64(len(s.Lines)))
		// the live decision must not already be saved, and no history decision may cover live lines
		for _, d := range s.History {
			if d.Through >= s.HistoryLines {
				t.Errorf("%s: a history decision reaches into the live chat", name)
			}
		}
	}
	if d := fractions[0] - fractions[1]; d > 0.05 || d < -0.05 {
		t.Errorf("target reasons start at %.2f vs %.2f of the transcript", fractions[0], fractions[1])
	}
}

func TestSamplesAreFictional(t *testing.T) {
	for _, name := range SampleNames() {
		s := sampleFor(t, name)
		text := strings.ToLower(s.Transcript())
		for _, d := range s.History {
			text += strings.ToLower(d.Title + d.Summary)
		}
		for _, real := range []string{"redis", "memcache", "kubernetes", "jenkins", "github", "slack", "aws", "stripe", "google", "microsoft", "amazon", "varnish", "cloudflare"} {
			if strings.Contains(text, real) {
				t.Errorf("%s mentions %q", name, real)
			}
		}
	}
}

// The observer key quotes transcript lines. Every quoted line must exist in
// its sample, and every target and live source line must be quoted.
func TestAnswerKeyQuotesRealLines(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "study", "answer-key.md"))
	if err != nil {
		t.Fatal(err)
	}
	key := string(raw)
	if !strings.Contains(strings.ToLower(key), "do not show this file to participants") {
		t.Error("the key must say it is not for participants")
	}
	sections := map[string]string{}
	for name, heading := range map[string]string{"retry": "## Sample A", "cache": "## Sample B"} {
		i := strings.Index(key, heading)
		if i < 0 {
			t.Fatalf("no %q section", heading)
		}
		end := len(key)
		if j := strings.Index(key[i+1:], "\n## "); j >= 0 {
			end = i + 1 + j
		}
		sections[name] = key[i:end]
	}
	for _, name := range SampleNames() {
		s := sampleFor(t, name)
		section := sections[name]
		var quoted []string
		for _, line := range strings.Split(section, "\n") {
			if rest, ok := strings.CutPrefix(line, "- `["); ok {
				quoted = append(quoted, "["+strings.TrimSuffix(rest, "`"))
			}
		}
		have := map[string]bool{}
		for _, l := range strings.Split(strings.TrimRight(s.Transcript(), "\n"), "\n") {
			have[l] = true
		}
		for _, q := range quoted {
			if !have[q] {
				t.Errorf("%s key quotes a line that is not in the transcript: %q", name, q)
			}
		}
		want := append(append([]int(nil), s.History[s.Target].Sources...), s.Live.Sources...)
		if len(quoted) != len(want) {
			t.Errorf("%s key quotes %d lines, want %d", name, len(quoted), len(want))
		}
		for _, i := range want {
			l := s.Lines[i]
			line := "[" + l.When + "] " + l.Nick + ": " + l.Text
			if !strings.Contains(section, "- `"+line+"`") {
				t.Errorf("%s key does not quote source line %d", name, i)
			}
		}
		if !strings.Contains(section, s.History[s.Target].Title) || !strings.Contains(section, s.Live.Title) {
			t.Errorf("%s key does not name the target and live decisions", name)
		}
	}
}
