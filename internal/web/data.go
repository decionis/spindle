package web

import (
	"net/http"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/workspace"
)

// dataRoutes cover what this workspace keeps locally (D14): removing a
// decision from the workspace, undoing that, and the source retention setting.
// Device sessions cannot reach them; the guard allows devices only their
// handoff paths.
func dataRoutes(mux *http.ServeMux, w *workspace.Workspace) {
	mux.HandleFunc("POST /api/decisions/forget", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		result, err := w.Forget(r.Context(), in.ID)
		if err != nil && result.ID != "" {
			// Removed from view, but some files could not be deleted.
			reply(rw, http.StatusOK, struct {
				workspace.ForgetResult
				Warning string `json:"warning"`
			}{result, err.Error()})
			return
		}
		finish(rw, result, err)
	})
	mux.HandleFunc("POST /api/decisions/restore", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		finish(rw, map[string]bool{"restored": true}, w.Restore(in.ID))
	})
	mux.HandleFunc("GET /api/decisions/hidden", func(rw http.ResponseWriter, r *http.Request) {
		hidden := w.HiddenDecisions()
		if hidden == nil {
			hidden = []domain.Article{}
		}
		reply(rw, http.StatusOK, map[string]any{"decisions": hidden})
	})
	mux.HandleFunc("GET /api/settings/retention", func(rw http.ResponseWriter, r *http.Request) {
		value, err := w.Retention(r.Context())
		finish(rw, value, err)
	})
	mux.HandleFunc("POST /api/settings/retention", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Days int `json:"source_retention_days"`
		}
		if !decode(rw, r, &in) {
			return
		}
		value, err := w.SetSourceRetention(r.Context(), in.Days)
		finish(rw, value, err)
	})
}
