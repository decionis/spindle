package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"spindle.local/spindle/internal/client"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/record"
	"spindle.local/spindle/internal/termshare/scan"
)

const (
	defaultGatewayURL = "http://127.0.0.1:7331"

	// stopKey is Ctrl+] (0x1d). It is read before the command sees input, so
	// it is never sent to the command and never recorded.
	stopKey  = 0x1d
	stopHint = "Press Ctrl+] to stop."

	maxCaption = 240
)

// errUnsupportedRecording is the S12 error: the exact text from record.
func errUnsupportedRecording() error { return record.ErrUnsupported{} }

// stopFilter passes the user's keystrokes to the command until it sees the
// stop key. It drops the stop key and everything after it, then stops the
// recording. A panic while reading also stops the recording; runRecord reports
// it after the terminal is back to normal.
type stopFilter struct {
	what    string // "recording" or "share", for the panic message
	r       io.Reader
	stop    func()
	done    atomic.Bool
	mu      sync.Mutex
	failure error
}

func (f *stopFilter) Read(p []byte) (n int, err error) {
	defer func() {
		if r := recover(); r != nil {
			f.mu.Lock()
			f.failure = fmt.Errorf("%s stopped: panic while reading the keyboard: %v", f.what, r)
			f.mu.Unlock()
			f.done.Store(true)
			f.stop()
			n, err = 0, io.EOF
		}
	}()
	if f.done.Load() {
		return 0, io.EOF
	}
	n, err = f.r.Read(p)
	if i := bytes.IndexByte(p[:n], stopKey); i >= 0 {
		f.done.Store(true)
		f.stop()
		return i, io.EOF
	}
	if f.done.Load() { // stopped while this read was waiting: the bytes are not for the command
		return 0, io.EOF
	}
	return n, err
}

func (f *stopFilter) err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failure
}

