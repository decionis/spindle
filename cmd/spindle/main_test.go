package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestHostedConfigurationCannotExposeAnonymousDemo(t *testing.T) {
	t.Setenv("SPINDLE_OWNER_TOKEN", "")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"demo", "--addr", "0.0.0.0:7331"}, "non-loopback"},
		// demo has no hosted flags at all, so it cannot be exposed by one.
		{[]string{"demo", "--public-url", "https://spindle.example"}, "flag provided but not defined"},
		{[]string{"demo", "--tls-cert", "unused.pem"}, "flag provided but not defined"},
		{[]string{"serve", "--public-url", "https://spindle.example"}, "hosted access requires"},
		{[]string{"serve", "--tls-cert", "unused.pem"}, "TLS certificates require"},
	} {
		if err := run(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v", tc.args, err)
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	// Commands are the quoted names in `case` lines of run's dispatcher.
	start := strings.Index(string(src), "switch args[0] {")
	end := strings.Index(string(src), "\nfunc usage()")
	if start < 0 || end < start {
		t.Fatal("cannot find the dispatcher")
	}
	var names []string
	for _, line := range strings.Split(string(src[start:end]), "\n") {
		if !strings.HasPrefix(line, "\tcase ") {
			continue
		}
		for _, q := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "\tcase "), ":"), ",") {
			names = append(names, strings.Trim(strings.TrimSpace(q), `"`))
		}
	}
	if len(names) < 10 {
		t.Fatalf("found only %v", names)
	}
	help := captureUsage(t)
	for _, name := range names {
		if name == "help" || name == "--help" || name == "-h" {
			continue
		}
		if !strings.Contains(help, "spindle "+name) {
			t.Errorf("help does not list %q", name)
		}
	}
	for _, want := range []string{"spindle demo --open ", "spindle version "} {
		if !strings.Contains(help, want) {
			t.Errorf("help is missing %q", want)
		}
	}
}

func captureUsage(t *testing.T) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	usage()
	os.Stdout = old
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}
