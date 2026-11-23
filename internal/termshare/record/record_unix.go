//go:build unix

package record

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// Available reports whether recording works here: always, on Unix.
func Available() error { return nil }

func defaultCommand() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	return "/bin/sh"
}

// Record runs the command in a new PTY until it exits, ctx is cancelled, 5
// minutes elapse or 2 MiB of output is recorded. When it returns, the child
// has exited (S1-S4).
func Record(ctx context.Context, cfg Config) (Result, error) {
	cfg, start, cw, err := prepare(cfg)
	if err != nil {
		return Result{}, err
	}
	name, args := cfg.Command, cfg.Args
	if name == "" {
		name, args = defaultCommand(), nil
	}

	cmd := exec.Command(name, args...)
	if cfg.Env != nil {
		cmd.Env = cfg.Env
	} else {
		cmd.Env = os.Environ()
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cfg.Cols), Rows: uint16(cfg.Rows)})
	if err != nil {
		return Result{}, fmt.Errorf("record: start %q: %w", name, err)
	}
	defer ptmx.Close()

	sk := &sink{display: cfg.Display, cw: cw, clock: cfg.Clock, start: start}
	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		buf := make([]byte, readSize)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 && !sk.write(buf[:n]) {
				return
			}
			if err != nil {
				sk.finish()
				return
			}
		}
	}()
	if cfg.Input != nil {
		go func() { _, _ = io.Copy(ptmx, cfg.Input) }()
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	resize := cfg.Resize
	tk := cfg.Clock.NewTicker(tick)
	defer tk.Stop()
	report := func() time.Duration {
		el := cfg.Clock.Now().Sub(start)
		if cfg.Status != nil {
			cfg.Status(Status{Elapsed: el, Remaining: max(MaxDuration-el, 0)})
		}
		return el
	}
	report()

	var reason StopReason
	var runErr error
	reaped := false
	ticks, out := tk.C(), outDone
	for reason == StopNone {
		select {
		case <-ctx.Done():
			reason = StopCancelled
		case <-ticks:
			if report() >= MaxDuration {
				reason = StopTimeLimit
			}
		case sz, ok := <-resize:
			if !ok {
				resize = nil
				break
			}
			// Record first: a size outside the cast limits is refused there and
			// must not be applied to the terminal either.
			if sk.resize(sz.Cols, sz.Rows) {
				_ = pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(sz.Cols), Rows: uint16(sz.Rows)})
			}
		case <-out:
			if _, limited, err := sk.stats(); limited {
				reason = StopOutputLimit
			} else if err != nil {
				reason, runErr = StopCancelled, fmt.Errorf("record: write recording: %w", err)
			}
			out = nil // end of output: keep waiting for the exit
		case <-exited:
			reason, reaped = StopExited, true
		}
	}
	end := cfg.Clock.Now()

	if reason == StopExited {
		// Let output still sitting in the PTY reach the recording.
		select {
		case <-outDone:
		case <-time.After(drainTimeout):
		}
	}
	sk.frozen.Store(true)
	if !reaped {
		if err := terminate(cmd, exited, cfg.KillGrace, ptmx); err != nil && runErr == nil {
			runErr = err
		}
	}
	_ = ptmx.Close()
	select {
	case <-outDone:
	case <-time.After(drainTimeout):
	}

	sk.close()
	n, _, werr := sk.stats()
	if werr != nil && runErr == nil {
		runErr = fmt.Errorf("record: write recording: %w", werr)
	}
	return Result{Duration: end.Sub(start), OutputBytes: n, Reason: reason}, runErr
}

// terminate hangs up the child's process group, then kills it after grace.
// It returns once the child has been reaped.
//
// The PTY master is closed right after the hangup, as a closing terminal
// would: a child blocked writing to a full PTY that nobody reads can only be
// reaped once the master is gone.
func terminate(cmd *exec.Cmd, exited <-chan error, grace time.Duration, master io.Closer) error {
	signal := func(sig syscall.Signal) {
		if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil {
			_ = cmd.Process.Signal(sig)
		}
	}
	signal(syscall.SIGHUP)
	_ = master.Close()
	select {
	case <-exited:
		return nil
	case <-time.After(grace):
	}
	signal(syscall.SIGKILL)
	select {
	case <-exited:
		return nil
	case <-time.After(reapTimeout):
		return errors.New("record: the command did not exit after SIGKILL")
	}
}
