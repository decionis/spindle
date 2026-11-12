package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

//go:embed static/*
var files embed.FS

func Handler(w *workspace.Workspace) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", func(rw http.ResponseWriter, r *http.Request) { reply(rw, 200, w.Snapshot()) })
	mux.HandleFunc("GET /api/health", func(rw http.ResponseWriter, r *http.Request) {
		reply(rw, 200, map[string]string{"status": "ok", "name": "Spindle"})
	})
	mux.HandleFunc("GET /api/handoff", func(rw http.ResponseWriter, r *http.Request) {
		state, err := w.PhoneState(r.URL.Query().Get("ticket"))
		if err != nil {
			reply(rw, http.StatusGone, map[string]string{"error": err.Error()})
			return
		}
		reply(rw, http.StatusOK, state)
	})
	mux.HandleFunc("POST /api/messages", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Text      string `json:"text"`
			RequestID string `json:"request_id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		value, err := w.Send(ctx, in.Text, in.RequestID)
		finish(rw, value, err)
	})
	mux.HandleFunc("POST /api/resurrect", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			OperationID string   `json:"operation_id"`
			MessageIDs  []string `json:"message_ids"`
			Title       string   `json:"title"`
			Summary     string   `json:"summary"`
		}
		if !decode(rw, r, &in) {
			return
		}
		if in.OperationID == "" {
			reply(rw, 400, map[string]string{"error": "operation_id is required"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		value, err := w.Resurrect(ctx, in.OperationID, in.MessageIDs, in.Title, in.Summary)
		finish(rw, value, err)
	})
	mux.HandleFunc("POST /api/replies", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ThreadID  string `json:"thread_id"`
			Text      string `json:"text"`
			RequestID string `json:"request_id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		value, err := w.Reply(ctx, in.ThreadID, in.Text, in.RequestID)
		finish(rw, value, err)
	})
	mux.HandleFunc("POST /api/operations/retry", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			OperationID string `json:"operation_id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		value, err := w.RetryOperation(ctx, in.OperationID)
		finish(rw, value, err)
	})
	mux.HandleFunc("POST /api/handoff", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ThreadID string `json:"thread_id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		value, err := w.Handoff(in.ThreadID)
		finish(rw, value, err)
	})
	mux.HandleFunc("POST /api/handoff/reply", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			TicketID  string `json:"ticket_id"`
			Text      string `json:"text"`
			RequestID string `json:"request_id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		value, err := w.PhoneReply(ctx, in.TicketID, in.Text, in.RequestID)
		finish(rw, value, err)
	})
	mux.HandleFunc("POST /api/handoff/revoke", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			TicketID string `json:"ticket_id"`
		}
		if !decode(rw, r, &in) {
			return
		}
		finish(rw, map[string]bool{"revoked": true}, w.Revoke(in.TicketID))
	})
	mux.HandleFunc("POST /api/refresh", func(rw http.ResponseWriter, r *http.Request) {
		finish(rw, map[string]bool{"refreshed": true}, w.Refresh(r.Context()))
	})
	mux.HandleFunc("GET /api/article", func(rw http.ResponseWriter, r *http.Request) {
		a, ok := w.Article(r.URL.Query().Get("id"))
		if !ok {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = rw.Write(wire.EncodeArticle(a))
	})
	mux.HandleFunc("GET /api/export", func(rw http.ResponseWriter, r *http.Request) {
		body, err := w.Export(r.URL.Query().Get("id"))
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		rw.Header().Set("Content-Disposition", "attachment; filename=spindle-decision.md")
		_, _ = io.WriteString(rw, body)
	})
	mux.HandleFunc("GET /api/events", func(rw http.ResponseWriter, r *http.Request) {
		flusher, ok := rw.(http.Flusher)
		if !ok {
			http.Error(rw, "streaming unavailable", 500)
			return
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		ch, unsubscribe := w.Subscribe()
		defer unsubscribe()
		_, _ = fmt.Fprint(rw, "event: changed\ndata: {}\n\n")
		flusher.Flush()
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ch:
				_, _ = fmt.Fprint(rw, "event: changed\ndata: {}\n\n")
				flusher.Flush()
			case <-ticker.C:
				_, _ = fmt.Fprint(rw, ": keepalive\n\n")
				flusher.Flush()
			}
		}
	})
	static, _ := fs.Sub(files, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	for route, file := range map[string]string{"/": "index.html", "/app": "app.html", "/phone": "phone.html"} {
		mux.HandleFunc("GET "+route, func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path != route {
				http.NotFound(rw, r)
				return
			}
			data, _ := files.ReadFile("static/" + file)
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = rw.Write(data)
		})
	}
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		rw.Header().Set("Referrer-Policy", "no-referrer")
		rw.Header().Set("Cache-Control", "no-store")
		rw.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		rw.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'self'; frame-ancestors 'self'")
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			http.Error(rw, "Spindle's local demo only accepts loopback hosts", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host || u.Scheme != "http" {
				http.Error(rw, "cross-origin requests are not allowed", 403)
				return
			}
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-Spindle-Client") != "1" {
			reply(rw, 403, map[string]string{"error": "missing same-origin client header"})
			return
		}
		mux.ServeHTTP(rw, r)
	})
}

func decode(rw http.ResponseWriter, r *http.Request, value any) bool {
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		reply(rw, 415, map[string]string{"error": "send application/json"})
		return false
	}
	r.Body = http.MaxBytesReader(rw, r.Body, 32*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		reply(rw, 400, map[string]string{"error": "invalid request: " + err.Error()})
		return false
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(rw, 400, map[string]string{"error": "send one JSON object"})
		return false
	}
	return true
}
func finish(rw http.ResponseWriter, value any, err error) {
	if err == nil {
		reply(rw, 200, value)
		return
	}
	var queued *workspace.QueuedError
	if errors.As(err, &queued) {
		article, _ := value.(domain.Article)
		reply(rw, http.StatusAccepted, struct {
			domain.Article
			State       string `json:"state"`
			OperationID string `json:"operation_id"`
		}{article, "queued", queued.OperationID})
		return
	}
	status := 400
	if errors.Is(err, workspace.ErrUnavailable) {
		status = 503
	}
	if errors.Is(err, workspace.ErrConflict) {
		status = 409
	}
	reply(rw, status, map[string]string{"error": err.Error()})
}
func reply(rw http.ResponseWriter, status int, value any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(value)
}
