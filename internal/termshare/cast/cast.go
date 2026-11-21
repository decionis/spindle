// Package cast reads and writes asciicast v2 recordings with hard bounds (S3, S4).
//
// A file is a JSON header line followed by event lines [time, code, data].
// Only output ("o") and resize ("r", data "COLSxROWS") events are allowed.
// Input events are rejected on both sides so keystrokes can never be stored.
// The package uses only an io.Reader and an io.Writer.
package cast

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits match design.md.
const (
	MaxCols        = 300
	MaxRows        = 100
	MaxOutputBytes = 2 << 20 // total event data, 2 MiB
	MaxDurationSec = 300     // final event time, 5 minutes

	// HeaderAllowance is the room above MaxOutputBytes for the header, event
	// times, codes and JSON escaping. MaxFileBytes is the most a reader will
	// take from its io.Reader.
	HeaderAllowance = 64 << 10
	MaxFileBytes    = MaxOutputBytes + HeaderAllowance
)

// Limit names the bound that was exceeded.
type Limit string

const (
	LimitOutput   Limit = "output size (2 MiB)"
	LimitDuration Limit = "duration (5 minutes)"
	LimitSize     Limit = "terminal size (300x100)"
	LimitBytes    Limit = "file size (2 MiB plus header allowance)"
)

// LimitError reports which limit a file or event exceeded.
type LimitError struct{ Limit Limit }

func (e *LimitError) Error() string { return "cast: limit exceeded: " + string(e.Limit) }

// Sentinel errors, wrapped with context where useful.
var (
	ErrInputEvent    = errors.New("cast: input events are not allowed")
	ErrUnknownEvent  = errors.New("cast: unknown event code")
	ErrTimeBackwards = errors.New("cast: event time goes backwards")
	ErrBadHeader     = errors.New("cast: invalid header")
	ErrBadEvent      = errors.New("cast: invalid event")
)

