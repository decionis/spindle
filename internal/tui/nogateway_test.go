package tui

import (
	"errors"
	"strings"
	"testing"

	"spindle.local/spindle/internal/workspace"
)

func TestFirstRunWithoutGatewayNamesTheURLAndKeepsRetrying(t *testing.T) {
	m := model{url: "http://127.0.0.1:7999", selected: map[string]bool{}, width: 120, height: 36, liveFollow: true}
	next, cmd := m.Update(stateMsg{err: errors.New("connection refused")})
	m = next.(model)
	want := "No Spindle gateway at http://127.0.0.1:7999 yet. Start one with `spindle demo` in another terminal. Retrying."
	if got := m.statusNotice(); got != want {
		t.Fatalf("notice = %q", got)
	}
	if cmd == nil {
		t.Fatal("no retry scheduled")
	}
}

func TestOfflineTextStaysAfterConnectionOrWithCache(t *testing.T) {
	const offline = "Workspace offline. Reconnecting; cached messages and your draft are kept."
	// Connected once, then lost.
	m := model{url: "http://127.0.0.1:7999", selected: map[string]bool{}, width: 120, height: 36, liveFollow: true}
	next, _ := m.Update(stateMsg{state: workspace.Snapshot{WorkspaceID: "w"}})
	next, cmd := next.(model).Update(stateMsg{err: errors.New("gone")})
	if got := next.(model).statusNotice(); got != offline || cmd == nil {
		t.Fatalf("after connect: %q retry=%v", got, cmd != nil)
	}
	// Never connected, but a workspace is already loaded.
	c := baseModel()
	c.url = "http://127.0.0.1:7999"
	next, cmd = c.Update(stateMsg{err: errors.New("gone")})
	if got := next.(model).statusNotice(); got != offline || cmd == nil {
		t.Fatalf("with cache: %q retry=%v", got, cmd != nil)
	}
	if strings.Contains(next.(model).View().Content, "No Spindle gateway") {
		t.Fatal("cached view shows first-run hint")
	}
}
