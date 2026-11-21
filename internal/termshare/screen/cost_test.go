package screen

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fuzzMax is the largest input FuzzScreenWrite accepts.
const fuzzMax = 64 << 10

// needCosts skips the slow sweeps unless SCREEN_COSTS is set and -short is
// not. A plain `go test ./...` does not run them; run
// `SCREEN_COSTS=1 go test -run 'Hostile|Huge|Report' ./internal/termshare/screen`.
func needCosts(t *testing.T) {
	t.Helper()
	if testing.Short() || os.Getenv("SCREEN_COSTS") == "" {
		t.Skip("slow sweep: set SCREEN_COSTS=1 (and not -short) to run it")
	}
}

// hostile lists inputs that could cost the emulator a lot of work for few
// input bytes. Each must render within costLimit.
func hostile() map[string]string {
	rep := func(n int, s string) string { return strings.Repeat(s, n) }
	return map[string]string{
		"REP 33333333, 8-bit":                "0\x9b33333333b",
		"REP 33333333, 7-bit":                "0\x1b[33333333b",
		"REP 30000":                          "0\x1b[30000b",
		"REP 65535":                          "0\x1b[65535b",
		"REP 65535 x100":                     rep(100, "0\x1b[65535b"),
		"REP 30000 x1000":                    rep(1000, "0\x1b[30000b"),
		"REP digits 1e1000":                  "0\x1b[" + rep(1000, "9") + "b",
		"REP leading zeros":                  "0\x1b[" + rep(100000, "0") + "5b",
		"REP, C0 inside number":              "0\x1b[9999\n9999\n9999b",
		"REP, colon sub-params":              "0\x1b[1:99999999:99999999b",
		"ICH 33333333":                       "\x1b[33333333@",
		"DCH 33333333":                       "\x1b[33333333P",
		"ECH 33333333":                       "\x1b[33333333X",
		"IL/DL 33333333":                     "\x1b[33333333L\x1b[33333333M",
		"SU/SD 33333333":                     "\x1b[33333333S\x1b[33333333T",
		"CUU/CUD/CUF/CUB/CUP 33333333":       "\x1b[33333333A\x1b[33333333B\x1b[33333333C\x1b[33333333D\x1b[33333333;33333333H",
		"CHT/CBT 33333333":                   "\x1b[33333333I\x1b[33333333Z",
		"8-bit ICH/DCH/IL/DL/SU/SD 33333333": "\x9b33333333@\x9b33333333P\x9b33333333L\x9b33333333M\x9b33333333S\x9b33333333T",
		"param list 100000 x ';'":            "\x1b[" + rep(100000, "1;") + "m",
		"param list 100000 x ':'":            "\x1b[38" + rep(100000, ":2") + "m",
		"SGR repeated 200000":                rep(200000, "\x1b[1;3;4;7;38;2;1;2;3;48;5;9m"),
		"SGR repeated 200000, 8-bit":         rep(200000, "\x9b1;3;4;7;38;2;1;2;3;48;5;9m"),
		"SGR then text 100000":               rep(100000, "\x1b[31mx\x1b[0m"),
		"OSC 2 MiB":                          "\x1b]0;" + rep(2<<20, "t") + "\x07",
		"OSC 2 MiB unterminated":             "\x1b]0;" + rep(2<<20, "t"),
		"OSC 8 2 MiB":                        "\x1b]8;;" + rep(2<<20, "u") + "\x1b\\",
		"OSC 52 2 MiB":                       "\x1b]52;c;" + rep(2<<20, "A") + "\x07",
		"DCS 2 MiB":                          "\x1bP1;2|" + rep(2<<20, "d") + "\x1b\\",
		"DCS 2 MiB unterminated (sixel)":     "\x1bPq" + rep(200000, "#0;2;0;0;0"),
		"APC 2 MiB (kitty)":                  "\x1b_Ga=T,f=100;" + rep(2<<20, "A") + "\x1b\\",
		"OSC x 100000":                       rep(100000, "\x1b]0;a\x07"),
		"DCS x 100000":                       rep(100000, "\x1bPqx\x1b\\"),
		"scroll region + SU 33333333":        "\x1b[2;50r\x1b[33333333S\x1b[33333333T",
		"scroll region toggled 200000":       rep(200000, "\x1b[2;50r\x1b[r"),
		"scroll region + 100000 newlines":    "\x1b[1;100r" + rep(100000, "x\n"),
		"scroll region 1 row + newlines":     "\x1b[5;5r\x1b[5;1H" + rep(100000, "x\n"),
		"scroll region + IL/DL x 50000":      "\x1b[10;90r\x1b[10;1H" + rep(50000, "\x1b[80L\x1b[80M"),
		"scroll region + RI x 100000":        "\x1b[1;100r\x1b[1;1H" + rep(100000, "\x1bM"),
		"left/right margins + ICH x 50000":   "\x1b[?69h\x1b[10;200s" + rep(50000, "\x1b[150@\x1b[150P"),
		"resize requests (CSI t)":            rep(10000, "\x1b[8;100;300t\x1b[8;1;1t"),
		"wide chars":                         rep(1<<18, "世界"),
		"combining marks":                    "e" + rep(1<<19, "\u0301"),
		"cursor addressing 100000":           rep(100000, "\x1b[99;299Hx"),
		"clear screen 100000":                rep(100000, "\x1b[2J\x1b[3J"),
		"alt screen toggle 100000":           rep(100000, "\x1b[?1049h\x1b[?1049l"),
		"tab stops HTS/TBC/CHT 100000":       rep(100000, "\x1bH\x1b[3g\x1b[100I"),
		"DECALN/RIS 100000":                  rep(100000, "\x1b#8\x1bc"),
		"DECSTBM bad params":                 "\x1b[99999;88888r\x1b[0;0r\x1b[3;1r",
	}
}

