// Package record runs one command in a pseudo-terminal and records its output (S1-S4).
//
// It copies the command's output to the user's terminal and to a cast
// recording, and copies the user's keystrokes to the command. Keystrokes are
// never written to the recording, and neither is the environment (S3).
//
// Drawing the indicator (FormatStatus is the text) and putting the user's
// terminal into raw mode belong to the caller (the CLI, T8).
package record

import (
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"spindle.local/spindle/internal/termshare/cast"
)

// Limits (S4). The output limit is the cast package's.
const (
	MaxDuration = cast.MaxDurationSec * time.Second
	MaxOutput   = cast.MaxOutputBytes
)

// UnsupportedMessage is the S12 text from design.md (Failure states).
const UnsupportedMessage = "Recording is not available on this platform in this release. Playback works."

// MinWindowsBuild is the first Windows 10 build with ConPTY (version 1809).
const MinWindowsBuild = 17763

// ErrUnsupported is returned by Record on platforms without pseudo-terminals.
type ErrUnsupported struct {
	// Build is set when the cause is a Windows build older than ConPTY needs;
	// it is that build number.
	Build uint32
}

func (e ErrUnsupported) Error() string {
	if e.Build != 0 {
		return fmt.Sprintf("Recording on Windows needs Windows 10 version 1809 (build %d) or later. This is build %d. Playback works.", MinWindowsBuild, e.Build)
	}
	return UnsupportedMessage
}

// checkWindowsBuild refuses a Windows build that has no ConPTY.
func checkWindowsBuild(build uint32) error {
	if build < MinWindowsBuild {
		return ErrUnsupported{Build: build}
	}
	return nil
}

// StopReason says why a recording ended (S4).
type StopReason int

const (
	StopNone        StopReason = iota
	StopExited                 // the command exited
	StopCancelled              // the caller cancelled the context
	StopTimeLimit              // 5 minutes elapsed
	StopOutputLimit            // 2 MiB of output (or the file size bound) was reached
)

// Message is the text shown to the user (D14).
func (r StopReason) Message() string {
	switch r {
	case StopExited:
		return "Recording stopped: the command exited."
	case StopCancelled:
		return "Recording stopped: you stopped it."
	case StopTimeLimit:
		return "Recording stopped: 5-minute limit."
	case StopOutputLimit:
		return "Recording stopped: 2 MiB limit."
	}
	return "Recording has not stopped."
}

// Ticker mirrors time.Ticker so tests can drive it.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Clock is the time source for elapsed time and the status tick.
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) Ticker
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) NewTicker(d time.Duration) Ticker {
	return realTicker{time.NewTicker(d)}
}

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

// Status is passed to Config.Status once at the start and then on every
// one-second tick.
type Status struct{ Elapsed, Remaining time.Duration }

// FormatStatus is the S2 indicator text: plain words, no color or escapes.
// Elapsed rounds down and remaining rounds up, so the two add up to 5:00.
func FormatStatus(s Status, stopHint string) string {
	return FormatStatusAs("Recording", s, stopHint)
}

// FormatStatusAs is FormatStatus with another leading word and optional
// detail after it, such as "Sharing  2 watching" for a live share.
func FormatStatusAs(label string, s Status, stopHint string) string {
	return fmt.Sprintf("%s  %s elapsed, %s left.  %s",
		label, mss(s.Elapsed), mss(ceilSecond(s.Remaining)), stopHint)
}

func ceilSecond(d time.Duration) time.Duration {
	if d%time.Second != 0 {
		d += time.Second - d%time.Second
	}
	return d
}

func mss(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Size is a terminal size in cells.
type Size struct{ Cols, Rows int }

// Config describes one recording.
type Config struct {
	// Command and Args name the program to run. An empty Command runs the
	// user's $SHELL, else /bin/sh, and Args are ignored (S1). On Windows it
	// runs %COMSPEC%, else cmd.exe.
	Command string
	Args    []string
	// Env is the child's environment. Nil means the user's environment. It is
	// never written to the recording (S3).
	Env []string
	// Cols and Rows are the terminal size, within the cast limits.
	Cols, Rows int
	// Input supplies the user's keystrokes. It may be nil. Record does not
	// wait for it: a read blocked on a terminal cannot be interrupted, so that
	// one goroutine lives until the next read returns or the process exits.
	Input io.Reader
	// Display receives the command's output unchanged. It may be nil.
	Display io.Writer
	// Output receives the asciicast file. Required unless NoRecording is set.
	Output io.Writer
	// NoRecording runs the command with no cast file at all: nothing is
	// written, the 2 MiB output limit does not apply, and Output must be nil.
	// A live share uses it (S18). Resizes are still applied, and the 5-minute
	// limit still stops the command.
	NoRecording bool
	// Resize, if set, delivers window size changes. Each valid size (within
	// the cast limits) is applied to the command's terminal and recorded as
	// an "r" event (S3). Invalid sizes are ignored. The caller owns the
	// channel; Record does not close it and stops reading when it returns.
	Resize <-chan Size
	// Clock defaults to the real clock.
	Clock Clock
	// Status, if set, is called at the start and at least once per second.
	Status func(Status)
	// KillGrace is how long the child gets after SIGHUP (on Windows, after the
	// pseudo console is closed) before it is killed.
	// Default 2 seconds.
	KillGrace time.Duration
}

// Result describes a finished recording.
type Result struct {
	Duration    time.Duration
	OutputBytes int // bytes of output written to the recording
	Reason      StopReason
}

// utf8Splitter turns arbitrary byte chunks into valid UTF-8 strings, because
// cast rejects invalid UTF-8. A rune cut by a chunk boundary is held back
// until the next chunk; bytes that can never be valid become U+FFFD.
type utf8Splitter struct{ pending []byte }

func (s *utf8Splitter) split(p []byte) string {
	data := p
	if len(s.pending) > 0 {
		data = append(s.pending, p...)
		s.pending = nil
	}
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			if !utf8.FullRune(data[i:]) {
				s.pending = append([]byte(nil), data[i:]...)
				break
			}
			out = utf8.AppendRune(out, utf8.RuneError)
			i++
			continue
		}
		out = append(out, data[i:i+size]...)
		i += size
	}
	return string(out)
}

// flush returns U+FFFD for a rune left unfinished at the end of the output.
func (s *utf8Splitter) flush() string {
	if len(s.pending) == 0 {
		return ""
	}
	s.pending = nil
	return string(utf8.RuneError)
}
