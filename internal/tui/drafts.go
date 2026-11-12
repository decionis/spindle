package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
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
	path := m.draftPath
	if path == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(m.url + "\x00" + m.state.WorkspaceID))
		path = filepath.Join(dir, "spindle", "terminal-drafts", hex.EncodeToString(sum[:16])+".json")
	}
	if info, err := os.Stat(path); err == nil && (!info.Mode().IsRegular() || info.Size() > 1<<20) {
		return errors.New("terminal draft file is invalid or too large")
	}
	var saved draftFile
	if err := domain.LoadJSON(path, &saved); err != nil {
		return err
	}
	if saved.Workspace != "" && (saved.Workspace != m.state.WorkspaceID || saved.Origin != m.url) {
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
	if len(m.drafts) > 0 {
		m.notice = "Drafts restored from this device. Open the same composer to continue."
	}
	return nil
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
