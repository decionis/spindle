// Package play holds the terminal player's logic: the key state machine, the
// frames to show, and the drawing of a frame (S8, S9).
//
// A Frame from the screen package is the only thing that is ever drawn.
// Captured bytes never reach the user's terminal; Render writes text and a
// fixed set of SGR sequences that this package generates itself.
package play

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"spindle.local/spindle/internal/termshare/cast"
	"spindle.local/spindle/internal/termshare/screen"
)

// SeekStep is how far Left and Right move (S9).
const SeekStep = 5 * time.Second

// SampleStep is the spacing of the frames a replay keeps. It is the same as
// the gateway's frame route, so local and remote playback seek alike.
const SampleStep = 250 * time.Millisecond

// Key is a player command.
type Key int

// The keys of S9.
const (
	KeySpace  Key = iota + 1 // play or pause
	KeyLeft                  // back 5 s
	KeyRight                 // forward 5 s
	KeySpeed1                // 1x
	KeySpeed2                // 2x
	KeyQuit                  // q or Esc
)

// ParseKeys turns bytes read from a raw terminal into player keys. Unknown
// keys and unknown escape sequences are ignored. An Esc that is not the start
// of a sequence quits.
func ParseKeys(p []byte) []Key {
	var keys []Key
	for i := 0; i < len(p); i++ {
		switch c := p[i]; c {
		case ' ':
			keys = append(keys, KeySpace)
		case '1':
			keys = append(keys, KeySpeed1)
		case '2':
			keys = append(keys, KeySpeed2)
		case 'q', 'Q':
			keys = append(keys, KeyQuit)
		case 0x1b:
			if i+1 >= len(p) || (p[i+1] != '[' && p[i+1] != 'O') {
				keys = append(keys, KeyQuit)
				continue
			}
			j := i + 2
			for j < len(p) && p[j] >= 0x20 && p[j] <= 0x3f { // parameters
				j++
			}
			if j >= len(p) {
				i = len(p)
				continue
			}
			switch p[j] {
			case 'D':
				keys = append(keys, KeyLeft)
			case 'C':
				keys = append(keys, KeyRight)
			}
			i = j
		}
	}
	return keys
}

// State is the player's position and mode. It does no I/O.
type State struct {
	Pos      time.Duration
	Duration time.Duration
	Speed    int // 1 or 2
	Playing  bool
	Quit     bool
}

// NewState starts playing at the beginning.
func NewState(duration time.Duration, speed int) State {
	if speed != 2 {
		speed = 1
	}
	return State{Duration: duration, Speed: speed, Playing: true}
}

// Press applies one key.
func (s *State) Press(k Key) {
	switch k {
	case KeySpace:
		if !s.Playing && s.Pos >= s.Duration {
			s.Pos = 0
		}
		s.Playing = !s.Playing
	case KeyLeft:
		s.Pos = max(s.Pos-SeekStep, 0)
	case KeyRight:
		s.Pos = min(s.Pos+SeekStep, s.Duration)
	case KeySpeed1:
		s.Speed = 1
	case KeySpeed2:
		s.Speed = 2
	case KeyQuit:
		s.Quit = true
	}
}

// Advance moves the position by d of wall time, at the current speed, when
// playing. It pauses at the end.
func (s *State) Advance(d time.Duration) {
	if !s.Playing || d <= 0 {
		return
	}
	s.Pos += d * time.Duration(s.Speed)
	if s.Pos >= s.Duration {
		s.Pos = s.Duration
		s.Playing = false
	}
}

// Frame is the screen at one moment.
type Frame struct {
	At     time.Duration
	Screen screen.Frame
}

// Recording is a sequence of frames, ordered by time, the first at 0.
type Recording struct {
	Frames   []Frame
	Duration time.Duration
}

// At returns the frame that was showing at pos: the last one at or before it.
func (r *Recording) At(pos time.Duration) screen.Frame {
	i := len(r.Frames) - 1
	for i > 0 && r.Frames[i].At > pos {
		i--
	}
	return r.Frames[i].Screen
}

