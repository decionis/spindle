package azure_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef01234567"

func writeFile(t *testing.T, name, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func shellFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Azure scripts run on Linux")
	}
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMPDIR", root)
	return root
}

func vmFixture(t *testing.T) string {
	t.Helper()
	root := shellFixture(t)
	t.Setenv("SPINDLE_REPO_DIR", root)
	t.Setenv("SPINDLE_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("SPINDLE_BACKUP_DIR", filepath.Join(root, "backups"))
	t.Setenv("MOCK_DOCKER_LOG", filepath.Join(root, "docker.log"))
	t.Setenv("MOCK_FAIL", "")
	t.Setenv("MOCK_RUNNING", "")
	t.Setenv("MOCK_SMOKE_STATUS", "0")
	t.Setenv("MOCK_SMOKE_OUTPUT", "PASS")
	t.Setenv("EXPECTED_SHA", testSHA)
	writeFile(t, filepath.Join(root, "deploy/judge/.env"), "SPINDLE_HOST=example.test\n", 0600)
	writeFile(t, filepath.Join(root, "data/state.db"), "existing database", 0600)
	writeFile(t, filepath.Join(root, "docker.log"), "", 0600)
	writeFile(t, filepath.Join(root, "deploy/judge/smoke.sh"), `#!/bin/sh
printf '%s\n' "$MOCK_SMOKE_OUTPUT"
exit "$MOCK_SMOKE_STATUS"
`, 0755)
	writeFile(t, filepath.Join(root, "bin/docker"), `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$MOCK_DOCKER_LOG"
operation=$1
if [ "$operation" = compose ]; then
  # Compose interpolates the required tag even for ps, stop and start.
  [ "${SPINDLE_IMAGE_TAG:-}" = "$EXPECTED_SHA" ] || exit 24
  shift 5
  operation="compose $1"
fi
if [ "$operation" = "$MOCK_FAIL" ]; then
  echo 'private-command-output-must-not-leak'
  exit 23
fi
case "$operation" in
  'compose ps') if [ -n "$MOCK_RUNNING" ]; then echo old-container; fi ;;
  run) echo 'migrate: database checked' ;;
esac
`, 0755)
	return root
}

func runRemote(t *testing.T, operation string) (string, error) {
	t.Helper()
	out, err := exec.Command("sh", "remote.sh", operation, testSHA).CombinedOutput()
	if strings.Contains(string(out), "private-command-output-must-not-leak") {
		t.Fatalf("private VM output leaked: %s", out)
	}
	return string(out), err
}

func TestFirstSetupPublicIPAndCertificate(t *testing.T) {
	for _, tc := range []struct {
		name, publicIP, metadataIP, dnsIP, email, failure string
		success                                           bool
	}{
		{"control plane IP without email", "203.0.113.10", "", "203.0.113.10", "", "", true},
		{"metadata IP with email", "", "203.0.113.10", "203.0.113.10", "owner@example.test", "", true},
		{"missing public IP", "", "", "203.0.113.10", "", "", false},
		{"DNS mismatch", "203.0.113.10", "", "203.0.113.11", "", "", false},
		{"certificate failure", "203.0.113.10", "", "203.0.113.10", "", "certbot", false},
		{"secret setup failure", "203.0.113.10", "", "203.0.113.10", "", "setup", false},
		{"renewal timer failure", "203.0.113.10", "", "203.0.113.10", "", "systemctl", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := shellFixture(t)
			t.Setenv("SPINDLE_REPO_DIR", root)
			t.Setenv("SPINDLE_PROVISIONED_FILE", filepath.Join(root, "provisioned"))
			t.Setenv("SPINDLE_PUBLIC_IP", tc.publicIP)
			t.Setenv("MOCK_METADATA_IP", tc.metadataIP)
			t.Setenv("MOCK_DNS_IP", tc.dnsIP)
			t.Setenv("MOCK_SETUP_LOG", filepath.Join(root, "setup.log"))
			t.Setenv("MOCK_FAIL", tc.failure)
			writeFile(t, filepath.Join(root, "provisioned"), "", 0600)
			writeFile(t, filepath.Join(root, "setup.log"), "", 0600)
			writeFile(t, filepath.Join(root, "bin/curl"), "#!/bin/sh\nprintf '%s' \"$MOCK_METADATA_IP\"\n", 0755)
			writeFile(t, filepath.Join(root, "bin/getent"), "#!/bin/sh\nprintf '%s STREAM example.test\\n' \"$MOCK_DNS_IP\"\n", 0755)
			for _, operation := range []string{"certbot", "systemctl", "setup"} {
				name := filepath.Join(root, "bin", operation)
				if operation == "setup" {
					name = filepath.Join(root, "deploy/judge/setup.sh")
				}
				writeFile(t, name, "#!/bin/sh\noperation="+operation+`
printf '%s %s\n' "$operation" "$*" >> "$MOCK_SETUP_LOG"
if [ "$operation" = "$MOCK_FAIL" ]; then
  echo 'private-command-output-must-not-leak'
  exit 23
fi
`, 0755)
			}
			args := []string{"remote.sh", "first-setup", "example.test"}
			if tc.email != "" {
				args = append(args, tc.email)
			}
			out, err := exec.Command("sh", args...).CombinedOutput()
			if (err == nil) != tc.success || strings.Contains(string(out), "FIRST_SETUP_OK") != tc.success {
				t.Fatalf("first setup success should be %v: %v\n%s", tc.success, err, out)
			}
			if strings.Contains(string(out), "private-command-output-must-not-leak") {
				t.Fatalf("private setup output leaked: %s", out)
			}
			calls := readFile(t, filepath.Join(root, "setup.log"))
			if tc.name == "missing public IP" || tc.name == "DNS mismatch" {
				if calls != "" {
					t.Fatalf("issued a certificate before validating the public IP: %s", calls)
				}
			}
			if tc.success {
				contact := "--register-unsafely-without-email"
				if tc.email != "" {
					contact = "--email " + tc.email
				}
				for _, want := range []string{contact, "--no-directory-hooks", "setup example.test /etc/letsencrypt/live/example.test", "systemctl enable --now certbot.timer"} {
					if !strings.Contains(calls, want) {
						t.Fatalf("missing %q in successful setup: %s", want, calls)
					}
				}
			}
		})
	}
}

