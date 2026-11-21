package scan

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/telegram"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/screen"
)

// Fake secrets are assembled at run time so no source line looks like one to
// a secret scanner.
var (
	pemHead = func(kind string) string { return "-----BEGIN " + kind + "PRIVATE" + " KEY-----" }
	awsKey  = "AK" + "IA" + strings.Repeat("Q7", 8)
	ghTok   = "gh" + "p_" + strings.Repeat("aB3", 12)
	ghPAT   = "github" + "_pat_" + strings.Repeat("Zy9_", 8)
	slackT  = "xo" + "xb-" + strings.Repeat("12345", 4) + "-abcdefghij"
	gKey    = "AI" + "za" + strings.Repeat("Sy1-", 8) + "Qwe"
	stripeK = "sk" + "_live_" + strings.Repeat("4eC3", 7)
	jwtTok  = "ey" + "J" + strings.Repeat("hbGci", 3) + "." + "ey" + "J" + strings.Repeat("zdWIi", 3) + "." + strings.Repeat("Sfl_K", 3)
	tgTok   = "123456789" + ":" + "AA" + strings.Repeat("Hq7_x", 7)
	passAss = "pass" + "word=" + "hunter2hunter2"
)

type ev struct {
	t    float64
	data string
}

func cast_(t testing.TB, cols, rows int, evs ...ev) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := cast.NewWriter(&b, cast.Header{Version: 2, Width: cols, Height: rows, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if err := w.WriteOutput(e.t, e.data); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

func run(t testing.TB, rec []byte) Hits {
	t.Helper()
	h, err := Scan(bytes.NewReader(rec))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func hasRule(h Hits, rule string) bool {
	for _, x := range h {
		if x.Rule == rule {
			return true
		}
	}
	return false
}

var rules = []struct {
	name     string
	positive string
	near     string
}{
	{"private key header", pemHead("RSA "), "-----BEGIN PUB" + "LIC KEY-----"},
	{"private key header", pemHead("EC "), "-----BEGIN CERTIFICATE-----"},
	{"private key header", pemHead("OPENSSH "), "BEGIN " + "OPENSSH PRIVATE" + " KEY"},
	{"private key header", pemHead(""), "-----BEGIN PRIVATE-----"},
	{"private key header", pemHead("ENCRYPTED "), "-----BEGIN ENCRYPTED DATA-----"},
	{"AWS access key ID", awsKey, awsKey[:19]},
	{"AWS access key ID", "AS" + "IA" + strings.Repeat("Q7", 8), "AK" + "IB" + strings.Repeat("Q7", 8)},
	{"GitHub token", ghTok, ghTok[:20]},
	{"GitHub token", "gh" + "o_" + strings.Repeat("aB3", 12), "ghx_" + strings.Repeat("aB3", 12)},
	{"GitHub token", "gh" + "u_" + strings.Repeat("aB3", 12), "gh" + "u_short"},
	{"GitHub token", "gh" + "s_" + strings.Repeat("aB3", 12), "gh" + "s-" + strings.Repeat("aB3", 12)},
	{"GitHub token", "gh" + "r_" + strings.Repeat("aB3", 12), "gh" + "r_" + strings.Repeat("aB3", 2)},
	{"GitHub token", ghPAT, "github" + "_pat_short"},
	{"Slack token", slackT, "xox" + "z-" + strings.Repeat("12345", 4)},
	{"Slack token", "xo" + "xp-" + strings.Repeat("12345", 4), "xo" + "xp-1"},
	{"Slack token", "xo" + "xa-" + strings.Repeat("12345", 4), "xo" + "xa" + strings.Repeat("12345", 4)},
	{"Slack token", "xo" + "xr-" + strings.Repeat("12345", 4), "xo" + "xr-"},
	{"Google API key", gKey, gKey[:30]},
	{"Stripe secret key", stripeK, "sk" + "_test_" + strings.Repeat("4eC3", 7)},
	{"JSON Web Token", jwtTok, "ey" + "J" + strings.Repeat("hbGci", 3) + ".short"},
	{"credential assignment", passAss, "pass" + "word="},
	{"credential assignment", "sec" + "ret: s3cr3tvalue", "sec" + "ret:"},
	{"credential assignment", "to" + "ken=abc123def", "to" + "ken= "},
	{"Telegram bot token", tgTok, "123456789:short"},
}

func TestRules(t *testing.T) {
	for i, r := range rules {
		t.Run(fmt.Sprintf("%d %s", i, r.name), func(t *testing.T) {
			pos := run(t, cast_(t, 80, 10, ev{0.5, "$ echo hi\r\n"}, ev{1.0, r.positive + "\r\n"}))
			if !hasRule(pos, r.name) {
				t.Fatalf("positive not found: %v", pos)
			}
			neg := run(t, cast_(t, 80, 10, ev{0.5, "$ echo hi\r\n"}, ev{1.0, r.near + "\r\n"}))
			if hasRule(neg, r.name) {
				t.Fatalf("near miss reported: %v", neg)
			}
		})
	}
}

func TestEveryRuleHasATest(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range rules {
		seen[r.name] = true
	}
	for _, r := range ruleList {
		if !seen[r.name] {
			t.Errorf("rule %q has no test", r.name)
		}
	}
}

// The Telegram rule must accept what internal/telegram accepts.
func TestTelegramRuleMatchesAPIFormat(t *testing.T) {
	if _, err := telegram.NewAPI(tgTok, ""); err != nil {
		t.Fatalf("test token is not valid for telegram: %v", err)
	}
}

func TestPositionsAndFormat(t *testing.T) {
	rec := cast_(t, 80, 10,
		ev{1, "line one\r\n"},
		ev{2, "line two\r\n"},
		ev{41.2, "key " + awsKey + "\r\n"},
		ev{70, "\r\n"},
		ev{70.5, ghTok + "\r\n"},
	)
	h := run(t, rec)
	if len(h) != 2 {
		t.Fatalf("hits = %v", h)
	}
	if h[0].TimeMS != 41200 || h[0].Line != 3 || h[0].Rule != "AWS access key ID" {
		t.Errorf("first = %+v", h[0])
	}
	if h[1].TimeMS != 70500 || h[1].Line != 5 {
		t.Errorf("second = %+v", h[1])
	}
	if h[0].Time() != "00:41" || h[1].Time() != "01:10" {
		t.Errorf("times %q %q", h[0].Time(), h[1].Time())
	}
	want := "2 possible secrets at 00:41 (line 3) and 01:10 (line 5). Review before attaching."
	if h.String() != want {
		t.Errorf("String() = %q", h.String())
	}
}

func TestStringShapes(t *testing.T) {
	one := Hits{{TimeMS: 61000, Line: 12, Rule: "x"}}
	if got := one.String(); got != "1 possible secret at 01:01 (line 12). Review before attaching." {
		t.Error(got)
	}
	three := Hits{{TimeMS: 1000, Line: 1}, {TimeMS: 2000, Line: 0}, {TimeMS: 3000, Line: 2}}
	if got := three.String(); got != "3 possible secrets at 00:01 (line 1), 00:02 (scrollback) and 00:03 (line 2). Review before attaching." {
		t.Error(got)
	}
	if got := (Hits{}).String(); got != "" {
		t.Errorf("empty = %q", got)
	}
}

// Nothing a Hit or its text shows may contain the secret or an 8-char piece.
func TestNoSecretInOutput(t *testing.T) {
	for i, r := range rules {
		h := run(t, cast_(t, 100, 10, ev{1, r.positive + "\r\n"}))
		if len(h) == 0 {
			t.Fatalf("rule %d: no hit", i)
		}
		var shown []string
		shown = append(shown, h.String(), fmt.Sprintf("%v|%+v|%#v", h, h, h))
		for _, x := range h {
			shown = append(shown, x.String(), x.Time(), x.Rule, fmt.Sprintf("%v %+v %#v", x, x, x))
		}
		all := strings.Join(shown, "\n")
		for j := 0; j+8 <= len(r.positive); j++ {
			if strings.Contains(all, r.positive[j:j+8]) {
				t.Fatalf("rule %d output contains piece %q", i, r.positive[j:j+8])
			}
		}
	}
}

func TestErasedSecretStillFound(t *testing.T) {
	cases := map[string][]ev{
		"CSI 2K":       {{0.1, "key " + awsKey}, {0.15, "\x1b[2K\r"}, {0.2, "done\r\n"}},
		"overwritten":  {{0.1, "key " + awsKey}, {0.15, "\r" + strings.Repeat("x", 40)}},
		"clear screen": {{0.1, "key " + awsKey + "\r\n"}, {0.15, "\x1b[2J\x1b[H"}},
	}
	for name, evs := range cases {
		t.Run(name, func(t *testing.T) {
			h := run(t, cast_(t, 80, 10, evs...))
			if !hasRule(h, "AWS access key ID") {
				t.Fatalf("not found: %v", h)
			}
			// the screen never showed it for long, so it is a raw hit
			if h[0].Line != 0 || h[0].TimeMS != 100 {
				t.Errorf("hit = %+v", h[0])
			}
		})
	}
}

func TestEscapesInsideSecretDoNotHideIt(t *testing.T) {
	h := run(t, cast_(t, 80, 10, ev{1, awsKey[:6] + "\x1b[1m" + awsKey[6:10] + "\x1b]0;title\x07" + awsKey[10:] + "\r\n"}))
	if !hasRule(h, "AWS access key ID") {
		t.Fatalf("not found: %v", h)
	}
}

func TestSecretSplitAcrossEvents(t *testing.T) {
	rec := cast_(t, 80, 10,
		ev{1, "key " + awsKey[:7]}, ev{1.1, awsKey[7:13]}, ev{1.2, awsKey[13:] + "\r\n"})
	h := run(t, rec)
	if len(h) != 1 {
		t.Fatalf("hits = %v", h)
	}
	// split then erased: only the raw stream can see it
	rec = cast_(t, 80, 10,
		ev{1, awsKey[:7]}, ev{1.01, awsKey[7:]}, ev{1.02, "\x1b[2K\r"})
	h = run(t, rec)
	if len(h) != 1 || h[0].Line != 0 {
		t.Fatalf("hits = %v", h)
	}
}

func TestLongSecretIsReportedOnce(t *testing.T) {
	var evs []ev
	for i := 0; i < len(jwtTok); i += 5 {
		evs = append(evs, ev{float64(i) / 100, jwtTok[i:min(i+5, len(jwtTok))]})
	}
	evs = append(evs, ev{5, "\r\n"})
	h := run(t, cast_(t, 200, 10, evs...))
	n := 0
	for _, x := range h {
		if x.Rule == "JSON Web Token" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("hits = %v", h)
	}
}

func TestStaysOnScreenIsOneHit(t *testing.T) {
	rec := cast_(t, 80, 10, ev{1, awsKey + "\r\n"}, ev{10, "a\r\n"}, ev{20, "b\r\n"}, ev{30, "c\r\n"})
	if h := run(t, rec); len(h) != 1 {
		t.Fatalf("hits = %v", h)
	}
}

func TestNoHitsOnPlainOutput(t *testing.T) {
	h := run(t, cast_(t, 80, 10, ev{1, "$ ls\r\nREADME.md\r\n\x1b[32mok\x1b[0m 12:34:56\r\n"}))
	if len(h) != 0 {
		t.Fatalf("hits = %v", h)
	}
}

func TestBadInput(t *testing.T) {
	if _, err := Scan(strings.NewReader("not a cast")); err == nil {
		t.Fatal("expected error")
	}
}

// A 2 MiB recording must scan in bounded time.
func TestBoundedWork(t *testing.T) {
	var b bytes.Buffer
	w, err := cast.NewWriter(&b, cast.Header{Version: 2, Width: 120, Height: 40, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("The quick brown fox jumps over the lazy dog 0123456789. ", 12) + "\r\n"
	total, n := 0, 0
	for total < cast.MaxOutputBytes-len(line) {
		if err := w.WriteOutput(float64(n)*0.05, line); err != nil {
			t.Fatal(err)
		}
		total += len(line)
		n++
	}
	start := time.Now()
	if _, err := Scan(bytes.NewReader(b.Bytes())); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second*raceSlowdown {
		t.Fatalf("scan took %v", d)
	}
	t.Logf("%d bytes, %d events", total, n)
}

// Many tiny events and one giant line must also stay bounded.
func TestBoundedWorkShapes(t *testing.T) {
	shapes := map[string]func(i int) string{
		"one byte events": func(i int) string { return "a" },
		"one long line":   func(i int) string { return "password=" + strings.Repeat("a", 7) },
		"colon digits":    func(i int) string { return "1234567890:" },
	}
	for name, f := range shapes {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			w, _ := cast.NewWriter(&b, cast.Header{Version: 2, Width: 80, Height: 24, Timestamp: 1})
			total := 0
			for i := 0; total < 1<<20; i++ {
				s := f(i)
				if err := w.WriteOutput(float64(i)*0.0001, s); err != nil {
					break
				}
				total += len(s)
			}
			start := time.Now()
			if _, err := Scan(bytes.NewReader(b.Bytes())); err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d > 2*time.Second*raceSlowdown {
				t.Fatalf("scan took %v", d)
			}
		})
	}
}

// nullScreen does no work, so a scan with it measures only this package.
type nullScreen struct{}

func (nullScreen) Write([]byte)        {}
func (nullScreen) Resize(int, int)     {}
func (nullScreen) Frame() screen.Frame { return screen.Frame{Cols: 1, Rows: 1} }
func (nullScreen) Close() error        { return nil }

// The scan's own work (no emulator) stays well under the limit: 0.2 s in a
// normal run; the race detector slows the regexp engine about 15 times.
func TestOwnWorkBounded(t *testing.T) {
	var b bytes.Buffer
	w, _ := cast.NewWriter(&b, cast.Header{Version: 2, Width: 120, Height: 40, Timestamp: 1})
	line := strings.Repeat("password is not here, port 8080: ok 1234567890:abc ", 18) + "\r\n"
	total := 0
	for n := 0; total < cast.MaxOutputBytes-len(line); n++ {
		if err := w.WriteOutput(float64(n)*0.05, line); err != nil {
			t.Fatal(err)
		}
		total += len(line)
	}
	start := time.Now()
	if _, err := Scan(bytes.NewReader(b.Bytes()), WithScreen(func(int, int) screen.Screen { return nullScreen{} })); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second*raceSlowdown {
		t.Fatalf("scan took %v", d)
	}
}
