//go:build windows

package record

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// This is the Windows backend: the command runs in a pseudo console (ConPTY)
// made with golang.org/x/sys/windows, in pure Go. It follows record_unix.go:
// the same sink, limits, stop reasons and status ticks. Output and resize
// events are recorded; input and environment never are (S3).

// exitDrain is how long output may take to reach the recorder after the
// command exits. The console flushes its last frame only once it is closed,
// so this is longer than drainTimeout on Unix.
const exitDrain = 2 * time.Second

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

// Available reports whether this Windows has ConPTY: build 17763 (Windows 10
// version 1809) or later.
func Available() error {
	build := windows.RtlGetVersion().BuildNumber
	if err := checkWindowsBuild(build); err != nil {
		return err
	}
	for _, name := range []string{"CreatePseudoConsole", "ResizePseudoConsole", "ClosePseudoConsole"} {
		if kernel32.NewProc(name).Find() != nil {
			return ErrUnsupported{Build: build}
		}
	}
	return nil
}

// defaultCommand is %COMSPEC%, else cmd.exe.
func defaultCommand() string {
	if sh := os.Getenv("COMSPEC"); sh != "" {
		return sh
	}
	return "cmd.exe"
}

// pipeEnd is one end of an anonymous pipe. It makes closing safe while
// another goroutine may be blocked in a read or write on it.
type pipeEnd struct {
	h      windows.Handle
	mu     sync.Mutex // guards closed and the handle's lifetime
	closed bool
	wmu    sync.Mutex // serializes writes
}

// cancelIO ends a read or write that another goroutine is blocked in.
func (p *pipeEnd) cancelIO() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		_ = windows.CancelIoEx(p.h, nil)
	}
}

func (p *pipeEnd) close() {
	p.cancelIO()
	p.wmu.Lock()
	defer p.wmu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		_ = windows.CloseHandle(p.h)
	}
}

func (p *pipeEnd) read(b []byte) (int, error) {
	var n uint32
	err := windows.ReadFile(p.h, b, &n, nil)
	if n > 0 {
		return int(n), nil
	}
	if err == nil || errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
		return 0, io.EOF
	}
	return 0, err
}

func (p *pipeEnd) write(b []byte) (int, error) {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	total := 0
	for len(b) > 0 {
		var n uint32
		if err := windows.WriteFile(p.h, b, &n, nil); err != nil {
			return total, err
		}
		total += int(n)
		b = b[n:]
	}
	return total, nil
}

// session is one command running in a pseudo console.
type session struct {
	hpc      windows.Handle
	in       *pipeEnd // the console's input: we write the user's keys
	out      *pipeEnd // the console's output: we read the screen stream
	proc     windows.Handle
	job      windows.Handle // kills the command's whole process tree; 0 if none
	pcClosed sync.Once
}

// closePC closes the pseudo console once. It hangs up the command, as closing
// a terminal window does, and makes the output pipe end. It can block until
// the output is read, so callers keep reading.
func (s *session) closePC() { s.pcClosed.Do(func() { windows.ClosePseudoConsole(s.hpc) }) }

func (s *session) resize(cols, rows int) error {
	return windows.ResizePseudoConsole(s.hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// kill ends the command and everything it started.
func (s *session) kill() {
	if s.job != 0 {
		_ = windows.TerminateJobObject(s.job, 1)
		return
	}
	_ = windows.TerminateProcess(s.proc, 1)
}

// release frees what is left. Closing the job also kills any process still
// in it.
func (s *session) release() {
	if s.job != 0 {
		_ = windows.CloseHandle(s.job)
		s.job = 0
	}
	_ = windows.CloseHandle(s.proc)
}

// commandLine finds the program and builds its command line.
func commandLine(name string, args []string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("record: start %q: %w", name, err)
	}
	return windows.ComposeCommandLine(append([]string{path}, args...)), nil
}

// environmentBlock is the UTF-16 block CreateProcess takes: NAME=value, each
// ending in NUL, and one more NUL at the end.
func environmentBlock(env []string) (*uint16, error) {
	var u []uint16
	for _, kv := range env {
		if strings.IndexByte(kv, 0) >= 0 {
			return nil, errors.New("record: the environment holds a NUL byte")
		}
		u = append(u, utf16.Encode([]rune(kv))...)
		u = append(u, 0)
	}
	u = append(u, 0)
	if len(env) == 0 {
		u = append(u, 0)
	}
	return &u[0], nil
}

func newJob() windows.Handle {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	return job
}

// start runs the command in a new pseudo console of the given size.
func start(name string, args, env []string, cols, rows int) (*session, error) {
	cmdline, err := commandLine(name, args)
	if err != nil {
		return nil, err
	}
	cmdline16, err := windows.UTF16PtrFromString(cmdline)
	if err != nil {
		return nil, fmt.Errorf("record: start %q: %w", name, err)
	}
	env16, err := environmentBlock(env)
	if err != nil {
		return nil, err
	}

	// The console reads inR and writes outW. We keep the other two ends.
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("record: create input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return nil, fmt.Errorf("record: create output pipe: %w", err)
	}
	var hpc windows.Handle
	err = windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inR, outW, 0, &hpc)
	// The console holds its own copies of its two ends.
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)
	if err != nil {
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, fmt.Errorf("record: create the pseudo console: %w", err)
	}
	s := &session{hpc: hpc, in: &pipeEnd{h: inW}, out: &pipeEnd{h: outR}}
	fail := func(err error) (*session, error) {
		// Drain while closing: older Windows waits for the output to be read.
		go func() { _, _ = io.Copy(io.Discard, readerOf(s.out)) }()
		s.closePC()
		s.in.close()
		s.out.close()
		return nil, err
	}

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fail(fmt.Errorf("record: attribute list: %w", err))
	}
	defer attrs.Delete()
	r1, _, callErr := kernel32.NewProc("UpdateProcThreadAttribute").Call(
		uintptr(unsafe.Pointer(attrs.List())), 0, windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		uintptr(hpc), unsafe.Sizeof(hpc), 0, 0)
	if r1 == 0 {
		return fail(fmt.Errorf("record: attach the pseudo console: %w", callErr))
	}
	var si windows.StartupInfoEx
	si.StartupInfo.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = attrs.List()
	// Name the three standard handles as zero. Without this a command whose
	// parent has redirected standard handles (a CI runner, a pipe) can be
	// given those instead of the pseudo console, and its output never reaches
	// the recorder. Handles are not inherited (bInheritHandles is false).
	si.StartupInfo.Flags |= windows.STARTF_USESTDHANDLES
	si.StartupInfo.StdInput, si.StartupInfo.StdOutput, si.StartupInfo.StdErr = 0, 0, 0

	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err := windows.CreateProcess(nil, cmdline16, nil, nil, false, flags, env16, nil, &si.StartupInfo, &pi); err != nil {
		return fail(fmt.Errorf("record: start %q: %w", name, err))
	}
	// Put the command in a job before it runs, so nothing it starts escapes.
	s.job = newJob()
	if s.job != 0 && windows.AssignProcessToJobObject(s.job, pi.Process) != nil {
		_ = windows.CloseHandle(s.job)
		s.job = 0
	}
	s.proc = pi.Process
	_, resumeErr := windows.ResumeThread(pi.Thread)
	_ = windows.CloseHandle(pi.Thread)
	if resumeErr != nil {
		s.kill()
		s.release()
		return fail(fmt.Errorf("record: start %q: %w", name, resumeErr))
	}
	return s, nil
}

