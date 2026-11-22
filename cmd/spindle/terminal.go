package main

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/charmbracelet/x/term"

	"spindle.local/spindle/internal/termshare/record"
)

// terminal is the part of a real terminal that record and play need. The
// logic uses this interface so that tests can use a fake and never a TTY.
type terminal interface {
	// MakeRaw puts the terminal in raw mode and returns the function that
	// puts it back.
	MakeRaw() (restore func() error, err error)
	// Size returns the terminal's columns and rows.
	Size() (cols, rows int, err error)
}

// stdio is everything record and play touch outside their own logic.
type stdio struct {
	In       io.Reader
	Out, Err io.Writer
	// InTerm and OutTerm are nil when standard input or output is not a
	// terminal.
	InTerm, OutTerm terminal
	ErrIsTerminal   bool
	// TempDir is where an unsent recording is kept when --keep is not given.
	TempDir string
	// Record runs the recording; nil means record.Record.
	Record func(context.Context, record.Config) (record.Result, error)
	// Resize reports window size changes of t until ctx ends; nil means none.
	Resize func(ctx context.Context, t terminal) <-chan record.Size
	// Ready, if set, is called by share after the viewer links are printed and
	// before the command starts. Tests use it to join as a viewer in time.
	Ready func()
	// Tick is the player's frame interval; zero means 50 ms.
	Tick time.Duration
}

func osStdio() stdio {
	return stdio{
		In: os.Stdin, Out: os.Stdout, Err: os.Stderr,
		InTerm: fdTerminal(os.Stdin), OutTerm: fdTerminal(os.Stdout),
		ErrIsTerminal: fdTerminal(os.Stderr) != nil,
		TempDir:       os.TempDir(),
		Resize:        watchResize,
	}
}

type fdTerm struct{ fd uintptr }

// fdTerminal returns f as a terminal, or nil if it is not one.
func fdTerminal(f *os.File) terminal {
	if f == nil || !term.IsTerminal(f.Fd()) {
		return nil
	}
	return fdTerm{f.Fd()}
}

func (t fdTerm) MakeRaw() (func() error, error) {
	state, err := term.MakeRaw(t.fd)
	if err != nil {
		return nil, err
	}
	return func() error { return term.Restore(t.fd, state) }, nil
}

func (t fdTerm) Size() (int, int, error) { return term.GetSize(t.fd) }

// stdioFunc returns the process streams; tests replace it.
var stdioFunc = osStdio

// requireTerminal fails unless stdin and stdout are both terminals.
func requireTerminal(s stdio) error {
	if s.InTerm == nil || s.OutTerm == nil {
		return errors.New("spindle tui needs a terminal. Run it in a terminal window, or use `spindle demo --open` for the browser.")
	}
	return nil
}