func TestFirstMigrationWithoutSavedImageTag(t *testing.T) {
	root := vmFixture(t)
	envFile := filepath.Join(root, "deploy/judge/.env")
	before := readFile(t, envFile)
	out, err := runRemote(t, "migrate")
	if err != nil || !strings.Contains(out, "MIGRATE_OK\n") {
		t.Fatalf("first migration: %v\n%s", err, out)
	}
	if after := readFile(t, envFile); after != before {
		t.Fatalf("migration changed the saved image tag: %q", after)
	}
	backups, err := filepath.Glob(filepath.Join(root, "backups/data-*/state.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one database backup, got %v: %v", backups, err)
	}
	if got := readFile(t, backups[0]); got != "existing database" {
		t.Fatalf("backup changed the database: %q", got)
	}
}

func TestMigrationStopsOnCommandFailure(t *testing.T) {
	for _, fail := range []string{"pull", "compose ps", "compose stop", "run"} {
		t.Run(fail, func(t *testing.T) {
			root := vmFixture(t)
			t.Setenv("MOCK_FAIL", fail)
			t.Setenv("MOCK_RUNNING", "1")
			out, err := runRemote(t, "migrate")
			if err == nil || strings.Contains(out, "MIGRATE_OK") {
				t.Fatalf("failed %s reported success: %v\n%s", fail, err, out)
			}
			if fail == "pull" {
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 23 {
					t.Fatalf("pull failure lost its exit code: %v", err)
				}
			}
			calls := readFile(t, filepath.Join(root, "docker.log"))
			if fail != "run" && strings.Contains(calls, "run --rm") {
				t.Fatalf("ran migration after %s failed: %s", fail, calls)
			}
			if (fail == "compose stop" || fail == "run") && !strings.Contains(calls, "start spindle") {
				t.Fatalf("did not restart the previous gateway: %s", calls)
			}
			if fail != "run" {
				backups, _ := filepath.Glob(filepath.Join(root, "backups/data-*"))
				if len(backups) != 0 {
					t.Fatalf("backed up potentially live data after %s failed", fail)
				}
			}
		})
	}
}

