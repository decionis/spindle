package main

import (
	"testing"
)

func TestTUIRefusesWithoutTerminal(t *testing.T) {
	old := stdioFunc
	t.Cleanup(func() { stdioFunc = old })
	stdioFunc = func() stdio { return stdio{} } // no terminal on stdin or stdout
	const want = "spindle tui needs a terminal. Run it in a terminal window, or use `spindle demo --open` for the browser."
	for _, args := range [][]string{
		{"tui", "--url", "http://127.0.0.1:1"},
		{"demo", "--tui", "--addr", "127.0.0.1:0", "--data", t.TempDir()},
	} {
		if err := run(args); err == nil || err.Error() != want {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestTUIOnlyNeedsBothStdinAndStdoutTerminals(t *testing.T) {
	if err := requireTerminal(stdio{InTerm: &fakeTerm{}}); err == nil {
		t.Error("stdout not a terminal was accepted")
	}
	if err := requireTerminal(stdio{OutTerm: &fakeTerm{}}); err == nil {
		t.Error("stdin not a terminal was accepted")
	}
	if err := requireTerminal(stdio{InTerm: &fakeTerm{}, OutTerm: &fakeTerm{}}); err != nil {
		t.Error(err)
	}
}
