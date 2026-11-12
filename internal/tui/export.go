package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
)

func (m model) exportThread(id string) tea.Cmd {
	return func() tea.Msg {
		fail := func(err error) tea.Msg {
			return actionMsg{mode: "export", err: fmt.Errorf("Export failed: %w. Enter retries; Esc returns to the thread.", err)}
		}
		response, err := m.client.Get(m.url + "/api/export?id=" + url.QueryEscape(id))
		if err != nil {
			return fail(err)
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			return fail(fmt.Errorf("workspace returned %s", response.Status))
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
		if err != nil {
			return fail(err)
		}
		if len(data) > 1<<20 {
			return fail(fmt.Errorf("this export exceeds the terminal's size limit"))
		}
		var directory string
		if m.draftWriter != nil {
			directory = filepath.Join(filepath.Dir(m.draftWriter.path), "exports")
		} else {
			cache, err := os.UserCacheDir()
			if err != nil {
				return fail(err)
			}
			directory = filepath.Join(cache, "spindle", "exports")
		}
		if err = os.MkdirAll(directory, 0700); err != nil {
			return fail(err)
		}
		file, err := os.CreateTemp(directory, ".spindle-export-*")
		if err != nil {
			return fail(err)
		}
		defer os.Remove(file.Name())
		if _, err = file.Write(data); err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil {
			return fail(err)
		}
		if closeErr != nil {
			return fail(closeErr)
		}
		sum := sha256.Sum256([]byte(id))
		path := filepath.Join(directory, "decision-"+hex.EncodeToString(sum[:8])+".md")
		if err = os.Rename(file.Name(), path); err != nil {
			return fail(err)
		}
		body, _ := json.Marshal(map[string]string{"path": path})
		return actionMsg{mode: "export", body: body}
	}
}
