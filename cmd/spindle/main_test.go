package main

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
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
	end := strings.Index(string(src), "\nfunc usage(")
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
	var b strings.Builder
	usage(&b)
	return b.String()
}

func TestMigrateCommandUpgradesLegacyDatabaseAndExits(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TABLE operations (id TEXT NOT NULL, workspace_id TEXT NOT NULL, payload_hash TEXT NOT NULL, message_id TEXT NOT NULL, source_ids TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'queued', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(workspace_id,id));
CREATE TABLE deliveries (id INTEGER PRIMARY KEY AUTOINCREMENT, operation_id TEXT NOT NULL, text TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'queued', created_at INTEGER NOT NULL);
INSERT INTO operations VALUES ('old-op','w','h','<old@x>','',  'posting',1,1);`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := run([]string{"migrate", "--data", dir}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err = sql.Open("sqlite", filepath.Join(dir, "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err = db.QueryRow("SELECT count(*) FROM pragma_table_info('operations') WHERE name='payload'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("payload column not added: %d %v", n, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM operations WHERE id='old-op'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("legacy row lost: %d %v", n, err)
	}
	// migrate must not leave the data directory locked or start servers.
	if err := run([]string{"migrate", "--data", dir}); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
}

func TestMigrateCommandWithoutDatabaseCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"migrate", "--data", dir}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("migrate created files in an empty data directory: %v", entries)
	}
	if err := run([]string{"migrate"}); err == nil {
		t.Fatal("--data is required")
	}
}

// runCLI runs exitCode and returns what it wrote. The flag package writes its
// own messages to os.Stderr, so that is captured too and returned as flagOut.
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr, flagOut string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	var out, errb strings.Builder
	func() {
		defer func() { os.Stderr = old }()
		code = exitCode(args, &out, &errb)
	}()
	w.Close()
	b, _ := io.ReadAll(r)
	return code, out.String(), errb.String(), string(b)
}

func TestSubcommandHelpExitsZeroWithoutErrorLine(t *testing.T) {
	for _, args := range [][]string{
		{"demo", "--help"}, {"demo", "-h"}, {"tui", "--help"}, {"recover", "--help"},
		{"serve", "--help"}, {"snapshot", "--help"}, {"ascii", "--help"}, {"migrate", "--help"},
		{"play", "--help"}, {"record", "--help"}, {"share", "--help"},
	} {
		code, stdout, stderr, flagOut := runCLI(t, args...)
		if code != 0 {
			t.Errorf("%v: exit %d, want 0", args, code)
		}
		all := stdout + stderr + flagOut
		if strings.Contains(all, "help requested") {
			t.Errorf("%v: prints the flag package's error line:\n%s", args, all)
		}
		if strings.Contains(stderr, "spindle:") {
			t.Errorf("%v: prints an error line: %q", args, stderr)
		}
		if !strings.Contains(all, "Usage") || !strings.Contains(all, "-") {
			t.Errorf("%v: options not printed:\n%s", args, all)
		}
	}
}

func TestUnknownCommandPrintsOnlyTheErrorAndHint(t *testing.T) {
	code, stdout, stderr, flagOut := runCLI(t, "bogus")
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	if stdout != "" || flagOut != "" {
		t.Errorf("stdout must be empty, got %q (%q)", stdout, flagOut)
	}
	if !strings.HasPrefix(stderr, "spindle: unknown command \"bogus\"") || !strings.Contains(stderr, "Run spindle --help for commands.") {
		t.Errorf("stderr = %q", stderr)
	}
	if strings.Contains(stderr, "spindle demo") {
		t.Errorf("stderr contains the full usage: %q", stderr)
	}
}

func TestBadFlagExitsTwoAndPrintsOnce(t *testing.T) {
	code, stdout, stderr, flagOut := runCLI(t, "demo", "--nope")
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q", stdout)
	}
	if n := strings.Count(stderr+flagOut, "flag provided but not defined: -nope"); n != 1 {
		t.Errorf("flag message printed %d times:\n%s%s", n, stderr, flagOut)
	}
}

func TestOtherErrorsExitOne(t *testing.T) {
	code, _, stderr, _ := runCLI(t, "migrate")
	if code != 1 || !strings.HasPrefix(stderr, "spindle: migrate requires --data DIR") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestHelpEntryPointsPrintUsageOnStdout(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"-h"}, {"help"}} {
		code, stdout, stderr, flagOut := runCLI(t, args...)
		if code != 0 {
			t.Errorf("%v: exit %d, want 0", args, code)
		}
		if !strings.Contains(stdout, "spindle demo") || !strings.Contains(stdout, "spindle version") {
			t.Errorf("%v: usage not on stdout: %q", args, stdout)
		}
		if stderr != "" || flagOut != "" {
			t.Errorf("%v: stderr = %q %q", args, stderr, flagOut)
		}
	}
}

func TestUsageDescriptionsShareOneColumn(t *testing.T) {
	_, stdout, _, _ := runCLI(t, "--help")
	column := -1
	for _, line := range strings.Split(stdout, "\n") {
		if !strings.HasPrefix(line, "  spindle ") {
			continue
		}
		// The description follows the first run of two or more spaces.
		i2 := strings.Index(line[2:], "  ")
		if i2 < 0 {
			t.Errorf("no description column in %q", line)
			continue
		}
		start := 2 + i2
		for start < len(line) && line[start] == ' ' {
			start++
		}
		if column < 0 {
			column = start
		} else if start != column {
			t.Errorf("description starts at column %d, want %d: %q", start, column, line)
		}
	}
	if column < 0 {
		t.Fatal("no command lines found")
	}
}
