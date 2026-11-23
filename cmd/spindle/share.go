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
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"spindle.local/spindle/internal/client"
	"spindle.local/spindle/internal/termshare/reason"
	"spindle.local/spindle/internal/termshare/record"
)

const (
	// shareUnsupportedMessage is the S12-style text for platforms without a PTY.
	shareUnsupportedMessage = "Sharing is not available on this platform in this release. It needs a PTY."

	shareStopHint = "Ctrl+] stops"
	maxShareLinks = 5

	shareChunkBytes = 64 << 10  // the gateway refuses a larger /output body
	shareQueueBytes = 256 << 10 // output waiting for the gateway; a full queue stops the share

	queueFullReason = "the gateway could not keep up with the output"

	// After the command exits, queued output gets this long to reach the
	// gateway, then the viewers get a short moment to receive the last frame
	// (the hub publishes at most every 50 ms and drops unpublished input on Stop).
	shareDrainLimit     = 2 * time.Second
	finalFrameGrace     = 250 * time.Millisecond
	shareRequestTimeout = 5 * time.Second
	maxLostPolls        = 10
)

// sharePollEvery is how often the audience count is read from the gateway.
var sharePollEvery = time.Second

// shareItem is one thing to send to the gateway: output bytes, or a resize.
type shareItem struct {
	data []byte
	size *record.Size
}

// shareQueue holds what has not reached the gateway yet. It is bounded by
// bytes. add never blocks, so the local terminal never waits for the gateway.
type shareQueue struct {
	mu       sync.Mutex
	limit    int
	items    []shareItem
	bytes    int
	closed   bool
	overflow bool
	wake     chan struct{}
}

func newShareQueue(limit int) *shareQueue {
	return &shareQueue{limit: limit, wake: make(chan struct{}, 1)}
}

func (q *shareQueue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// add queues output in pieces of at most shareChunkBytes. It reports false,
// and queues nothing, when the queue is closed or the output does not fit.
func (q *shareQueue) add(p []byte) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	if q.bytes+len(p) > q.limit {
		q.overflow = true
		return false
	}
	q.bytes += len(p)
	for len(p) > 0 {
		if n := len(q.items); n > 0 && q.items[n-1].size == nil && len(q.items[n-1].data) < shareChunkBytes {
			room := shareChunkBytes - len(q.items[n-1].data)
			take := min(room, len(p))
			q.items[n-1].data = append(q.items[n-1].data, p[:take]...)
			p = p[take:]
			continue
		}
		take := min(shareChunkBytes, len(p))
		q.items = append(q.items, shareItem{data: append([]byte(nil), p[:take]...)})
		p = p[take:]
	}
	q.signal()
	return true
}

const resizeCost = 16

func (q *shareQueue) addResize(sz record.Size) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	if q.bytes+resizeCost > q.limit {
		q.overflow = true
		return false
	}
	q.bytes += resizeCost
	q.items = append(q.items, shareItem{size: &sz})
	q.signal()
	return true
}

func (q *shareQueue) overflowed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.overflow
}

