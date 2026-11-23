package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/media"
	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/scan"
	"spindle.local/spindle/internal/termshare/screen"
	"spindle.local/spindle/internal/workspace"
)

// recordingDeadline is the render deadline of design.md Limits (T7).
const recordingDeadline = 10 * time.Second

const (
	heavyMessage = "This recording is too heavy to play back; record a shorter or quieter session."

	maxFrameWindowMS = 60_000
	frameStepMS      = 250
	maxFrames        = 600

	// renderChunk is how much captured output one Write carries, so a render
	// notices its deadline soon after it passes. The screen adapter's output
	// does not depend on how the bytes are split into writes.
	renderChunk = 16 << 10
)

// writeChunks feeds data to scr in small pieces and stops when ctx ends.
func writeChunks(ctx context.Context, scr screen.Screen, data []byte) error {
	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(len(data), renderChunk)
		scr.Write(data[:n])
		data = data[n:]
	}
	return ctx.Err()
}

// deadlineScreen stops feeding the emulator once its deadline has passed, so
// an abandoned render returns its worker quickly instead of running to the end.
type deadlineScreen struct {
	screen.Screen
	ctx context.Context
}

func (d deadlineScreen) Write(p []byte) { _ = writeChunks(d.ctx, d.Screen, p) }

// ctxReader fails reads once its context is done.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > 16<<10 {
		p = p[:16<<10] // check the deadline at least every 16 KiB
	}
	return c.r.Read(p)
}

type hitJSON struct {
	TimeMS int64  `json:"time_ms"`
	Line   int    `json:"line"`
	Rule   string `json:"rule"`
}

type listedRecording struct {
	ID         string          `json:"id"`
	Caption    string          `json:"caption"`
	DurationMS int             `json:"duration_ms"`
	Cols       int             `json:"cols"`
	Rows       int             `json:"rows"`
	Created    time.Time       `json:"created"`
	Hits       []hitJSON       `json:"hits"`
	Ref        domain.MediaRef `json:"ref"`
}

