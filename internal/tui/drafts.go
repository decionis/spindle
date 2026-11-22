package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"spindle.local/spindle/internal/domain"
)

type diskDraft struct {
	SourceEvents bool              `json:"source_events,omitempty"`
	Attachments  []domain.MediaRef `json:"attachments,omitempty"`
	Mode         string            `json:"mode"`
	Buffer       string            `json:"buffer"`
	Title        string            `json:"title"`
	RequestID    string            `json:"request_id"`
	Target       string            `json:"target"`
	Sources      []string          `json:"sources"`
	Frozen       bool              `json:"frozen"`
	Summary      string            `json:"summary,omitempty"`
	Context      []domain.Message  `json:"context,omitempty"`
}
type draftFile struct {
	Workspace string               `json:"workspace"`
	Origin    string               `json:"origin"`
	Drafts    map[string]diskDraft `json:"drafts"`
}
type draftWriter struct {
	mu       sync.Mutex
	path     string
	revision uint64
}
type draftSaved struct {
	revision uint64
	err      error
}

func (d *draftWriter) save(revision uint64, value draftFile) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if revision < d.revision {
		return nil
	}
	if err := domain.SaveJSON(d.path, value); err != nil {
		return err
	}
	d.revision = revision
	return nil
}
func (m *model) loadDraftFile() (err error) {
	defer func() { m.draftLoadErr = err }()
	if m.draftWriter != nil || m.state.WorkspaceID == "" {
		return nil
	}
	path, moveFrom := m.draftPath, ""
	if path == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		// One file per gateway and workspace, whichever command opened the
		// TUI. Older releases keyed the file on the raw URL, and
		// `spindle demo --tui` kept it in the data folder; move those once.
		path = draftFileIn(dir, canonicalOrigin(m.url), m.state.WorkspaceID)
		if !fileExists(path) {
			for _, old := range []string{draftFileIn(dir, m.url, m.state.WorkspaceID), m.legacyDraftPath} {
				if old != "" && old != path && fileExists(old) {
					moveFrom = old
					break
				}
			}
		}
	}
	source := path
	if moveFrom != "" {
		source = moveFrom
	}
	if info, err := os.Stat(source); err == nil && (!info.Mode().IsRegular() || info.Size() > 1<<20) {
		return errors.New("terminal draft file is invalid or too large")
	}
	var saved draftFile
	if err := domain.LoadJSON(source, &saved); err != nil {
		return err
	}
	// The demo data-folder file sits inside this gateway's own data, so only
	// its workspace must match: a demo on --addr 127.0.0.1:0 changes port.
	sameGateway := canonicalOrigin(saved.Origin) == canonicalOrigin(m.url) || (source == m.legacyDraftPath && source != "")
	if saved.Workspace != "" && (saved.Workspace != m.state.WorkspaceID || !sameGateway) {
		return errors.New("terminal draft file belongs to another workspace or gateway")
	}
	m.draftWriter = &draftWriter{path: path}
	if m.drafts == nil {
		m.drafts = map[string]inputDraft{}
	}
	for key, d := range saved.Drafts {
		if _, exists := m.drafts[key]; exists {
			continue
		}
		if len(d.Buffer) > 4000 || len(d.Title) > 4000 || len(d.Summary) > 4000 || len(d.Sources) > 12 || len(d.Context) > 12 || len(d.Attachments) > domain.MaxAttachments || !domain.ValidRequestID(d.RequestID) {
			continue
		}
		for i := range d.Context {
			d.Context[i].Author = domain.Clean(d.Context[i].Author)
			d.Context[i].Text = domain.Clean(d.Context[i].Text)
		}
		m.drafts[key] = inputDraft{sourceEvents: d.SourceEvents, attachments: append([]domain.MediaRef(nil), d.Attachments...), mode: d.Mode, buffer: domain.Clean(d.Buffer), title: domain.Clean(d.Title), requestID: d.RequestID, target: d.Target, sources: d.Sources, frozen: d.Frozen, summary: domain.Clean(d.Summary), context: append([]domain.Message(nil), d.Context...)}
	}
	if moveFrom != "" {
		// Keep the old file if the move cannot be written; nothing is lost.
		if err := m.draftWriter.save(0, m.diskDrafts()); err == nil {
			_ = os.Remove(moveFrom)
		}
	}
	if len(m.drafts) > 0 {
		m.flash("Drafts restored from this device. Open the same composer to continue.")
	}
	return nil
}

func draftFileIn(cache, origin, workspaceID string) string {
	sum := sha256.Sum256([]byte(origin + "\x00" + workspaceID))
	return filepath.Join(cache, "spindle", "terminal-drafts", hex.EncodeToString(sum[:16])+".json")
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// canonicalOrigin names a gateway independently of how its URL was typed:
// lower-case scheme and host, an explicit port, and one name for loopback
// (localhost, 127.0.0.1, ::1). Different ports stay different gateways.
func canonicalOrigin(raw string) string {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || u.Host == "" {
		return raw
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		host = "loopback"
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}
func (m model) diskDrafts() draftFile {
	result := draftFile{Workspace: m.state.WorkspaceID, Origin: m.url, Drafts: map[string]diskDraft{}}
	for key, d := range m.drafts {
		result.Drafts[key] = diskDraft{SourceEvents: d.sourceEvents, Attachments: append([]domain.MediaRef(nil), d.attachments...), Mode: d.mode, Buffer: d.buffer, Title: d.title, RequestID: d.requestID, Target: d.target, Sources: append([]string(nil), d.sources...), Frozen: d.frozen, Summary: d.summary, Context: append([]domain.Message(nil), d.context...)}
	}
	return result
}

// Persist on a background command. The writer serializes revisions so a slow
// older write cannot overwrite a newer draft. Submission waits for persistence.
func (m *model) persistDraftCommand(command tea.Cmd) tea.Cmd {
	if m.draftWriter == nil {
		if m.busy && command != nil && m.draftLoadErr != nil {
			return func() tea.Msg {
				return actionMsg{err: errors.New("draft storage is unavailable; request was not sent"), ambiguous: m.frozen}
			}
		}
		return command
	}
	m.keepDraft()
	m.draftRevision++
	revision, writer, value := m.draftRevision, m.draftWriter, m.diskDrafts()
	save := func() tea.Msg { err := writer.save(revision, value); return draftSaved{revision, err} }
	if m.busy && command != nil {
		return func() tea.Msg {
			if err := writer.save(revision, value); err != nil {
				return actionMsg{err: errors.New("cannot persist the draft; request was not sent"), ambiguous: m.frozen}
			}
			return command()
		}
	}
	if command != nil {
		return tea.Batch(command, save)
	}
	return save
}