type pipeReader struct{ p *pipeEnd }

func (r pipeReader) Read(b []byte) (int, error) { return r.p.read(b) }

func readerOf(p *pipeEnd) io.Reader { return pipeReader{p} }

// Record runs the command in a new pseudo console until it exits, ctx is
// cancelled, 5 minutes elapse or 2 MiB of output is recorded. When it
// returns, the command has exited (S1-S4).
func Record(ctx context.Context, cfg Config) (Result, error) {
	if err := Available(); err != nil {
		return Result{}, err
	}
	cfg, begin, cw, err := prepare(cfg)
	if err != nil {
		return Result{}, err
	}
	name, args := cfg.Command, cfg.Args
	if name == "" {
		name, args = defaultCommand(), nil
	}
	env := cfg.Env
	if env == nil {
		env = os.Environ()
	}
	ss, err := start(name, args, env, cfg.Cols, cfg.Rows)
	if err != nil {
		return Result{}, err
	}

	sk := &sink{display: cfg.Display, cw: cw, clock: cfg.Clock, start: begin}
	outDone := make(chan struct{})
	var outOnce sync.Once
	finished := func() { outOnce.Do(func() { close(outDone) }) }
	go func() {
		defer ss.out.close()
		defer finished()
		buf := make([]byte, readSize)
		for {
			n, err := ss.out.read(buf)
			if n > 0 && !sk.write(buf[:n]) {
				// Stopping: keep reading so the console never blocks on a
				// full pipe while it closes.
				finished()
				for {
					if _, err := ss.out.read(buf); err != nil {
						return
					}
				}
			}
			if err != nil {
				sk.finish()
				return
			}
		}
	}()
	if cfg.Input != nil {
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := cfg.Input.Read(buf)
				if n > 0 {
					if _, werr := ss.in.write(buf[:n]); werr != nil {
						return
					}
				}
				if err != nil {
					// Not closed here: a closed input pipe ends the console.
					return
				}
			}
		}()
	}
	exited := make(chan struct{})
	go func() {
		_, _ = windows.WaitForSingleObject(ss.proc, windows.INFINITE)
		close(exited)
	}()

	resize := cfg.Resize
	tk := cfg.Clock.NewTicker(tick)
	defer tk.Stop()
	report := func() time.Duration {
		el := cfg.Clock.Now().Sub(begin)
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
			// must not be applied to the console either.
			if sk.resize(sz.Cols, sz.Rows) {
				_ = ss.resize(sz.Cols, sz.Rows)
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
		// The console ends the output only once it is closed, and it flushes
		// its last frame while closing.
		go ss.closePC()
		select {
		case <-outDone:
		case <-time.After(exitDrain):
		}
	}
	sk.frozen.Store(true)
	if !reaped {
		if err := ss.terminate(exited, cfg.KillGrace); err != nil && runErr == nil {
			runErr = err
		}
	}
	go ss.closePC()
	select {
	case <-outDone:
	case <-time.After(drainTimeout):
	}
	ss.in.close()
	ss.out.cancelIO()
	ss.release()

	sk.close()
	n, _, werr := sk.stats()
	if werr != nil && runErr == nil {
		runErr = fmt.Errorf("record: write recording: %w", werr)
	}
	return Result{Duration: end.Sub(begin), OutputBytes: n, Reason: reason}, runErr
}

// terminate hangs up the command by closing the console, then kills it, and
// its process tree, after grace. It returns once the command has exited.
func (s *session) terminate(exited <-chan struct{}, grace time.Duration) error {
	go s.closePC()
	select {
	case <-exited:
		return nil
	case <-time.After(grace):
	}
	s.kill()
	select {
	case <-exited:
		return nil
	case <-time.After(reapTimeout):
		return errors.New("record: the command did not exit after it was killed")
	}
}
