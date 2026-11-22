package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"spindle.local/spindle/internal/client"
	"spindle.local/spindle/internal/termshare/play"
)

const (
	// loadTimeout bounds replaying a local file through the emulator.
	loadTimeout = 30 * time.Second
	// frameWindowMS is the most the gateway's frames route returns per request.
	frameWindowMS = 60_000
	// maxFrameRequests covers the 5-minute limit with room to spare.
	maxFrameRequests = 8
)

func runPlay(env stdio, args []string) error {
	f := flag.NewFlagSet("play", flag.ContinueOnError)
	f.SetOutput(env.Err)
	base := f.String("url", defaultGatewayURL, "workspace URL")
	text := f.Bool("text", false, "plain text only, no colors or attributes")
	speed := f.Int("speed", 1, "playback speed, 1 or 2")
	file := f.String("file", "", "play a local recording `FILE` without a gateway")
	f.Usage = func() {
		fmt.Fprint(env.Err, "Usage: spindle play [--url URL] [--text] [--speed 1|2] (ID | --file FILE)\n\nKeys: Space play/pause, Left/Right seek 5 s, 1 and 2 set the speed, q or Esc quit.\nWhen stdout is not a terminal, prints the final screen as plain text.\n\n")
		f.PrintDefaults()
	}
	// Accept flags before and after the ID.
	var ids []string
	for {
		if err := parseFlags(f, args); err != nil {
			return err
		}
		if f.NArg() == 0 {
			break
		}
		ids = append(ids, f.Arg(0))
		args = f.Args()[1:]
	}
	if *speed != 1 && *speed != 2 {
		return errors.New("--speed must be 1 or 2")
	}
	switch {
	case len(ids) > 1:
		return errors.New("play takes one recording ID")
	case len(ids) == 1 && *file != "":
		return errors.New("give either a recording ID or --file, not both")
	case len(ids) == 0 && *file == "":
		return errors.New("play needs a recording ID or --file FILE")
	}

	ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
	defer cancel()
	var rec *play.Recording
	var err error
	if *file != "" {
		rec, err = loadFile(ctx, *file)
	} else {
		rec, err = fetchRecording(ctx, *base, ids[0])
	}
	if err != nil {
		return err
	}

	plain := *text || os.Getenv("NO_COLOR") != ""
	if env.OutTerm == nil || env.InTerm == nil {
		// Pipes and tests: the final screen as plain text.
		s, err := play.Render(rec.At(rec.Duration), true)
		if err != nil {
			return err
		}
		if s != "" {
			fmt.Fprintln(env.Out, s)
		}
		return nil
	}
	return interact(env, rec, *speed, plain)
}

func loadFile(ctx context.Context, path string) (*play.Recording, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return play.FromFile(ctx, f)
}

// fetchRecording gets the rendered frames of a stored recording. The gateway
// replays it in its isolated emulator; only frames come back (S8).
func fetchRecording(ctx context.Context, base, id string) (*play.Recording, error) {
	httpClient, err := client.New(base)
	if err != nil {
		return nil, err
	}
	var frames []play.Frame
	for from, n := 0, 0; n < maxFrameRequests; n++ {
		to := from + frameWindowMS
		target := fmt.Sprintf("%s/api/recordings/frames?asset=%s&from=%d&to=%d", strings.TrimRight(base, "/"), url.QueryEscape(id), from, to)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, explainUnreachable(base, err)
		}
		got, err := readFrames(resp, id)
		if err != nil {
			return nil, err
		}
		for _, fr := range got {
			if len(frames) == 0 || fr.At > frames[len(frames)-1].At {
				frames = append(frames, fr)
			}
		}
		if len(got) == 0 || got[len(got)-1].At < time.Duration(to)*time.Millisecond {
			break // this window reached the end of the recording
		}
		from = to
	}
	return play.FromFrames(frames)
}

func readFrames(resp *http.Response, id string) ([]play.Frame, error) {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&e)
		switch {
		case resp.StatusCode == http.StatusNotFound:
			return nil, fmt.Errorf("no recording %q in this workspace", id)
		case e.Error != "":
			return nil, errors.New(e.Error)
		}
		return nil, fmt.Errorf("the gateway returned %s", resp.Status)
	}
	return play.DecodeFrames(resp.Body)
}

// interact runs the player on a terminal in raw mode.
func interact(env stdio, rec *play.Recording, speed int, plain bool) (err error) {
	restore, err := env.InTerm.MakeRaw()
	if err != nil {
		return fmt.Errorf("could not put the terminal in raw mode: %w", err)
	}
	var once sync.Once
	undo := func() { once.Do(func() { _ = restore() }) }
	defer undo()

	done := make(chan struct{})
	defer close(done)
	keys := make(chan []byte)
	go func() {
		defer close(keys)
		buf := make([]byte, 64)
		for {
			n, rerr := env.In.Read(buf)
			if n > 0 {
				select {
				case keys <- append([]byte(nil), buf[:n]...):
				case <-done:
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	st := play.NewState(rec.Duration, speed)
	drawn, lastStatus := -1, ""
	draw := func() error {
		idx := rec.Index(st.Pos)
		status := statusLine(st, plain)
		if idx == drawn && status == lastStatus {
			return nil
		}
		body, err := play.Render(rec.At(st.Pos), plain)
		if err != nil {
			return err
		}
		lines := strings.Split(body, "\n")
		if _, rows, serr := env.InTerm.Size(); serr == nil && rows > 3 && len(lines) > rows-3 {
			lines = lines[:rows-3]
		}
		drawn, lastStatus = idx, status
		// The clear and cursor-home sequences are this program's own. Everything
		// else is frame text and the allowlisted attributes from Render.
		_, werr := fmt.Fprint(env.Out, "\x1b[H\x1b[2J"+strings.Join(lines, "\r\n")+"\r\n\r\n"+status)
		return werr
	}

	interval := env.Tick
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	last := time.Now()
	if err := draw(); err != nil {
		return err
	}
	for !st.Quit {
		select {
		case b, ok := <-keys:
			if !ok {
				st.Quit = true // no more keyboard
				break
			}
			for _, k := range play.ParseKeys(b) {
				st.Press(k)
			}
		case now := <-tick.C:
			st.Advance(now.Sub(last))
			last = now
		}
		if err := draw(); err != nil {
			return err
		}
	}
	undo()
	fmt.Fprint(env.Out, "\r\n")
	return nil
}

func statusLine(st play.State, plain bool) string {
	mode := "Playing"
	if !st.Playing {
		mode = "Paused "
		if st.Pos >= st.Duration {
			mode = "Ended  "
		}
	}
	return fmt.Sprintf("%s %s / %s  %dx   Space play/pause, Left/Right seek 5 s, 1/2 speed, q quit",
		mode, play.Clock(st.Pos), play.Clock(st.Duration), st.Speed)
}