// Header is the first line of a file. Other asciicast header fields, such as
// env, are ignored on read and never written (S3).
type Header struct {
	Version   int    `json:"version"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Timestamp int64  `json:"timestamp"`
	Title     string `json:"title,omitempty"`
}

// Event is one output or resize event. Time is seconds since the start.
type Event struct {
	Time float64
	Code string // "o" or "r"
	Data string
}

// File is a fully validated recording.
type File struct {
	Header Header
	Events []Event
}

func checkSize(cols, rows int) error {
	if cols < 1 || rows < 1 {
		return fmt.Errorf("%w: size %dx%d", ErrBadEvent, cols, rows)
	}
	if cols > MaxCols || rows > MaxRows {
		return &LimitError{LimitSize}
	}
	return nil
}

func checkHeader(h Header) error {
	if h.Version != 2 {
		return fmt.Errorf("%w: version %d, want 2", ErrBadHeader, h.Version)
	}
	if err := checkSize(h.Width, h.Height); err != nil {
		if errors.Is(err, ErrBadEvent) {
			return fmt.Errorf("%w: size %dx%d", ErrBadHeader, h.Width, h.Height)
		}
		return err
	}
	return nil
}

func parseResize(s string) (cols, rows int, err error) {
	c, r, ok := strings.Cut(s, "x")
	if !ok {
		return 0, 0, fmt.Errorf("%w: resize data %q", ErrBadEvent, s)
	}
	cols, err1 := strconv.Atoi(c)
	rows, err2 := strconv.Atoi(r)
	if err1 != nil || err2 != nil || strings.HasPrefix(c, "+") || strings.HasPrefix(r, "+") {
		return 0, 0, fmt.Errorf("%w: resize data %q", ErrBadEvent, s)
	}
	return cols, rows, checkSize(cols, rows)
}

// validator holds the state shared by the reader and the writer so that both
// enforce exactly the same rules.
type validator struct {
	last   float64
	output int
}

// check validates e against the running state and, on success, advances it.
func (v *validator) check(e Event) error {
	switch e.Code {
	case "o":
	case "r":
		if _, _, err := parseResize(e.Data); err != nil {
			return err
		}
	case "i":
		return ErrInputEvent
	default:
		return fmt.Errorf("%w: %q", ErrUnknownEvent, e.Code)
	}
	if !utf8.ValidString(e.Data) {
		return fmt.Errorf("%w: data is not valid UTF-8", ErrBadEvent)
	}
	if math.IsNaN(e.Time) || math.IsInf(e.Time, 0) || e.Time < 0 {
		return fmt.Errorf("%w: time %v", ErrBadEvent, e.Time)
	}
	if e.Time < v.last {
		return ErrTimeBackwards
	}
	if e.Time > MaxDurationSec {
		return &LimitError{LimitDuration}
	}
	if e.Code == "o" && v.output+len(e.Data) > MaxOutputBytes {
		return &LimitError{LimitOutput}
	}
	v.last = e.Time
	if e.Code == "o" {
		v.output += len(e.Data)
	}
	return nil
}

// Read parses and validates a recording. It takes at most MaxFileBytes from r.
func Read(r io.Reader) (*File, error) {
	lr := &io.LimitedReader{R: r, N: MaxFileBytes + 1}
	br := bufio.NewReader(lr)
	over := func() bool { return lr.N == 0 } // the extra byte was consumed

	line, err := br.ReadBytes('\n')
	if over() {
		return nil, &LimitError{LimitBytes}
	}
	if err != nil && err != io.EOF {
		return nil, err
	}
	var h Header
	if jerr := json.Unmarshal(line, &h); jerr != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadHeader, jerr)
	}
	if err := checkHeader(h); err != nil {
		return nil, err
	}
	f := &File{Header: h}
	var v validator
	for n := 2; err == nil; n++ {
		line, err = br.ReadBytes('\n')
		if over() {
			return nil, &LimitError{LimitBytes}
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		if len(line) == 0 && err == io.EOF {
			break
		}
		e, perr := parseEvent(line)
		if perr == nil {
			perr = v.check(e)
		}
		if perr != nil {
			return nil, fmt.Errorf("line %d: %w", n, perr)
		}
		f.Events = append(f.Events, e)
	}
	return f, nil
}

func parseEvent(line []byte) (Event, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(bytes.TrimRight(line, "\r\n"), &parts); err != nil || len(parts) != 3 {
		return Event{}, fmt.Errorf("%w: want [time, code, data]", ErrBadEvent)
	}
	var e Event
	if err := json.Unmarshal(parts[1], &e.Code); err != nil {
		return Event{}, fmt.Errorf("%w: code is not a string", ErrBadEvent)
	}
	// Reject input and unknown codes before looking at the rest.
	switch e.Code {
	case "o", "r":
	case "i":
		return Event{}, ErrInputEvent
	default:
		return Event{}, fmt.Errorf("%w: %q", ErrUnknownEvent, e.Code)
	}
	if err := json.Unmarshal(parts[0], &e.Time); err != nil {
		return Event{}, fmt.Errorf("%w: time is not a number", ErrBadEvent)
	}
	if err := json.Unmarshal(parts[2], &e.Data); err != nil {
		return Event{}, fmt.Errorf("%w: data is not a string", ErrBadEvent)
	}
	return e, nil
}

// Writer writes a validated recording. After an error nothing of the failed
// event has been written and the Writer stays usable.
type Writer struct {
	w       io.Writer
	v       validator
	written int
}

// NewWriter validates h and writes the header line.
func NewWriter(w io.Writer, h Header) (*Writer, error) {
	if err := checkHeader(h); err != nil {
		return nil, err
	}
	cw := &Writer{w: w}
	if err := cw.emit(h); err != nil {
		return nil, err
	}
	return cw, nil
}

func (w *Writer) emit(v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	if w.written+b.Len() > MaxFileBytes {
		return &LimitError{LimitBytes}
	}
	n, err := w.w.Write(b.Bytes())
	w.written += n
	return err
}

// WriteEvent validates and writes e. Input and unknown codes are rejected.
func (w *Writer) WriteEvent(e Event) error {
	saved := w.v
	if err := w.v.check(e); err != nil {
		w.v = saved
		return err
	}
	if err := w.emit([]any{e.Time, e.Code, e.Data}); err != nil {
		w.v = saved
		return err
	}
	return nil
}

// WriteOutput writes an output event at t seconds.
func (w *Writer) WriteOutput(t float64, data string) error {
	return w.WriteEvent(Event{Time: t, Code: "o", Data: data})
}

// WriteResize writes a resize event at t seconds.
func (w *Writer) WriteResize(t float64, cols, rows int) error {
	return w.WriteEvent(Event{Time: t, Code: "r", Data: fmt.Sprintf("%dx%d", cols, rows)})
}
