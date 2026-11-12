package workspace

import (
	"errors"
	"spindle.local/spindle/internal/domain"
	"strings"
)

type ThreadPage struct {
	Threads []domain.Thread `json:"threads"`
	Total   int             `json:"total"`
	Next    string          `json:"next,omitempty"`
	More    bool            `json:"more"`
}

// ArchivePage uses a Message-ID cursor so new decisions inserted ahead of a
// page do not duplicate previously read rows. A new search starts a new cursor.
func (w *Workspace) ArchivePage(query, after string, limit int) (ThreadPage, error) {
	result := ThreadPage{Threads: []domain.Thread{}}
	if limit < 1 || limit > 256 || len(query) > 512 {
		return result, errors.New("invalid archive page limit or query")
	}
	threads := w.Snapshot().Threads
	query = strings.ToLower(strings.TrimSpace(query))
	matches := []domain.Thread{}
	for _, thread := range threads {
		var text strings.Builder
		text.WriteString(thread.Root.Subject + " " + thread.Root.Body)
		for _, reply := range thread.Replies {
			text.WriteString(" " + reply.Body)
		}
		if strings.Contains(strings.ToLower(text.String()), query) {
			matches = append(matches, thread)
		}
	}
	result.Total = len(matches)
	start := 0
	if after != "" {
		found := false
		for i, thread := range matches {
			if thread.Root.ID == after {
				start = i + 1
				found = true
				break
			}
		}
		if !found {
			return result, errors.New("archive cursor is no longer in this search; restart from the first page")
		}
	}
	end := min(len(matches), start+limit)
	result.Threads = matches[start:end]
	result.More = end < len(matches)
	if result.More && len(result.Threads) > 0 {
		result.Next = result.Threads[len(result.Threads)-1].Root.ID
	}
	return result, nil
}