func recordingRoutes(mux *http.ServeMux, w *workspace.Workspace, g *guard) {
	deadline := g.config.RecordingDeadline
	if deadline <= 0 {
		deadline = recordingDeadline
	}

	// Both routes are owner only. In hosted mode the guard has already refused
	// device sessions, because these paths are not on a device's allowlist.
	mux.HandleFunc("POST /api/recordings", func(rw http.ResponseWriter, r *http.Request) {
		// Same read-deadline handling as POST /api/media: the deadline stays
		// after the handler returns, so an early reply cannot be held open by a
		// stalled body that net/http would otherwise drain without a limit.
		_ = http.NewResponseController(rw).SetReadDeadline(time.Now().Add(2 * time.Second))
		r.Body = http.MaxBytesReader(rw, r.Body, cast.MaxFileBytes)
		caption := r.URL.Query().Get("caption")
		if err := domain.ValidateText(caption, 240, false); err != nil {
			reply(rw, 400, map[string]string{"error": "a recording needs a one-line caption of at most 240 bytes"})
			return
		}
		var data []byte
		var hits scan.Hits
		// Read, validate and render once before anything is stored. The scan
		// replays the recording through screen.New, so it is the render.
		err := w.RunBounded(r.Context(), deadline, func(ctx context.Context) error {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return err
			}
			// The reader stops at the deadline too, so an abandoned scan also
			// stops its raw-text pass and frees its worker promptly.
			found, err := scan.Scan(ctxReader{ctx, bytes.NewReader(body)}, scan.WithScreen(func(cols, rows int) screen.Screen {
				return deadlineScreen{screen.New(cols, rows), ctx}
			}))
			if err != nil {
				return fmt.Errorf("not a valid terminal recording: %w", err)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			data, hits = body, found
			return nil
		})
		if err != nil {
			recordingError(rw, err)
			return
		}
		ref, err := w.AddRecording(r.Context(), bytes.NewReader(data), caption)
		if err != nil {
			recordingError(rw, err)
			return
		}
		// The scan is stored with the recording so that listing it later does
		// not render it again. Without it the recording is removed.
		stored := make([]media.ScanHit, 0, len(hits))
		for _, h := range hits {
			stored = append(stored, media.ScanHit{TimeMS: h.TimeMS, Line: h.Line, Rule: h.Rule})
		}
		if err := w.SaveRecordingScan(ref, media.RecordingScan{Created: time.Now(), Hits: stored}); err != nil {
			recordingError(rw, err)
			return
		}
		out := make([]hitJSON, 0, len(hits))
		for _, h := range hits {
			out = append(out, hitJSON{h.TimeMS, h.Line, h.Rule})
		}
		reply(rw, http.StatusCreated, struct {
			domain.MediaRef
			Hits []hitJSON `json:"hits"`
		}{ref, out})
	})

	// The recordings the owner can still attach: not carried by any decision
	// or reply, newest first, at most 50, with the hits found at upload.
	mux.HandleFunc("GET /api/recordings", func(rw http.ResponseWriter, r *http.Request) {
		recordings, err := w.ListRecordings(r.Context())
		if err != nil {
			recordingError(rw, err)
			return
		}
		items := make([]listedRecording, 0, len(recordings))
		for _, rec := range recordings {
			hits := make([]hitJSON, 0, len(rec.Scan.Hits))
			for _, h := range rec.Scan.Hits {
				hits = append(hits, hitJSON{h.TimeMS, h.Line, h.Rule})
			}
			items = append(items, listedRecording{ID: rec.Ref.AssetID, Caption: rec.Ref.AltText, DurationMS: rec.Ref.DurationMS, Cols: rec.Ref.Cols, Rows: rec.Ref.Rows, Created: rec.Scan.Created, Hits: hits, Ref: rec.Ref})
		}
		reply(rw, 200, map[string]any{"recordings": items})
	})

	// serveFrames answers one window of frames. resolve finds the recording
	// the caller may read; the window, deadline and worker bounds are the same
	// for the owner and for a device.
	serveFrames := func(rw http.ResponseWriter, r *http.Request, resolve func() (domain.MediaRef, error)) {
		q := r.URL.Query()
		from, to, ok := frameWindow(q.Get("from"), q.Get("to"))
		if !ok {
			reply(rw, 400, map[string]string{"error": "from and to are milliseconds; from must not pass to, and the window is at most 60 s"})
			return
		}
		ref, err := resolve()
		if err != nil {
			recordingError(rw, err)
			return
		}
		if !ref.IsRecording() {
			reply(rw, 400, map[string]string{"error": media.ErrNotRecording.Error()})
			return
		}
		var frames []frameJSON
		err = w.RunBounded(r.Context(), deadline, func(ctx context.Context) error {
			data, err := w.RecordingBytes(ctx, ref)
			if err != nil {
				return err
			}
			out, err := replayFrames(ctx, data, from, to)
			if err != nil {
				return err
			}
			frames = out
			return nil
		})
		if err != nil {
			recordingError(rw, err)
			return
		}
		reply(rw, 200, struct {
			AssetID string      `json:"asset_id"`
			From    int64       `json:"from"`
			To      int64       `json:"to"`
			Frames  []frameJSON `json:"frames"`
		}{ref.AssetID, from, to, frames})
	}

	mux.HandleFunc("GET /api/recordings/frames", func(rw http.ResponseWriter, r *http.Request) {
		serveFrames(rw, r, func() (domain.MediaRef, error) {
			return w.Attachment(r.URL.Query().Get("article"), r.URL.Query().Get("asset"))
		})
	})

	// The device-scoped route, modelled on GET /api/handoff/media/*: the
	// session must be bound to the ticket, and the recording must be attached
	// to an article of that handoff's thread. It is checked again after the
	// render, so a handoff revoked meanwhile gets no frames.
	mux.HandleFunc("GET /api/handoff/recordings/frames", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ticket := q.Get("ticket")
		if !g.ticket(r, ticket) {
			reply(rw, 403, map[string]string{"error": "this session cannot access that handoff"})
			return
		}
		serveFrames(rw, r, func() (domain.MediaRef, error) {
			return w.PhoneAttachment(ticket, q.Get("article"), q.Get("asset"))
		})
	})
}

// frameWindow parses from and to. A missing from is 0; a missing to is from
// plus the 60 s limit.
func frameWindow(rawFrom, rawTo string) (from, to int64, ok bool) {
	var err error
	if rawFrom != "" {
		if from, err = strconv.ParseInt(rawFrom, 10, 64); err != nil {
			return 0, 0, false
		}
	}
	to = from + maxFrameWindowMS
	if rawTo != "" {
		if to, err = strconv.ParseInt(rawTo, 10, 64); err != nil {
			return 0, 0, false
		}
	}
	if from < 0 || to < from || to-from > maxFrameWindowMS {
		return 0, 0, false
	}
	return from, to, true
}

type colorJSON struct {
	Kind  string `json:"kind"`
	Index *int   `json:"index,omitempty"`
	R     *int   `json:"r,omitempty"`
	G     *int   `json:"g,omitempty"`
	B     *int   `json:"b,omitempty"`
}

type spanJSON struct {
	Text  string    `json:"text"`
	Attrs []string  `json:"attrs"`
	FG    colorJSON `json:"fg"`
	BG    colorJSON `json:"bg"`
}

