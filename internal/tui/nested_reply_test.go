package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/workspace"
)

const (
	nestRoot = "<root@spindle.local>"
	nestOne  = "<one@spindle.local>"
	nestTwo  = "<two@spindle.local>"
)

func nestedModel(width, height int) model {
	at := time.Unix(1700000000, 0)
	m := baseModel()
	m.width, m.height, m.pane = width, height, 1
	m.state = workspace.Snapshot{Threads: []domain.Thread{{
		Root: domain.Article{ID: nestRoot, Subject: "Cache policy", Body: "Keep thirty days.", Time: at},
		Replies: []domain.Article{
			{ID: nestOne, Author: "dev", Origin: "terminal", Body: "First reply words are long enough to clip in an editor heading line", References: []string{nestRoot}, Parent: nestRoot, Time: at},
			{ID: nestTwo, Author: "mira", Origin: "terminal", Body: "Agreed with dev.", References: []string{nestRoot, nestOne}, Parent: nestOne, Time: at.Add(time.Minute)},
		},
	}}}
	return m
}

func TestAnswerAReplyFromTheThread(t *testing.T) {
	for _, size := range visualSizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
				var received map[string]any
				server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
					received = nil
					json.NewDecoder(r.Body).Decode(&received)
					rw.Header().Set("Content-Type", "application/json")
					rw.Write([]byte(`{}`))
				}))
				defer server.Close()
				m := nestedModel(size[0], size[1])
				m.url = server.URL
				m = press(m, "]") // dev's reply
				if !strings.Contains(strip(m.View().Content), "> dev / terminal") {
					t.Fatalf("the marked reply is not shown:\n%s", strip(m.View().Content))
				}
				m = press(m, "a")
				view := strip(m.View().Content)
				if !strings.Contains(view, "Reply to dev: First reply words") {
					t.Fatalf("the editor does not name what it answers:\n%s", view)
				}
				m = press(m, "Yes, and keep the key.")
				m, cmd := key(m, tea.KeyEnter, "")
				if cmd == nil {
					t.Fatal("no request")
				}
				m.Update(cmd())
				if received["thread_id"] != nestRoot || received["parent"] != nestOne {
					t.Fatalf("request = %v; want thread_id root and parent dev's reply", received)
				}
			})
		})
	}
}

func TestReplyOnTheDecisionStillAnswersTheRoot(t *testing.T) {
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&received)
		rw.Header().Set("Content-Type", "application/json")
		rw.Write([]byte(`{}`))
	}))
	defer server.Close()
	m := nestedModel(120, 36)
	m.url = server.URL
	m = press(m, "]")
	m = press(m, "[") // back to the decision itself
	m = press(m, "a")
	if !strings.Contains(m.View().Content, "To: Cache policy") {
		t.Fatal("the editor must name the decision")
	}
	m = press(m, "Plain.")
	m, cmd := key(m, tea.KeyEnter, "")
	m.Update(cmd())
	if _, has := received["parent"]; has || received["thread_id"] != nestRoot {
		t.Fatalf("request = %v; want the root and no parent", received)
	}
}

func TestReplyToReplyShowsWhoItAnswers(t *testing.T) {
	for _, size := range visualSizes {
		visualModes(t, func(t *testing.T, colour bool, strip func(string) string) {
			m := nestedModel(size[0], size[1])
			m = press(press(m, "]"), "]") // scroll to the last reply
			view := strip(m.View().Content)
			if !strings.Contains(view, "↳ to dev") {
				t.Fatalf("%v: no cue on the reply that answers dev:\n%s", size, view)
			}
			if strings.Count(view, "to dev") != 1 {
				t.Fatalf("%v: only the nested reply carries a cue", size)
			}
			t.Setenv("SPINDLE_ASCII", "1")
			view = strip(m.View().Content)
			if !strings.Contains(view, "> to dev") || strings.Contains(view, "↳") {
				t.Fatalf("%v: ASCII cue missing or not ASCII:\n%s", size, view)
			}
		})
	}
}

func TestReplyCursorStaysInsideTheThreadAndDraftsAreSeparate(t *testing.T) {
	m := nestedModel(120, 36)
	m = press(m, "[")
	if m.replyPick != "" {
		t.Fatal("[ before the first reply stays on the decision")
	}
	m = press(m, "]")
	m = press(m, "]")
	m = press(m, "]")
	if m.replyPick != nestTwo {
		t.Fatalf("] past the last reply must stay on it, got %q", m.replyPick)
	}
	m = press(m, "a")
	m = press(m, "to mira")
	m, _ = key(m, tea.KeyEscape, "")
	m = press(m, "[")
	m = press(m, "[")
	m = press(m, "a")
	m = press(m, "to root")
	m, _ = key(m, tea.KeyEscape, "")
	if len(m.drafts) != 2 {
		t.Fatalf("drafts = %d; a reply to a reply and a reply to the decision keep separate drafts", len(m.drafts))
	}
}