// TestHostileInputsStayCheap runs every hostile input. The ones whose cost the
// parameter clamp bounds ("33333333" in the name, the huge counts) must stay
// within costLimit. The others cost time linear in their length, which the
// package does not limit (it never drops output; see design.md, Limits): they
// only have to give a valid frame, and the report prints their cost.
func TestHostileInputsStayCheap(t *testing.T) {
	needCosts(t)
	saved := giveUp
	giveUp = 20 * time.Second
	defer func() { giveUp = saved }()
	for name, in := range hostile() {
		if !strings.Contains(name, "2 MiB") && len(in) > fuzzMax {
			in = in[:fuzzMax]
		}
		bounded := strings.Contains(name, "33333333") || strings.HasPrefix(name, "REP digits") || strings.HasPrefix(name, "REP leading")
		t.Run(name, func(t *testing.T) {
			d, f := timed(t, MaxCols, MaxRows, []byte(in))
			if limit := costLimit * raceSlowdown; bounded && d > limit {
				t.Errorf("Write+Frame took %v, limit %v", d, limit)
			}
			if err := f.Validate(); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestHugeStringsStayBounded: strings of 16 MiB (OSC, DCS, APC) must not grow
// the heap with their length.
func TestHugeStringsStayBounded(t *testing.T) {
	needCosts(t)
	chunk := []byte(strings.Repeat("x", 64<<10))
	for name, intro := range map[string]string{
		"OSC": "\x1b]0;", "OSC 52": "\x1b]52;c;", "DCS": "\x1bPq", "APC": "\x1b_G", "SOS": "\x1bX", "PM": "\x1b^",
		"8-bit OSC": "\x9d0;", "8-bit DCS": "\x90q", "8-bit APC": "\x9f",
	} {
		t.Run(name, func(t *testing.T) {
			s := newCharm(MaxCols, MaxRows)
			defer s.(io.Closer).Close()
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			s.Write([]byte(intro))
			for i := 0; i < 256; i++ { // 16 MiB, never terminated
				s.Write(chunk)
			}
			runtime.GC()
			runtime.ReadMemStats(&after)
			if grew := int64(after.HeapAlloc) - int64(before.HeapAlloc); grew > 4<<20 {
				t.Errorf("heap grew by %d MiB after a 16 MiB %s string", grew>>20, name)
			}
			if err := s.Frame().Validate(); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestReportCosts prints the cost of every hostile input and of the corpus.
func TestReportCosts(t *testing.T) {
	needCosts(t)
	giveUp = 3 * time.Second
	all := hostile()
	if os.Getenv("SCREEN_COSTS") == "64k" {
		for k, v := range all {
			all[k] = v[:min(len(v), fuzzMax)]
		}
	}
	files, _ := filepath.Glob(filepath.Join("testdata", "*.in"))
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		all["corpus/"+filepath.Base(p)] = string(b)
	}
	for name, in := range all {
		best, ok := timedBest(in)
		mark := ""
		if !ok {
			mark = " (gave up)"
		}
		fmt.Printf("COST %8.2f ms  %7d B  %s%s\n", float64(best.Microseconds())/1000, len(in), name, mark)
	}
}

func timedBest(in string) (best time.Duration, ok bool) {
	for i := 0; i < 3; i++ {
		d, _, done := timedRaw(MaxCols, MaxRows, []byte(in))
		if !done {
			return d, false
		}
		if i == 0 || d < best {
			best = d
		}
	}
	return best, true
}