// close lets next return what is queued, then report the end.
func (q *shareQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

// discard drops what is queued and closes the queue.
func (q *shareQueue) discard() {
	q.mu.Lock()
	q.items, q.bytes, q.closed = nil, 0, true
	q.mu.Unlock()
	q.signal()
}

// next returns the oldest item. When block is set it waits for one; it
// reports false once the queue is closed and empty.
func (q *shareQueue) next(block bool) (shareItem, bool) {
	for {
		q.mu.Lock()
		if len(q.items) > 0 {
			it := q.items[0]
			q.items = q.items[1:]
			if it.size != nil {
				q.bytes -= resizeCost
			} else {
				q.bytes -= len(it.data)
			}
			q.mu.Unlock()
			return it, true
		}
		closed := q.closed
		q.mu.Unlock()
		if closed || !block {
			return shareItem{}, false
		}
		<-q.wake
	}
}

// shareRun is one share from the publisher's side.
type shareRun struct {
	hc   *http.Client
	base string
	id   string
	q    *shareQueue

	cancel context.CancelFunc // ends the command

	mu     sync.Mutex
	reason string // first reason wins
	code   string // viewer-facing stop reason sent to the gateway; first wins

	audience atomic.Int64
	stopOnce sync.Once
}

// end records why the share is ending (the first reason wins), stops the
// command, and tells the gateway so viewers are not kept waiting for the child.
func (s *shareRun) end(reason, code string) {
	s.mu.Lock()
	if s.reason == "" {
		s.reason = reason
	}
	s.mu.Unlock()
	s.setCode(code)
	s.q.discard()
	s.cancel()
	go s.stop()
}

// setCode picks what viewers are told; the first call wins. The gateway maps
// it to fixed text: exited, stopped, time_limit, lost or behind.
func (s *shareRun) setCode(code string) {
	s.mu.Lock()
	if s.code == "" {
		s.code = code
	}
	s.mu.Unlock()
}

func (s *shareRun) why() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

// stop asks the gateway to end the share. It runs once; errors are ignored
// because the share may already have ended.
func (s *shareRun) stop() {
	s.stopOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), shareRequestTimeout)
		defer cancel()
		s.mu.Lock()
		code := orDefault(s.code, reason.KeyStopped)
		s.mu.Unlock()
		payload, _ := json.Marshal(map[string]string{"reason": code})
		_, _, _ = s.call(ctx, http.MethodPost, "/stop", "application/json", payload)
	})
}

// call sends one request for this share (path "" is the share itself).
func (s *shareRun) call(ctx context.Context, method, path, contentType string, body []byte) (int, []byte, error) {
	return doJSON(ctx, s.hc, method, s.base+"/api/shares/"+s.id+path, contentType, body)
}

func doJSON(ctx context.Context, hc *http.Client, method, target, contentType string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, data, nil
}

// gatewayReason pulls the reason out of a gateway error body.
func gatewayReason(body []byte) string {
	var e struct {
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &e)
	if e.Reason != "" {
		return e.Reason
	}
	return e.Error
}

// sender posts queued items to the gateway in order, one at a time.
func (s *shareRun) sender(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	for {
		it, ok := s.q.next(true)
		if !ok {
			return
		}
		var status int
		var body []byte
		var err error
		if it.size != nil {
			payload, _ := json.Marshal(map[string]int{"cols": it.size.Cols, "rows": it.size.Rows})
			status, body, err = s.call(ctx, http.MethodPost, "/resize", "application/json", payload)
		} else {
			status, body, err = s.call(ctx, http.MethodPost, "/output", "application/octet-stream", it.data)
		}
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			s.end("lost the connection to the gateway", reason.KeyLost)
			return
		case status == http.StatusNoContent || status == http.StatusOK:
		case status == http.StatusGone:
			s.end(orDefault(gatewayReason(body), "the gateway ended the share"), reason.KeyStopped)
			return
		case status == http.StatusNotFound:
			s.end("the gateway no longer has this share; it may have restarted", reason.KeyLost)
			return
		default:
			s.end(fmt.Sprintf("the gateway refused the output (%d)", status), reason.KeyLost)
			return
		}
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// poll reads the audience count once a second and notices when the gateway
// has ended the share.
func (s *shareRun) poll(ctx context.Context) {
	t := time.NewTicker(sharePollEvery)
	defer t.Stop()
	lost := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		aud, ended, why, err := s.status(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if lost++; lost >= maxLostPolls {
				s.end("lost the connection to the gateway", reason.KeyLost)
				return
			}
			continue
		}
		lost = 0
		if ended {
			s.end(orDefault(why, "the gateway ended the share"), reason.KeyStopped)
			return
		}
		s.audience.Store(int64(aud))
	}
}

