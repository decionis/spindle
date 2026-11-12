package web

import (
	"net/http"
	"spindle.local/spindle/internal/telegram"
	"spindle.local/spindle/internal/workspace"
)

func telegramRoutes(mux *http.ServeMux, w *workspace.Workspace, b *telegram.Bridge) {
	mux.HandleFunc("GET /api/telegram/status", func(rw http.ResponseWriter, r *http.Request) {
		if b == nil {
			reply(rw, 200, map[string]bool{"enabled": false})
			return
		}
		reply(rw, 200, b.Status())
	})
	mux.HandleFunc("GET /api/telegram/preview", func(rw http.ResponseWriter, r *http.Request) {
		a, ok := w.Article(r.URL.Query().Get("id"))
		if !ok || len(a.References) != 0 {
			http.NotFound(rw, r)
			return
		}
		reply(rw, 200, map[string]string{"text": telegram.Preview(a)})
	})
	mux.HandleFunc("POST /api/telegram/{action}", func(rw http.ResponseWriter, r *http.Request) {
		if b == nil {
			reply(rw, 503, map[string]string{"error": "Telegram is not configured on this gateway"})
			return
		}
		var in struct {
			ID             string `json:"id"`
			ThreadID       string `json:"thread_id"`
			RequestID      string `json:"request_id"`
			AllowDuplicate bool   `json:"allow_duplicate"`
		}
		if !decode(rw, r, &in) {
			return
		}
		switch r.PathValue("action") {
		case "pair":
			link, expires, err := b.Pair(r.Context())
			finish(rw, map[string]any{"url": link, "expires": expires}, err)
		case "confirm":
			finish(rw, map[string]bool{"paired": true}, b.Confirm(r.Context(), in.ID))
		case "disconnect":
			finish(rw, map[string]bool{"disconnected": true}, b.Disconnect(r.Context()))
		case "send":
			h, err := w.Handoff(in.ThreadID)
			if err != nil {
				finish(rw, nil, err)
				return
			}
			d, err := b.Send(r.Context(), h.ID, in.RequestID)
			finish(rw, d, err)
		case "retry":
			d, err := b.Retry(r.Context(), in.ID, in.AllowDuplicate)
			finish(rw, d, err)
		default:
			http.NotFound(rw, r)
		}
	})
}
