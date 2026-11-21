package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hostile is a recording whose output tries every sequence class that S8 says
// must be dropped. "hello" is the only visible text.
func hostile(t *testing.T) string {
	t.Helper()
	data := castBytes(t, 40, 6,
		out(0.1, "\x1b]52;c;ZXZpbC1jbGlwYm9hcmQ=\x07"),                          // OSC 52 clipboard
		out(0.2, "\x1b]8;;https://evil.example/x\x1b\\hello\x1b]8;;\x1b\\\r\n"), // OSC 8 hyperlink
		out(0.3, "\x1b]0;evil-title\x07\x1b]2;evil-title-2\x1b\\"),              // window title
		out(0.4, "\x1bPq#0;2;0;0;0~-\x1b\\"),                                    // Sixel
		out(0.5, "\x1b_Ga=T,f=100;AAAA\x1b\\"),                                  // Kitty graphics
		out(0.6, "\x1b]1337;File=inline=1:AAAA\x07"),                            // iTerm2 image
		out(0.7, "\x07\x1b[?2004h\x1b[?1000h\x1b[6n"),                           // bell, modes, device query
	)
	path := filepath.Join(t.TempDir(), "hostile.cast")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPlayTextPrintsNoCapturedSequenceAndNoEscapeByte(t *testing.T) {
	file := hostile(t)
	for _, args := range [][]string{{"--text", "--file", file}, {"--file", file}} {
		out := &safeBuffer{}
		err := runPlay(stdio{Out: out, Err: &safeBuffer{}}, args)
		if err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if got != "hello\n" {
			t.Fatalf("play %v printed %q, want only the visible text", args, got)
		}
		if strings.ContainsRune(got, 0x1b) || strings.ContainsRune(got, 0x07) {
			t.Fatalf("control byte in %q", got)
		}
		for _, bad := range []string{"evil", "52;c", "ZXZpbC", "1337", "AAAA", "2004", "6n"} {
			if strings.Contains(got, bad) {
				t.Fatalf("%q leaked into the output %q", bad, got)
			}
		}
	}
}

func TestPlayInteractiveDrawsOnlyAllowlistedSequences(t *testing.T) {
	data := castBytes(t, 40, 3, out(0.1, "\x1b[1;31mred\x1b[0m ok\r\n"), out(0.2, "\x1b]52;c;QUJD\x07"))
	file := filepath.Join(t.TempDir(), "c.cast")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		env     map[string]string
		args    []string
		wantSGR bool
	}{
		{"colored", nil, nil, true},
		{"NO_COLOR", map[string]string{"NO_COLOR": "1"}, nil, false},
		{"--text", nil, []string{"--text"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			term := &fakeTerm{}
			o := &safeBuffer{}
			// Skip to the end, then quit.
			in := strings.NewReader("\x1b[C\x1b[Cq")
			err := runPlay(stdio{In: in, Out: o, Err: &safeBuffer{}, InTerm: term, OutTerm: term}, append(tc.args, "--file", file))
			if err != nil {
				t.Fatal(err)
			}
			if term.makeRaw != 1 || term.restores != 1 || term.isRaw() {
				t.Fatalf("makeRaw=%d restores=%d", term.makeRaw, term.restores)
			}
			got := o.String()
			if !strings.Contains(got, "red") || !strings.Contains(got, "ok") {
				t.Fatalf("frame text not drawn: %q", got)
			}
			if strings.Contains(got, "52;c") || strings.Contains(got, "QUJD") {
				t.Fatalf("captured bytes reached the terminal: %q", got)
			}
			if has := strings.Contains(got, "\x1b[0;1;31m"); has != tc.wantSGR {
				t.Fatalf("SGR present = %v, want %v: %q", has, tc.wantSGR, got)
			}
		})
	}
}

func TestPlayRefusesBadArguments(t *testing.T) {
	file := hostile(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "recording ID or --file"},
		{[]string{"--speed", "3", "--file", file}, "--speed must be 1 or 2"},
		{[]string{"--file", file, "also-an-id"}, "either"},
		{[]string{"--file", filepath.Join(t.TempDir(), "missing.cast")}, "missing.cast"},
	} {
		err := runPlay(stdio{Out: &safeBuffer{}, Err: &safeBuffer{}}, tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("play %v: %v, want %q", tc.args, err, tc.want)
		}
	}
}
