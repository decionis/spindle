//go:build unix

package main

// recordSupported is false where record has no pseudo-terminals (S12).
const recordSupported = true
