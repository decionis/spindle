package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

// legacyDataDir is the old default: a folder in the current directory.
const legacyDataDir = ".spindle"

// defaultDataDir picks where a workspace lives when --data is not given.
// It uses the user's config folder so `spindle demo` finds the same
// workspace from any directory. An existing ./.spindle workspace is kept, so
// people who started before this default changed do not lose their data.
func defaultDataDir(mode, workspaceID string) (dir, notice string) {
	if _, err := os.Stat(filepath.Join(legacyDataDir, "workspace.json")); err == nil {
		return legacyDataDir, "Using the workspace in ./" + legacyDataDir + " found in this folder. Pass --data to choose another."
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return legacyDataDir, ""
	}
	name := workspaceID
	if mode == "demo" {
		name = "demo"
	}
	return filepath.Join(base, "spindle", name), ""
}

func defaultDataHint(mode string) string {
	name := "<workspace-id>"
	if mode == "demo" {
		name = "demo"
	}
	switch runtime.GOOS {
	case "darwin":
		return "~/Library/Application Support/spindle/" + name
	case "windows":
		return `%AppData%\spindle\` + name
	default:
		return "~/.config/spindle/" + name
	}
}

// WinSock error numbers; Windows reports these instead of the POSIX values.
const (
	wsaEADDRINUSE   = syscall.Errno(10048)
	wsaECONNREFUSED = syscall.Errno(10061)
)

func isAddrInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, wsaEADDRINUSE)
}

// explainUnreachable turns a refused connection into the next step.
func explainUnreachable(base string, err error) error {
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, wsaECONNREFUSED) {
		return fmt.Errorf("no Spindle gateway is running at %s. Start one with `spindle demo` in another terminal, or pass --url", base)
	}
	return err
}

func openURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
