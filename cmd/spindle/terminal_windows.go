//go:build windows

package main

import "golang.org/x/sys/windows"

// vtOutput turns on virtual terminal processing for the console that t is
// the output of, so the command's escape sequences draw instead of printing.
// The returned function puts the console mode back. Windows Terminal and
// current consoles have it on; older ones do not.
func vtOutput(t terminal) (restore func()) {
	ft, ok := t.(fdTerm)
	if !ok {
		return func() {}
	}
	h := windows.Handle(ft.fd)
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil || mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return func() {}
	}
	if err := windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return func() {}
	}
	return func() { _ = windows.SetConsoleMode(h, mode) }
}
