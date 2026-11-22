//go:build unix

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// The whole path in one process: `spindle share -- printf share-hello` under a
// real PTY against the real gateway handler. A viewer redeems the printed link
// before the command starts, reads frames until one shows the output, and is
// told when the share ends.
func TestShareEndToEnd(t *testing.T) {
	base := startGateway(t)
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skip("no PTY available:", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: 100, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := ptmx.Read(buf); err != nil {
				return
			}
		}
	}()
	term := fdTerminal(tty)
	if term == nil {
		t.Fatal("the PTY slave is not seen as a terminal")
	}
	stderr := &safeBuffer{}

	type result struct {
		sawText bool
		ended   string
		err     error
	}
	viewer := make(chan result, 1)
	connected := make(chan struct{})
	env := stdio{In: tty, Out: tty, Err: stderr, InTerm: term, OutTerm: term, ErrIsTerminal: true, TempDir: t.TempDir()}
	env.Ready = func() {
		m := regexp.MustCompile(`(http://\S+)/watch#code=(\S+)`).FindStringSubmatch(stderr.String())
		if m == nil {
			viewer <- result{err: errString("no viewing link on stderr: " + stderr.String())}
			close(connected)
			return
		}
		jar, _ := cookiejar.New(nil)
		hc := &http.Client{Jar: jar}
		body, _ := json.Marshal(map[string]string{"code": m[2]})
		req, _ := http.NewRequest("POST", m[1]+"/api/share-session", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Spindle-Client", "1")
		resp, err := hc.Do(req)
		if err != nil || resp.StatusCode != 200 {
			viewer <- result{err: errString("redeem failed")}
			close(connected)
			return
		}
		var sess struct {
			ShareID string `json:"share_id"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&sess)
		resp.Body.Close()
		watch, err := hc.Get(m[1] + "/api/shares/" + sess.ShareID + "/watch")
		if err != nil || watch.StatusCode != 200 {
			viewer <- result{err: errString("watch failed")}
			close(connected)
			return
		}
		go func() {
			defer watch.Body.Close()
			var r result
			sc := bufio.NewScanner(watch.Body)
			sc.Buffer(make([]byte, 1<<20), 1<<20)
			first := true
			for sc.Scan() {
				line := sc.Text()
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				if first {
					first = false
					close(connected)
				}
				var ev struct {
					Frame json.RawMessage `json:"frame"`
					Ended *struct {
						Reason string `json:"reason"`
					} `json:"ended"`
				}
				if json.Unmarshal([]byte(line[6:]), &ev) != nil {
					continue
				}
				if ev.Frame != nil && strings.Contains(string(ev.Frame), "share-hello") {
					r.sawText = true
				}
				if ev.Ended != nil {
					r.ended = ev.Ended.Reason
					break
				}
			}
			viewer <- r
		}()
		select {
		case <-connected:
		case <-time.After(10 * time.Second):
		}
	}

	done := make(chan error, 1)
	go func() { done <- runShare(env, []string{"--url", base, "--", "printf", "share-hello"}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("share: %v\nstderr: %s", err, stderr.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("share did not finish\nstderr: %s", stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "Sharing stopped: the command exited.") {
		t.Fatalf("final line missing:\n%s", got)
	}
	select {
	case r := <-viewer:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if !r.sawText {
			t.Fatal("the viewer never saw a frame containing share-hello")
		}
		if r.ended != "The command exited." {
			t.Fatalf("the viewer's ended reason = %q, want %q", r.ended, "The command exited.")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the viewer's stream did not end")
	}
	if !strings.Contains(stderr.String(), "1 viewer was watching.") {
		t.Fatalf("viewer count missing from the final line:\n%s", stderr.String())
	}
}

type errString string

func (e errString) Error() string { return string(e) }
