//go:build !windows

package main

// vtOutput does nothing here: Unix terminals draw escape sequences already.
func vtOutput(terminal) (restore func()) { return func() {} }
