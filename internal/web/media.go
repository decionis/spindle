package web

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/media"
	"spindle.local/spindle/internal/workspace"
)

func mediaRoutes(mux *http.ServeMux, w *workspace.Workspace, g *guard) {
	mux.HandleFunc("POST /api/media", func(rw http.ResponseWriter, r *http.Request) {
		// A streaming body has both a byte ceiling and a read deadline. Do not
		// leave the two image workers occupied by a stalled upload indefinitely.
		controller := http.NewResponseController(rw)
		_ = controller.SetReadDeadline(time.Now().Add(2 * time.Second))
		// Keep the deadline after the handler returns. On an early error, such
		// as all image workers being busy, net/http drains the unread body
		// before it sends the reply. Clearing the deadline here let a stalled
		// upload hold that reply and its connection open with no limit. The
		// server sets a fresh deadline for the next request on the connection.
		r.Body = http.MaxBytesReader(rw, r.Body, domain.MaxMediaBytes)
		ref, err := w.AddAttachment(r.Context(), r.Body, r.URL.Query().Get("filename"), r.URL.Query().Get("alt"), g.config.PublicURL, r.Header.Get("Content-Type"))
		if err != nil {
			mediaError(rw, err)
			return
		}
		reply(rw, http.StatusCreated, ref)
	})
	serve := func(phone, original bool) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) {
			var ref domain.MediaRef
			var err error
			if phone {
				ticket := r.URL.Query().Get("ticket")
				if !g.ticket(r, ticket) {
					reply(rw, 403, map[string]string{"error": "this session cannot access that handoff"})
					return
				}
				ref, err = w.PhoneAttachment(ticket, r.URL.Query().Get("article"), r.URL.Query().Get("asset"))
			} else {
				ref, err = w.Attachment(r.URL.Query().Get("article"), r.URL.Query().Get("asset"))
			}
			if err != nil {
				mediaError(rw, err)
				return
			}
			stillAllowed := func() bool {
				if !phone {
					return true
				}
				ticket := r.URL.Query().Get("ticket")
				if !g.ticket(r, ticket) {
					reply(rw, 403, map[string]string{"error": "this handoff is no longer available"})
					return false
				}
				current, scopeErr := w.PhoneAttachment(ticket, r.URL.Query().Get("article"), r.URL.Query().Get("asset"))
				if scopeErr != nil || current != ref {
					reply(rw, 410, map[string]string{"error": "this attachment is no longer shared"})
					return false
				}
				return true
			}
			var data []byte
			if original {
				data, err = w.OriginalAttachment(r.Context(), ref)
				if err == nil {
					rw.Header().Set("Content-Type", ref.MIMEType)
					rw.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": ref.Filename}))
				}
			} else {
				mode := r.URL.Query().Get("mode")
				if mode == "" {
					mode = "png"
				}
				width, height := 960, 640
				if mode != "png" {
					width, height = 80, 24
				}
				if raw := r.URL.Query().Get("width"); raw != "" {
					width, err = strconv.Atoi(raw)
				}
				if err == nil {
					if raw := r.URL.Query().Get("height"); raw != "" {
						height, err = strconv.Atoi(raw)
					}
				}
				if err != nil {
					reply(rw, 400, map[string]string{"error": "invalid preview bounds"})
					return
				}
				data, err = w.PreviewAttachment(r.Context(), ref, media.Options{Width: width, Height: height, Mode: mode})
				if err == nil && mode != "png" {
					if !stillAllowed() {
						return
					}
					reply(rw, 200, map[string]string{"text": string(data), "mode": mode})
					return
				}
				rw.Header().Set("Content-Type", "image/png")
			}
			if err != nil {
				mediaError(rw, err)
				return
			}
			if !stillAllowed() {
				return
			}
			rw.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = rw.Write(data)
		}
	}
	mux.HandleFunc("GET /api/media/preview", serve(false, false))
	mux.HandleFunc("GET /api/media/original", serve(false, true))
	mux.HandleFunc("GET /api/handoff/media/preview", serve(true, false))
	mux.HandleFunc("GET /api/handoff/media/original", serve(true, true))
}

func mediaError(rw http.ResponseWriter, err error) {
	status, message := 400, err.Error()
	if errors.Is(err, media.ErrBusy) {
		status = 429
	}
	if errors.Is(err, media.ErrUnavailable) {
		status = 404
	}
	if errors.Is(err, context.DeadlineExceeded) {
		status, message = 504, "Image preview timed out. The decision text is still available; try a smaller image."
	}
	if errors.Is(err, context.Canceled) {
		status, message = 408, "Image request cancelled."
	}
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		status, message = 413, "Image exceeds 10 MiB."
	}
	reply(rw, status, map[string]string{"error": message})
}
