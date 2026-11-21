package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/media"
)

func (w *Workspace) AddAttachment(ctx context.Context, reader io.Reader, filename, alt, origin, mime string) (domain.MediaRef, error) {
	return w.media.Import(ctx, reader, filename, alt, "workspace-owner:"+w.config.WorkspaceID, origin, mime)
}

// AddRecording stores a terminal recording privately. The whole file is read
// (at most cast.MaxFileBytes) and validated by the cast reader before anything
// is written. Its duration, size and hash come from the file. The caption must
// be one line. Recordings never pass through image decoding.
func (w *Workspace) AddRecording(ctx context.Context, reader io.Reader, caption string) (domain.MediaRef, error) {
	return w.media.ImportRecording(ctx, reader, caption, "workspace-owner:"+w.config.WorkspaceID)
}

// RunBounded runs fn in the shared media worker pool under its own deadline.
// See media.Service.Bounded for the abandonment rule.
func (w *Workspace) RunBounded(ctx context.Context, budget time.Duration, fn func(context.Context) error) error {
	return w.media.Bounded(ctx, budget, fn)
}

// RecordingBytes returns a verified recording's bytes. Call it from RunBounded.
func (w *Workspace) RecordingBytes(ctx context.Context, ref domain.MediaRef) ([]byte, error) {
	return w.media.RecordingBytes(ctx, ref)
}

// AttachmentIDs resolves only assets imported by this workspace. Client JSON
// cannot inject an arbitrary fetch URL, author, content hash or access scope.
func (w *Workspace) AttachmentIDs(ids []string) ([]domain.MediaRef, error) {
	if len(ids) > domain.MaxAttachments {
		return nil, errors.New("attach at most 10 images")
	}
	var refs []domain.MediaRef
	for _, id := range ids {
		ref, err := w.media.Ref(id)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return canonicalAttachments(refs)
}

// Attachment requires the exact article for archived media. An empty article
// is reserved for owner-only uploaded draft assets at the HTTP boundary.
func (w *Workspace) Attachment(articleID, assetID string) (domain.MediaRef, error) {
	if articleID == "" {
		return w.media.Ref(assetID)
	}
	article, ok := w.Article(articleID)
	if !ok {
		return domain.MediaRef{}, media.ErrUnavailable
	}
	for _, ref := range article.Attachments {
		if ref.AssetID == assetID {
			return ref, nil
		}
	}
	return domain.MediaRef{}, media.ErrUnavailable
}

func (w *Workspace) PhoneAttachment(ticket, articleID, assetID string) (domain.MediaRef, error) {
	state, err := w.PhoneState(ticket)
	if err != nil {
		return domain.MediaRef{}, err
	}
	articles := append([]domain.Article{state.Thread.Root}, state.Thread.Replies...)
	for _, a := range articles {
		if a.ID != articleID {
			continue
		}
		for _, ref := range a.Attachments {
			if ref.AssetID == assetID {
				return ref, nil
			}
		}
	}
	return domain.MediaRef{}, media.ErrUnavailable
}

func (w *Workspace) PreviewAttachment(ctx context.Context, ref domain.MediaRef, options media.Options) ([]byte, error) {
	return w.media.Preview(ctx, ref, options)
}

func (w *Workspace) OriginalAttachment(ctx context.Context, ref domain.MediaRef) ([]byte, error) {
	return w.media.Original(ctx, ref)
}

func attachmentExport(a domain.Article) string {
	var out strings.Builder
	if a.MediaWarning {
		out.WriteString("\nAttachment metadata was invalid; the text above is intact.\n")
	}
	for _, ref := range a.Attachments {
		// Captions and integrity remain useful without exposing a locator or
		// causing a Markdown viewer to automatically fetch private content.
		if ref.IsRecording() {
			note := "terminal recording kept in the workspace"
			if ref.Unavailable {
				note = "Terminal recording no longer available"
			}
			fmt.Fprintf(&out, "\nRecording: %s\n\n- Duration: %s\n- SHA-256: `%s`\n- %s\n", ref.AltText, formatDuration(ref.DurationMS), ref.Hash, note)
			continue
		}
		fmt.Fprintf(&out, "\nAttachment: %s — %s\n\n- Type: %s; %d bytes; %d × %d pixels\n- SHA-256: `%s`\n- Scope: %s. Open the original from the authorized workspace.\n", ref.Filename, ref.AltText, ref.MIMEType, ref.Bytes, ref.Width, ref.Height, ref.Hash, ref.Scope)
	}
	return out.String()
}

func formatDuration(ms int) string {
	seconds := ms / 1000
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}