// Index is the position of the frame At returns, so a caller can tell when
// the picture changes.
func (r *Recording) Index(pos time.Duration) int {
	i := len(r.Frames) - 1
	for i > 0 && r.Frames[i].At > pos {
		i--
	}
	return i
}

// FromFile replays an asciicast file through the isolated emulator and keeps
// a frame every SampleStep. It stops with ctx.
func FromFile(ctx context.Context, r io.Reader) (*Recording, error) {
	file, err := cast.Read(r)
	if err != nil {
		return nil, fmt.Errorf("not a valid terminal recording: %w", err)
	}
	ms := func(e cast.Event) time.Duration { return time.Duration(e.Time*1000+0.5) * time.Millisecond }
	var end time.Duration
	for _, e := range file.Events {
		end = max(end, ms(e))
	}
	scr := screen.New(file.Header.Width, file.Header.Height)
	defer scr.Close()
	rec := &Recording{Duration: end}
	next := 0
	sample := func(t time.Duration) error {
		for next < len(file.Events) && ms(file.Events[next]) <= t {
			e := file.Events[next]
			switch e.Code {
			case "o":
				data := []byte(e.Data)
				for len(data) > 0 {
					if err := ctx.Err(); err != nil {
						return err
					}
					n := min(len(data), 16<<10)
					scr.Write(data[:n])
					data = data[n:]
				}
			case "r":
				var c, rw int
				if _, err := fmt.Sscanf(e.Data, "%dx%d", &c, &rw); err == nil {
					scr.Resize(c, rw)
				}
			}
			next++
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		f := scr.Frame()
		if err := f.Validate(); err != nil {
			return err
		}
		rec.Frames = append(rec.Frames, Frame{At: t, Screen: f})
		return nil
	}
	for t := time.Duration(0); t < end; t += SampleStep {
		if err := sample(t); err != nil {
			return nil, err
		}
	}
	if err := sample(end); err != nil {
		return nil, err
	}
	return rec, nil
}

// FromFrames builds a Recording from frames fetched from the gateway.
func FromFrames(frames []Frame) (*Recording, error) {
	if len(frames) == 0 {
		return nil, errors.New("the recording has no frames")
	}
	return &Recording{Frames: frames, Duration: frames[len(frames)-1].At}, nil
}

type colorWire struct {
	Kind  string `json:"kind"`
	Index *int   `json:"index"`
	R     *int   `json:"r"`
	G     *int   `json:"g"`
	B     *int   `json:"b"`
}

type frameWire struct {
	MS    int64 `json:"ms"`
	Cols  int   `json:"cols"`
	Rows  int   `json:"rows"`
	Lines [][]struct {
		Text  string    `json:"text"`
		Attrs []string  `json:"attrs"`
		FG    colorWire `json:"fg"`
		BG    colorWire `json:"bg"`
	} `json:"lines"`
}

func (c colorWire) color() (screen.Color, error) {
	byte8 := func(p *int, max int) (uint8, error) {
		if p == nil || *p < 0 || *p > max {
			return 0, errors.New("color value out of range")
		}
		return uint8(*p), nil
	}
	var out screen.Color
	var err error
	switch c.Kind {
	case "", "default":
	case "16":
		out.Kind = screen.Color16
		out.Index, err = byte8(c.Index, 15)
	case "256":
		out.Kind = screen.Color256
		out.Index, err = byte8(c.Index, 255)
	case "rgb":
		out.Kind = screen.ColorRGB
		if out.R, err = byte8(c.R, 255); err == nil {
			if out.G, err = byte8(c.G, 255); err == nil {
				out.B, err = byte8(c.B, 255)
			}
		}
	default:
		err = fmt.Errorf("unknown color kind %q", c.Kind)
	}
	return out, err
}

var attrNames = map[string]screen.Attr{
	"bold": screen.Bold, "faint": screen.Faint, "italic": screen.Italic,
	"underline": screen.Underline, "reverse": screen.Reverse,
}

// MaxFramesResponse bounds what DecodeFrames reads.
const MaxFramesResponse = 32 << 20

// DecodeFrames reads the gateway's GET /api/recordings/frames reply. Every
// frame is rebuilt as a screen.Frame and validated, so a gateway cannot make
// the player draw anything outside the allowlist.
func DecodeFrames(r io.Reader) ([]Frame, error) {
	var reply struct {
		Frames []frameWire `json:"frames"`
	}
	if err := json.NewDecoder(io.LimitReader(r, MaxFramesResponse)).Decode(&reply); err != nil {
		return nil, fmt.Errorf("unreadable frames: %w", err)
	}
	frames := make([]Frame, 0, len(reply.Frames))
	for _, w := range reply.Frames {
		f := screen.Frame{Cols: w.Cols, Rows: w.Rows}
		for _, line := range w.Lines {
			var l screen.Line
			for _, s := range line {
				sp := screen.Span{Text: s.Text}
				for _, a := range s.Attrs {
					bit, ok := attrNames[a]
					if !ok {
						return nil, fmt.Errorf("attribute %q is not allowed", a)
					}
					sp.Attr |= bit
				}
				var err error
				if sp.FG, err = s.FG.color(); err != nil {
					return nil, err
				}
				if sp.BG, err = s.BG.color(); err != nil {
					return nil, err
				}
				l = append(l, sp)
			}
			f.Lines = append(f.Lines, l)
		}
		if err := f.Validate(); err != nil {
			return nil, fmt.Errorf("frame at %d ms refused: %w", w.MS, err)
		}
		frames = append(frames, Frame{At: time.Duration(w.MS) * time.Millisecond, Screen: f})
	}
	return frames, nil
}

// Render returns the frame as text lines joined by "\n", without a final
// newline. With plain set it is text only. Otherwise each styled span is
// wrapped in an SGR sequence built here from the allowlisted attributes and
// colors, and reset at the end. The frame is validated first.
func Render(f screen.Frame, plain bool) (string, error) {
	if err := f.Validate(); err != nil {
		return "", err
	}
	lines := make([]string, 0, len(f.Lines))
	for _, l := range f.Lines {
		if plain {
			lines = append(lines, l.Text())
			continue
		}
		spans := l
		for len(spans) > 0 {
			last := spans[len(spans)-1]
			if last.Attr != 0 || last.BG.Kind != screen.ColorDefault || strings.Trim(last.Text, " ") != "" {
				break
			}
			spans = spans[:len(spans)-1]
		}
		var b strings.Builder
		for _, s := range spans {
			if sgr := sgrOf(s); sgr != "" {
				b.WriteString("\x1b[0;" + sgr + "m" + s.Text + "\x1b[0m")
			} else {
				b.WriteString(s.Text)
			}
		}
		lines = append(lines, b.String())
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n"), nil
}

func sgrOf(s screen.Span) string {
	var p []string
	for _, a := range []struct {
		bit  screen.Attr
		code string
	}{{screen.Bold, "1"}, {screen.Faint, "2"}, {screen.Italic, "3"}, {screen.Underline, "4"}, {screen.Reverse, "7"}} {
		if s.Attr&a.bit != 0 {
			p = append(p, a.code)
		}
	}
	color := func(c screen.Color, base int) {
		switch c.Kind {
		case screen.Color16:
			if c.Index < 8 {
				p = append(p, fmt.Sprint(base+int(c.Index)))
			} else {
				p = append(p, fmt.Sprint(base+60+int(c.Index)-8))
			}
		case screen.Color256:
			p = append(p, fmt.Sprintf("%d;5;%d", base+8, c.Index))
		case screen.ColorRGB:
			p = append(p, fmt.Sprintf("%d;2;%d;%d;%d", base+8, c.R, c.G, c.B))
		}
	}
	color(s.FG, 30)
	color(s.BG, 40)
	return strings.Join(p, ";")
}

// Clock formats a duration as m:ss for the status line.
func Clock(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}
