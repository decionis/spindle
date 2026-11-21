package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultDataDirUsesUserConfigAndKeepsLegacyFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	base, err := os.UserConfigDir()
	if err != nil {
		t.Skip("no user config dir:", err)
	}
	if dir, notice := defaultDataDir("demo", "ignored"); dir != filepath.Join(base, "spindle", "demo") || notice != "" {
		t.Fatalf("demo default = %q, %q", dir, notice)
	}
	if dir, _ := defaultDataDir("serve", "team-dev"); dir != filepath.Join(base, "spindle", "team-dev") {
		t.Fatalf("serve default = %q", dir)
	}
	// An existing workspace in ./.spindle must keep being used.
	if err := os.MkdirAll(legacyDataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDataDir, "workspace.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if dir, notice := defaultDataDir("demo", ""); dir != legacyDataDir || !strings.Contains(notice, "--data") {
		t.Fatalf("legacy folder not kept: %q, %q", dir, notice)
	}
}

func TestDemoRejectsServeOnlyFlags(t *testing.T) {
	for _, flag := range []string{"--irc", "--nntp", "--irc-user", "--ca-cert"} {
		err := run([]string{"demo", flag, "x"})
		if err == nil || !strings.Contains(err.Error(), "flag provided but not defined") {
			t.Errorf("demo %s: %v", flag, err)
		}
	}
}

func TestBusyPortAndMissingGatewayExplainTheFix(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	err = run([]string{"demo", "--addr", busy.Addr().String(), "--data", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "already in use") || !strings.Contains(err.Error(), "--addr 127.0.0.1:0") {
		t.Fatalf("busy port: %v", err)
	}

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + closed.Addr().String()
	closed.Close()
	err = run([]string{"snapshot", "--url", url})
	if err == nil || !strings.Contains(err.Error(), "no Spindle gateway is running") || !strings.Contains(err.Error(), "spindle demo") {
		t.Fatalf("missing gateway: %v", err)
	}
}