type frameJSON struct {
	MS    int64        `json:"ms"`
	Cols  int          `json:"cols"`
	Rows  int          `json:"rows"`
	Lines [][]spanJSON `json:"lines"`
}

func colorOf(c screen.Color) colorJSON {
	num := func(v uint8) *int { n := int(v); return &n }
	switch c.Kind {
	case screen.Color16:
		return colorJSON{Kind: "16", Index: num(c.Index)}
	case screen.Color256:
		return colorJSON{Kind: "256", Index: num(c.Index)}
	case screen.ColorRGB:
		return colorJSON{Kind: "rgb", R: num(c.R), G: num(c.G), B: num(c.B)}
	}
	return colorJSON{Kind: "default"}
}

// frameOf copies a screen.Frame. Nothing else from the emulator reaches the
// response. Trailing plain blank spans and blank lines are left out; Cols and
// Rows tell the client the full size.
func frameOf(ms int64, f screen.Frame) (frameJSON, error) {
	if err := f.Validate(); err != nil {
		return frameJSON{}, err
	}
	out := frameJSON{MS: ms, Cols: f.Cols, Rows: f.Rows, Lines: make([][]spanJSON, 0, len(f.Lines))}
	for _, line := range f.Lines {
		spans := make([]spanJSON, 0, len(line))
		for _, s := range line {
			attrs := []string{}
			for _, a := range []struct {
				bit  screen.Attr
				name string
			}{{screen.Bold, "bold"}, {screen.Faint, "faint"}, {screen.Italic, "italic"}, {screen.Underline, "underline"}, {screen.Reverse, "reverse"}} {
				if s.Attr&a.bit != 0 {
					attrs = append(attrs, a.name)
				}
			}
			spans = append(spans, spanJSON{s.Text, attrs, colorOf(s.FG), colorOf(s.BG)})
		}
		for len(spans) > 0 {
			last := line[len(spans)-1]
			if last.Attr != 0 || last.BG.Kind != screen.ColorDefault || len(bytes.TrimRight([]byte(last.Text), " ")) != 0 {
				break
			}
			spans = spans[:len(spans)-1]
		}
		out.Lines = append(out.Lines, spans)
	}
	for len(out.Lines) > 0 && len(out.Lines[len(out.Lines)-1]) == 0 {
		out.Lines = out.Lines[:len(out.Lines)-1]
	}
	return out, nil
}

// replayFrames replays a recording through screen.New and samples the screen
// at from, then every 250 ms, and at the end of the window. The window ends at
// to or at the last event, whichever is earlier, but always has one frame. A
// frame at time t shows every event up to and including t.
func replayFrames(ctx context.Context, data []byte, from, to int64) ([]frameJSON, error) {
	file, err := cast.Read(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var last int64
	for _, e := range file.Events {
		last = max(last, int64(e.Time*1000+0.5))
	}
	end := max(min(to, last), from)
	scr := screen.New(file.Header.Width, file.Header.Height)
	defer scr.Close()

	var frames []frameJSON
	next := 0
	sample := func(t int64) error {
		for next < len(file.Events) {
			e := file.Events[next]
			if int64(e.Time*1000+0.5) > t {
				break
			}
			switch e.Code {
			case "o":
				if err := writeChunks(ctx, scr, []byte(e.Data)); err != nil {
					return err
				}
			case "r":
				var c, r int
				if _, err := fmt.Sscanf(e.Data, "%dx%d", &c, &r); err == nil {
					scr.Resize(c, r)
				}
			}
			next++
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		frame, err := frameOf(t, scr.Frame())
		if err != nil {
			return err
		}
		frames = append(frames, frame)
		return nil
	}
	for t := from; t < end && len(frames) < maxFrames-1; t += frameStepMS {
		if err := sample(t); err != nil {
			return nil, err
		}
	}
	if err := sample(end); err != nil {
		return nil, err
	}
	return frames, nil
}

func recordingError(rw http.ResponseWriter, err error) {
	status, message := 400, err.Error()
	var oversized *http.MaxBytesError
	var limit *cast.LimitError
	switch {
	case errors.Is(err, media.ErrBusy):
		status = 429
	case errors.Is(err, media.ErrUnavailable), errors.Is(err, workspace.ErrNotFound):
		status = 404
	case errors.Is(err, context.DeadlineExceeded):
		status, message = 422, heavyMessage
	case errors.Is(err, context.Canceled):
		status, message = 408, "Recording request cancelled."
	case errors.Is(err, os.ErrDeadlineExceeded):
		status, message = 408, "The upload stalled and was stopped."
	case errors.As(err, &oversized), errors.As(err, &limit):
		status, message = 413, "Recording exceeds the 2 MiB limit."
	}
	reply(rw, status, map[string]string{"error": message})
}