func runRecord(env stdio, args []string) error {
	f := flag.NewFlagSet("record", flag.ContinueOnError)
	f.SetOutput(env.Err)
	base := f.String("url", defaultGatewayURL, "workspace URL")
	caption := f.String("caption", "", "one-line caption (asked for if missing)")
	keep := f.String("keep", "", "also keep the recording in `FILE` (private, mode 0600)")
	upload := f.String("upload", "", "upload an earlier, kept recording `FILE` instead of recording")
	f.Usage = func() {
		fmt.Fprint(env.Err, "Usage: spindle record [--url URL] [--caption TEXT] [--keep FILE] [-- command args]\n       spindle record --upload FILE [--caption TEXT] [--url URL]\n\nRecords one command (default: your shell) and uploads it to the running gateway.\nCtrl+] stops the recording. Nothing is attached or published automatically.\n\n")
		f.PrintDefaults()
	}
	if err := parseFlags(f, args); err != nil {
		return err
	}
	urlGiven := false
	f.Visit(func(fl *flag.Flag) { urlGiven = urlGiven || fl.Name == "url" })
	command := f.Args()

	if *upload != "" {
		if len(command) > 0 || *keep != "" {
			return errors.New("--upload sends an existing file; it takes no command and no --keep")
		}
		return uploadKept(env, *base, urlGiven, *upload, *caption)
	}
	if err := record.Available(); err != nil {
		return err // S12: the text is record's own
	}
	if i := len(args) - len(command) - 1; len(command) > 0 && (i < 0 || args[i] != "--") {
		return errors.New("put the command after --, for example: spindle record -- make test")
	}
	// Ask before the terminal goes raw and before recording starts, so the
	// answer cannot be mixed with the recorded session.
	capText, err := captionOrPrompt(env, *caption)
	if err != nil {
		return err
	}

	file, path, err := createRecordingFile(*keep, env.TempDir)
	if err != nil {
		return err
	}
	closed := false
	closeFile := func() {
		if !closed {
			closed = true
			_ = file.Close()
		}
	}
	defer closeFile()

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stopSignals()
	ctx, cancel := context.WithCancel(sigCtx)
	defer cancel()

	filter := &stopFilter{what: "recording", r: env.In, stop: cancel}
	cfg := record.Config{Output: file, Display: env.Out, Input: filter}
	if env.In == nil {
		cfg.Input = nil
	}
	if len(command) > 0 {
		cfg.Command, cfg.Args = command[0], command[1:]
	}
	cfg.Cols, cfg.Rows = recordSize(env)

	cfg.Resize = watchWindow(ctx, env)

	// S2: the indicator goes to stderr, never into the recorded stream.
	status, clearIndicator := startIndicator(env, func(s record.Status) string { return record.FormatStatus(s, stopHint) })
	cfg.Status = status

	res, runErr := runInRawMode(env, ctx, cfg)
	closeFile()
	if ferr := filter.err(); ferr != nil && runErr == nil {
		runErr = ferr
	}

	// The terminal is back to normal here.
	clearIndicator()
	if res.Reason != record.StopNone {
		fmt.Fprintf(env.Err, "%s (%s, %d bytes of output)\n", res.Reason.Message(), clock(res.Duration), res.OutputBytes)
	}

	temp := *keep == ""
	if runErr != nil {
		if res.OutputBytes == 0 {
			_ = os.Remove(path)
			return runErr
		}
		reportKept(env, path, capText, *base, urlGiven)
		return runErr
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	reply, err := uploadData(*base, capText, data)
	if err != nil {
		reportKept(env, path, capText, *base, urlGiven)
		return err
	}
	if temp {
		_ = os.Remove(path)
	} else {
		fmt.Fprintf(env.Err, "A private copy is kept in %s.\n", path)
	}
	reply.print(env.Out)
	return nil
}

// watchWindow reports the user's window size changes, limited to what a
// recording or a share can hold. It is nil when there is nothing to watch.
func watchWindow(ctx context.Context, env stdio) <-chan record.Size {
	sizeTerm := env.OutTerm
	if sizeTerm == nil {
		sizeTerm = env.InTerm
	}
	if env.Resize == nil || sizeTerm == nil {
		return nil
	}
	return forwardResize(ctx, env.Resize(ctx, sizeTerm))
}

// startIndicator prints the status line once on stderr before the command
// starts. The returned update redraws it in place, at most once per second,
// and only when stdout is not the terminal being captured: otherwise the
// redraw would land on the captured screen. The returned clear erases it when
// the terminal is back to normal.
func startIndicator(env stdio, format func(record.Status) string) (update func(record.Status), clear func()) {
	fmt.Fprintln(env.Err, format(record.Status{Remaining: record.MaxDuration}))
	redraw := env.OutTerm == nil && env.ErrIsTerminal
	redrawn := false
	var lastShown time.Duration
	update = func(s record.Status) {
		if !redraw || s.Elapsed-lastShown < time.Second {
			return
		}
		lastShown, redrawn = s.Elapsed, true
		fmt.Fprint(env.Err, "\r\x1b[2K"+format(s))
	}
	clear = func() {
		if redrawn {
			fmt.Fprint(env.Err, "\r\x1b[2K")
		}
		if env.OutTerm != nil {
			fmt.Fprint(env.Err, "\r\n") // the command may have left the cursor mid-line
		}
	}
	return update, clear
}

// runInRawMode runs the recording with the user's terminal in raw mode and
// puts it back on every way out: a normal stop, an error, a signal (which
// cancels ctx) and a panic.
func runInRawMode(env stdio, ctx context.Context, cfg record.Config) (res record.Result, err error) {
	var once sync.Once
	restore := func() {}
	if env.InTerm != nil {
		undo, rerr := env.InTerm.MakeRaw()
		if rerr != nil {
			return record.Result{}, fmt.Errorf("could not put the terminal in raw mode: %w", rerr)
		}
		restore = func() { once.Do(func() { _ = undo() }) }
	}
	defer restore()
	if env.OutTerm != nil {
		defer vtOutput(env.OutTerm)()
	}
	run := env.Record
	if run == nil {
		run = record.Record
	}
	res, err = run(ctx, cfg)
	restore()
	return res, err
}

// recordSize is the size of the user's terminal, within the cast limits.
func recordSize(env stdio) (cols, rows int) {
	cols, rows = 80, 24
	for _, t := range []terminal{env.OutTerm, env.InTerm} {
		if t == nil {
			continue
		}
		if c, r, err := t.Size(); err == nil && c > 0 && r > 0 {
			cols, rows = c, r
			break
		}
	}
	return min(cols, cast.MaxCols), min(rows, cast.MaxRows)
}

// forwardResize passes sizes on to record, limited to what a recording can hold.
func forwardResize(ctx context.Context, src <-chan record.Size) <-chan record.Size {
	dst := make(chan record.Size, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case sz, ok := <-src:
				if !ok {
					return
				}
				sz.Cols, sz.Rows = min(max(sz.Cols, 1), cast.MaxCols), min(max(sz.Rows, 1), cast.MaxRows)
				select {
				case dst <- sz:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return dst
}

func clock(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// createRecordingFile makes the private file the recording is written to as
// it runs, so it is on disk even if the upload later fails.
func createRecordingFile(keep, tempDir string) (*os.File, string, error) {
	if keep != "" {
		f, err := os.OpenFile(keep, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, "", fmt.Errorf("cannot create --keep file: %w", err)
		}
		return f, keep, nil
	}
	f, err := os.CreateTemp(tempDir, "spindle-recording-*.cast") // mode 0600
	if err != nil {
		return nil, "", fmt.Errorf("cannot create a private recording file: %w", err)
	}
	return f, f.Name(), nil
}

// captionOrPrompt validates the caption, or asks for one line on the terminal.
func captionOrPrompt(env stdio, caption string) (string, error) {
	if caption == "" {
		if env.In == nil {
			return "", errors.New("a recording needs a caption: pass --caption TEXT")
		}
		fmt.Fprint(env.Err, "Caption for this recording (one line): ")
		line, err := readLine(env.In)
		if err != nil && line == "" {
			return "", errors.New("a recording needs a caption: pass --caption TEXT")
		}
		caption = line
	}
	caption = strings.TrimSpace(caption)
	if caption == "" || domain.ValidateText(caption, maxCaption, false) != nil {
		return "", fmt.Errorf("a recording needs a one-line caption of at most %d bytes", maxCaption)
	}
	return caption, nil
}

// readLine reads one line a byte at a time, so it takes nothing past the
// newline from a stream that is read again afterwards.
func readLine(r io.Reader) (string, error) {
	var line []byte
	one := make([]byte, 1)
	for len(line) < 1024 {
		n, err := r.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return strings.TrimRight(string(line), "\r"), nil
			}
			line = append(line, one[0])
		}
		if err != nil {
			return strings.TrimRight(string(line), "\r"), err
		}
	}
	return string(line), nil
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

func shellQuote(s string, always bool) string {
	if !always && shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// reportKept says where the recording is and how to upload it later.
func reportKept(env stdio, path, caption, base string, urlGiven bool) {
	cmd := "spindle record --upload " + shellQuote(path, false) + " --caption " + shellQuote(caption, true)
	if urlGiven {
		cmd += " --url " + shellQuote(base, false)
	}
	fmt.Fprintf(env.Err, "The recording was not lost. It is saved, private to you (mode 0600), at:\n  %s\nUpload it later with:\n  %s\n", path, cmd)
}

// uploadKept is `spindle record --upload FILE`.
func uploadKept(env stdio, base string, urlGiven bool, path, caption string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() > cast.MaxFileBytes {
		return fmt.Errorf("%s is larger than a recording can be (2 MiB of output)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if _, err := cast.Read(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("%s is not a valid terminal recording: %w", path, err)
	}
	capText, err := captionOrPrompt(env, caption)
	if err != nil {
		return err
	}
	reply, err := uploadData(base, capText, data)
	if err != nil {
		fmt.Fprintf(env.Err, "Not uploaded. %s is unchanged.\n", path)
		return err
	}
	reply.print(env.Out)
	return nil
}

type uploadReply struct {
	AssetID string `json:"asset_id"`
	Hits    []struct {
		TimeMS int64  `json:"time_ms"`
		Line   int    `json:"line"`
		Rule   string `json:"rule"`
	} `json:"hits"`
}

// print shows the recording ID and the scan result. It shows positions
// only: the gateway does not send matched values, and none are printed.
func (u uploadReply) print(w io.Writer) {
	fmt.Fprintf(w, "Recording ID: %s\n", u.AssetID)
	if len(u.Hits) == 0 {
		fmt.Fprintln(w, "No likely secrets found.")
	} else {
		hits := make(scan.Hits, 0, len(u.Hits))
		for _, h := range u.Hits {
			hits = append(hits, scan.Hit{TimeMS: h.TimeMS, Line: h.Line, Rule: h.Rule})
		}
		fmt.Fprintln(w, hits.String())
	}
	fmt.Fprintf(w, "Play it privately with: spindle play %s\n", u.AssetID)
}

// uploadData sends the recording to the gateway's private asset store. It
// is not attached to anything (S5).
func uploadData(base, caption string, data []byte) (uploadReply, error) {
	var reply uploadReply
	httpClient, err := client.New(base)
	if err != nil {
		return reply, err
	}
	target := strings.TrimRight(base, "/") + "/api/recordings?caption=" + url.QueryEscape(caption)
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(data))
	if err != nil {
		return reply, err
	}
	req.Header.Set("Content-Type", "application/x-asciicast")
	resp, err := httpClient.Do(req)
	if err != nil {
		return reply, explainUnreachable(base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusCreated {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return reply, fmt.Errorf("the gateway refused the recording: %s", e.Error)
	}
	if err := json.Unmarshal(body, &reply); err != nil || reply.AssetID == "" {
		return reply, errors.New("the gateway's reply was not a recording ID")
	}
	return reply, nil
}