// status reads GET /api/shares/{id}.
func (s *shareRun) status(ctx context.Context) (audience int, ended bool, reason string, err error) {
	ctx, cancel := context.WithTimeout(ctx, shareRequestTimeout)
	defer cancel()
	code, body, err := s.call(ctx, http.MethodGet, "", "", nil)
	if err != nil {
		return 0, false, "", err
	}
	switch code {
	case http.StatusGone:
		return 0, true, gatewayReason(body), nil
	case http.StatusNotFound:
		return 0, true, "the gateway no longer has this share; it may have restarted", nil
	case http.StatusOK:
	default:
		return 0, false, "", fmt.Errorf("status %d", code)
	}
	var st struct {
		Audience int    `json:"audience"`
		Ended    bool   `json:"ended"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(body, &st); err != nil {
		return 0, false, "", err
	}
	return st.Audience, st.Ended, st.Reason, nil
}

// shareDisplay shows the command's output on the user's terminal, then queues
// it for the gateway. It never waits for the gateway.
type shareDisplay struct {
	local io.Writer
	s     *shareRun
}

func (d shareDisplay) Write(p []byte) (int, error) {
	if d.local != nil {
		_, _ = d.local.Write(p) // best effort, as in record
	}
	if !d.s.q.add(p) && d.s.q.overflowed() {
		d.s.end(queueFullReason, reason.KeyBehind)
	}
	return len(p), nil
}

// shareLink is one viewer link and its expiry.
type shareLink struct {
	URL     string    `json:"url"`
	Expires time.Time `json:"expires"`
}

func runShare(env stdio, args []string) error {
	f := flag.NewFlagSet("share", flag.ContinueOnError)
	f.SetOutput(env.Err)
	base := f.String("url", defaultGatewayURL, "workspace URL")
	nLinks := f.Int("links", 1, "number of one-use viewer links to create (1 to 5)")
	f.Usage = func() {
		fmt.Fprint(env.Err, "Usage: spindle share [--url URL] [--links N] [-- command args]\n\nShares one command (default: your shell) live and read-only with the people you give a viewing link.\nAnyone with a link can watch the screen until the share ends. Nothing is recorded.\nCtrl+] stops the share. At most 5 viewers, 5 minutes.\n\n")
		f.PrintDefaults()
	}
	if err := record.Available(); err != nil {
		var old record.ErrUnsupported
		if errors.As(err, &old) && old.Build != 0 {
			return fmt.Errorf("Sharing on Windows needs Windows 10 version 1809 (build %d) or later. This is build %d.", record.MinWindowsBuild, old.Build)
		}
		return errors.New(shareUnsupportedMessage)
	}
	if err := parseFlags(f, args); err != nil {
		return err
	}
	command := f.Args()
	if i := len(args) - len(command) - 1; len(command) > 0 && (i < 0 || args[i] != "--") {
		return errors.New("put the command after --, for example: spindle share -- make test")
	}
	if *nLinks < 1 || *nLinks > maxShareLinks {
		return fmt.Errorf("--links must be 1 to %d", maxShareLinks)
	}
	*base = strings.TrimRight(*base, "/")
	hc, err := client.New(*base)
	if err != nil {
		return err
	}
	cols, rows := recordSize(env)
	id, err := createShare(hc, *base, cols, rows)
	if err != nil {
		return err
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stopSignals()
	ctx, cancel := context.WithCancel(sigCtx)
	defer cancel()
	sendCtx, abandon := context.WithCancel(context.Background())
	defer abandon()

	s := &shareRun{hc: hc, base: *base, id: id, q: newShareQueue(shareQueueBytes), cancel: cancel}
	// Every way out ends the share on the gateway, panics included.
	defer s.stop()

	links, err := createLinks(ctx, s, *nLinks)
	if err != nil {
		return err
	}
	printLinks(env.Err, links)

	status, clearIndicator := startIndicator(env, func(st record.Status) string {
		return record.FormatStatusAs(fmt.Sprintf("Sharing  %d watching", s.audience.Load()), st, shareStopHint)
	})
	if env.Ready != nil {
		env.Ready()
	}

	filter := &stopFilter{what: "share", r: env.In, stop: func() { s.end("you stopped it", reason.KeyStopped) }}
	cfg := record.Config{NoRecording: true, Display: shareDisplay{local: env.Out, s: s}, Input: filter, Status: status, Cols: cols, Rows: rows}
	if env.In == nil {
		cfg.Input = nil
	}
	if len(command) > 0 {
		cfg.Command, cfg.Args = command[0], command[1:]
	}
	if src := watchWindow(ctx, env); src != nil {
		cfg.Resize = teeResize(ctx, s, src)
	}

	sendDone := make(chan struct{})
	go s.sender(sendCtx, sendDone)
	go s.poll(ctx)

	res, runErr := runInRawMode(env, ctx, cfg)
	// The terminal is back to normal here.
	if ferr := filter.err(); ferr != nil && runErr == nil {
		runErr = ferr
	}

	exited := res.Reason == record.StopExited && s.why() == "" && runErr == nil
	if exited {
		// Let what the command printed last reach the viewers before the end.
		s.q.close()
		select {
		case <-sendDone:
			time.Sleep(finalFrameGrace)
		case <-time.After(shareDrainLimit):
		}
		if aud, ended, _, err := s.status(context.Background()); err == nil && !ended {
			s.audience.Store(int64(aud))
		}
	}
	switch {
	case runErr != nil:
		s.setCode(reason.KeyStopped)
	case res.Reason == record.StopExited:
		s.setCode(reason.KeyExited)
	case res.Reason == record.StopTimeLimit:
		s.setCode(reason.KeyTimeLimit)
	}
	s.stop()
	s.q.discard()
	abandon()

	ending := s.why()
	switch {
	case runErr != nil:
		ending = "an error stopped it"
	case ending != "":
	case res.Reason == record.StopExited:
		ending = "the command exited"
	case res.Reason == record.StopTimeLimit:
		ending = "5-minute limit"
	case sigCtx.Err() != nil:
		ending = "you were interrupted"
	default:
		ending = "the share ended"
	}
	clearIndicator()
	n := s.audience.Load()
	fmt.Fprintf(env.Err, "Sharing stopped: %s. %s\n", ending, viewersText(n))
	return runErr
}

func viewersText(n int64) string {
	if n == 1 {
		return "1 viewer was watching."
	}
	return fmt.Sprintf("%d viewers were watching.", n)
}

// teeResize sends each size to the gateway (in order with the output) and on
// to the command's terminal.
func teeResize(ctx context.Context, s *shareRun, src <-chan record.Size) <-chan record.Size {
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
				if !s.q.addResize(sz) && s.q.overflowed() {
					s.end(queueFullReason, reason.KeyBehind)
					return
				}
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

// createShare starts the share on the gateway. Nothing runs before it succeeds.
func createShare(hc *http.Client, base string, cols, rows int) (string, error) {
	payload, _ := json.Marshal(map[string]int{"cols": cols, "rows": rows})
	ctx, cancel := context.WithTimeout(context.Background(), shareRequestTimeout*2)
	defer cancel()
	code, body, err := doJSON(ctx, hc, http.MethodPost, base+"/api/shares", "application/json", payload)
	if err != nil {
		return "", explainUnreachable(base, err)
	}
	if code == http.StatusCreated {
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(body, &out); err != nil || out.ID == "" {
			return "", errors.New("the gateway's reply was not a share ID")
		}
		return out.ID, nil
	}
	var e struct {
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &e)
	msg := orDefault(e.Error, http.StatusText(code))
	if code == http.StatusConflict && e.Reason != "" {
		return "", fmt.Errorf("cannot share: %s (%s)", msg, e.Reason)
	}
	return "", fmt.Errorf("the gateway refused the share: %s", msg)
}

// createLinks asks for n one-use viewer links. On any failure it ends the share.
func createLinks(ctx context.Context, s *shareRun, n int) ([]shareLink, error) {
	var links []shareLink
	for i := 0; i < n; i++ {
		cctx, cancel := context.WithTimeout(ctx, shareRequestTimeout*2)
		code, body, err := s.call(cctx, http.MethodPost, "/links", "application/json", []byte("{}"))
		cancel()
		if err == nil && code != http.StatusOK {
			err = fmt.Errorf("the gateway refused a viewer link: %s", orDefault(gatewayReason(body), http.StatusText(code)))
		}
		var l shareLink
		if err == nil {
			if jerr := json.Unmarshal(body, &l); jerr != nil || l.URL == "" {
				err = errors.New("the gateway's reply was not a viewer link")
			}
		}
		if err != nil {
			s.stop()
			return nil, err
		}
		links = append(links, l)
	}
	return links, nil
}

func printLinks(w io.Writer, links []shareLink) {
	fmt.Fprintln(w, "Viewer links (each works once):")
	for _, l := range links {
		fmt.Fprintf(w, "  %s  expires %s\n", l.URL, l.Expires.Local().Format("15:04"))
	}
	fmt.Fprintln(w, "Anyone with a link can watch this terminal screen live until the share ends. Nothing is recorded.")
}