func TestDeployKeepsOldTagUntilImagesStart(t *testing.T) {
	for _, fail := range []string{"compose pull", "compose up"} {
		t.Run(fail, func(t *testing.T) {
			root := vmFixture(t)
			t.Setenv("MOCK_FAIL", fail)
			envFile := filepath.Join(root, "deploy/judge/.env")
			before := "SPINDLE_HOST=example.test\nSPINDLE_IMAGE_TAG=previous\n"
			writeFile(t, envFile, before, 0600)
			out, err := runRemote(t, "deploy")
			if err == nil || strings.Contains(out, "DEPLOY_OK") {
				t.Fatalf("failed %s reported success: %v\n%s", fail, err, out)
			}
			if after := readFile(t, envFile); after != before {
				t.Fatalf("failed deployment changed the saved image tag: %q", after)
			}
		})
	}
}

func TestDeployRequiresSuccessfulSmokeTest(t *testing.T) {
	for _, tc := range []struct {
		name, output, status string
		success              bool
	}{
		{"pass", "PASS", "0", true},
		{"no marker", "ok   reachable", "0", false},
		{"failure after marker", "PASS", "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := vmFixture(t)
			t.Setenv("MOCK_SMOKE_OUTPUT", tc.output)
			t.Setenv("MOCK_SMOKE_STATUS", tc.status)
			out, err := runRemote(t, "deploy")
			if (err == nil) != tc.success || strings.Contains(out, "DEPLOY_OK "+testSHA) != tc.success {
				t.Fatalf("deployment success should be %v: %v\n%s", tc.success, err, out)
			}
			if env := readFile(t, filepath.Join(root, "deploy/judge/.env")); !strings.Contains(env, "SPINDLE_IMAGE_TAG="+testSHA+"\n") {
				t.Fatalf("did not save the tag of the started image: %q", env)
			}
		})
	}
}

func TestRunCommandRequiresOperationMarker(t *testing.T) {
	for _, tc := range []struct {
		name, operation, message, status string
		success                          bool
	}{
		{"migration", "migrate", "MIGRATE_OK", "0", true},
		{"deployment", "deploy", "PASS\nDEPLOY_OK " + testSHA, "0", true},
		{"guest failure", "migrate", "FAIL: provisioning failed", "0", false},
		{"smoke marker alone", "deploy", "PASS", "0", false},
		{"wrong revision", "deploy", "DEPLOY_OK previous", "0", false},
		{"transport failure", "migrate", "MIGRATE_OK", "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := shellFixture(t)
			t.Setenv("AZURE_RESOURCE_GROUP", "test-rg")
			t.Setenv("AZURE_VM_NAME", "test-vm")
			t.Setenv("MOCK_MESSAGE", tc.message)
			t.Setenv("MOCK_STATUS", tc.status)
			writeFile(t, filepath.Join(root, "bin/az"), `#!/bin/sh
printf 'private-command-output-must-not-leak\n%s\n' "$MOCK_MESSAGE"
exit "$MOCK_STATUS"
`, 0755)
			out, err := exec.Command("sh", "run-command.sh", tc.operation, testSHA).CombinedOutput()
			if (err == nil) != tc.success {
				t.Fatalf("run-command success should be %v: %v\n%s", tc.success, err, out)
			}
			if strings.Contains(string(out), "private-command-output-must-not-leak") {
				t.Fatalf("private VM output leaked: %s", out)
			}
		})
	}
}
