package tui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"spindle.local/spindle/internal/domain"
)

type threadAttachment struct {
	article string
	ref     domain.MediaRef
}
type mediaPreviewMsg struct {
	generation uint64
	text       string
	err        error
	original   bool
}
type mediaUploadMsg struct {
	generation uint64
	ref        domain.MediaRef
	err        error
}

func (m *model) cancelMedia() {
	if m.mediaCancel != nil {
		m.mediaCancel()
		m.mediaCancel = nil
	}
	m.mediaGeneration++
	if m.mediaLoading || m.mediaText != "" {
		m.mediaError = "Preview cancelled. Enter loads it for the current view."
	}
	m.mediaLoading = false
	m.mediaText = ""
}

func (m model) threadAttachments() []threadAttachment {
	var result []threadAttachment
	thread := m.active()
	if thread == nil {
		return result
	}
	for _, a := range append([]domain.Article{thread.Root}, thread.Replies...) {
		for _, ref := range a.Attachments {
			result = append(result, threadAttachment{a.ID, ref})
		}
	}
	return result
}

func (m model) attachmentIDs() []string {
	ids := []string{}
	for _, ref := range m.attachments {
		ids = append(ids, ref.AssetID)
	}
	slices.Sort(ids)
	return ids
}

func (m *model) requestMedia(original bool) tea.Cmd {
	refs := m.threadAttachments()
	if len(refs) == 0 {
		m.mediaError = "No image is attached to this thread."
		return nil
	}
	m.mediaIndex = max(0, min(m.mediaIndex, len(refs)-1))
	item := refs[m.mediaIndex]
	m.cancelMedia()
	m.mediaSource = item.article + "\x00" + item.ref.AssetID + "\x00" + item.ref.Hash
	m.mediaError = ""
	m.mediaLoading = true
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	m.mediaCancel = cancel
	generation := m.mediaGeneration
	width, height := max(8, min(160, m.width-8)), max(1, min(100, m.panelHeight()-13))
	mode := "ascii"
	if os.Getenv("NO_COLOR") == "" && !asciiMode() && (os.Getenv("COLORTERM") == "truecolor" || os.Getenv("COLORTERM") == "24bit") {
		mode = "truecolor"
	}
	path := "preview"
	if original {
		path = "original"
	}
	query := url.Values{"article": {item.article}, "asset": {item.ref.AssetID}, "mode": {mode}, "width": {strconv.Itoa(width)}, "height": {strconv.Itoa(height)}}
	return func() tea.Msg {
		defer cancel()
		fail := func(err error) tea.Msg { return mediaPreviewMsg{generation: generation, err: err} }
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.url+"/api/media/"+path+"?"+query.Encode(), nil)
		if err != nil {
			return fail(err)
		}
		response, err := m.client.Do(req)
		if err != nil {
			return fail(err)
		}
		defer response.Body.Close()
		limit := int64(1 << 20)
		if original {
			limit = domain.MaxMediaBytes
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
		if err != nil {
			return fail(err)
		}
		if int64(len(data)) > limit {
			return fail(errors.New("image response exceeds its limit"))
		}
		if response.StatusCode != http.StatusOK {
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(data, &failure)
			if failure.Error == "" {
				failure.Error = "image unavailable; decision text is still saved"
			}
			return fail(errors.New(domain.Clean(failure.Error)))
		}
		if original {
			sum := sha256.Sum256(data)
			if int64(len(data)) != item.ref.Bytes || hex.EncodeToString(sum[:]) != item.ref.Hash {
				return fail(errors.New("original image failed its integrity check"))
			}
			cache, err := os.UserCacheDir()
			if err != nil {
				return fail(err)
			}
			directory := filepath.Join(cache, "spindle", "exports", "media")
			if m.draftWriter != nil {
				directory = filepath.Join(filepath.Dir(m.draftWriter.path), "exports", "media")
			}
			if err = os.MkdirAll(directory, 0700); err != nil {
				return fail(err)
			}
			ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif"}[item.ref.MIMEType]
			if ext == "" {
				return fail(errors.New("unsupported original image type"))
			}
			f, err := os.CreateTemp(directory, "attachment-*"+ext)
			if err != nil {
				return fail(err)
			}
			_, err = f.Write(data)
			if err == nil {
				err = f.Sync()
			}
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				err = ctx.Err()
			}
			if err != nil {
				_ = os.Remove(f.Name())
				return fail(err)
			}
			return mediaPreviewMsg{generation: generation, text: f.Name(), original: true}
		}
		var preview struct {
			Text string `json:"text"`
			Mode string `json:"mode"`
		}
		if err = json.Unmarshal(data, &preview); err != nil || preview.Mode != mode {
			return fail(errors.New("invalid image preview response"))
		}
		if !safePreview(preview.Text, mode, width, height) {
			return fail(errors.New("image preview contained unsupported terminal output"))
		}
		return mediaPreviewMsg{generation: generation, text: preview.Text}
	}
}

// Accept only the renderer's pixel glyphs and RGB SGR sequences. Never forward
// a server's clipboard, title, hyperlink, cursor or graphics control strings.
var pixelColor = regexp.MustCompile(`^\x1b\[(?:0|(?:38|48);2;(?:[0-9]{1,3});(?:[0-9]{1,3});(?:[0-9]{1,3}))m`)

func safePreview(text, mode string, width, height int) bool {
	for rest := text; rest != ""; {
		if rest[0] == 0x1b {
			if mode != "truecolor" {
				return false
			}
			sequence := pixelColor.FindString(rest)
			if sequence == "" {
				return false
			}
			for _, part := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(sequence, "\x1b["), "m"), ";") {
				value, _ := strconv.Atoi(part)
				if value > 255 {
					return false
				}
			}
			rest = rest[len(sequence):]
			continue
		}
		r, size := utf8.DecodeRuneInString(rest)
		if r != '\n' && (r < 32 || r > 126) && !(mode == "truecolor" && r == '▀') {
			return false
		}
		rest = rest[size:]
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) > height {
		return false
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > width {
			return false
		}
	}
	return true
}

func (m model) applyMediaPreview(msg mediaPreviewMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.mediaGeneration || m.overlay != "media" {
		return m, nil
	}
	m.mediaLoading = false
	m.mediaCancel = nil
	if msg.err != nil {
		m.mediaError = "Image unavailable: " + domain.Clean(msg.err.Error())
		return m, nil
	}
	if msg.original {
		m.mediaError = "Original saved on this device: " + msg.text
	} else {
		m.mediaText = msg.text
	}
	return m, nil
}

func (m model) mediaView(width, height int) string {
	refs := m.threadAttachments()
	if len(refs) == 0 {
		return "ATTACHMENTS\n\nNo images are attached. Ctrl+O adds one while writing a decision or reply.\n\nEsc returns."
	}
	item := refs[max(0, min(m.mediaIndex, len(refs)-1))]
	ref := item.ref
	if ref.IsRecording() {
		rows := []string{tone("ATTACHMENTS", living), plainClip(fmt.Sprintf("%d of %d", m.mediaIndex+1, len(refs)), width-4), ""}
		if ref.Unavailable {
			for _, row := range recordingGoneRows(ref) {
				rows = append(rows, strings.Split(wrap(row, width-4), "\n")...)
			}
		} else {
			rows = append(rows, strings.Split(wrap(recordingCard(ref), width-4), "\n")...)
			rows = append(rows, "", "Enter plays it privately here. Nothing is downloaded or written to disk.", "SHA-256: "+ref.Hash)
		}
		if m.mediaError != "" {
			rows = append(rows, "", m.mediaError)
		}
		rows = rows[:min(len(rows), max(1, height-7))]
		rows = append(rows, "", plainClip("j/k attachment · Enter play · Esc close", width-4))
		return strings.Join(rows, "\n")
	}
	rows := []string{tone("ATTACHMENTS", living), plainClip(fmt.Sprintf("%d of %d · %s · %.1f KiB", m.mediaIndex+1, len(refs), ref.Filename, float64(ref.Bytes)/1024), width-4), plainClip(ref.AltText, width-4)}
	label := ref.MIMEType + " · " + ref.Scope
	if m.mediaText != "" {
		label += " · preview ready"
	}
	if ref.MIMEType == "image/gif" {
		label += " · first frame only"
	}
	rows = append(rows, tone(plainClip(label, width-4), mutedColor), "")
	if m.mediaLoading {
		rows = append(rows, "Loading image… Esc cancels.")
	} else if m.mediaText != "" {
		rows = append(rows, strings.Split(strings.TrimSuffix(m.mediaText, "\n"), "\n")...)
	} else if m.mediaError != "" {
		rows = append(rows, strings.Split(wrap(m.mediaError, width-4), "\n")...)
	} else {
		rows = append(rows, "Enter previews this image. No download happens until you ask.", "SHA-256: "+ref.Hash)
	}
	rows = rows[:min(len(rows), max(1, height-7))]
	rows = append(rows, "", plainClip("j/k image · Enter preview · o save original · Esc close", width-4))
	return strings.Join(rows, "\n")
}

func (m *model) insertAttachmentText(text string) {
	if m.mediaLoading {
		return
	}
	text = strings.ReplaceAll(domain.Clean(text), "\n", "")
	field, limit := &m.attachPath, 4096
	if m.attachAltField {
		field, limit = &m.attachAlt, 240
	}
	if len(*field)+len(text) <= limit {
		*field += text
	}
}

func (m model) attachmentKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.cancelMedia()
		m.overlay = ""
	case "tab", "shift+tab":
		if !m.mediaLoading {
			m.attachAltField = !m.attachAltField
		}
	case "backspace":
		if m.mediaLoading {
			return m, nil
		}
		field := &m.attachPath
		if m.attachAltField {
			field = &m.attachAlt
		}
		_, size := utf8.DecodeLastRuneInString(*field)
		if size > 0 {
			*field = (*field)[:len(*field)-size]
		}
	case "enter":
		if !m.attachAltField {
			m.attachAltField = true
			return m, nil
		}
		if m.mediaLoading {
			return m, nil
		}
		if err := domain.ValidateText(m.attachAlt, 240, false); err != nil {
			m.mediaError = "Write alt text that describes the image."
			return m, nil
		}
		m.cancelMedia()
		m.mediaLoading = true
		m.mediaError = ""
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		m.mediaCancel = cancel
		return m, m.uploadAttachment(ctx, cancel)
	default:
		m.insertAttachmentText(msg.Key().Text)
	}
	return m, nil
}

func (m model) uploadAttachment(ctx context.Context, cancel context.CancelFunc) tea.Cmd {
	return func() tea.Msg {
		defer cancel()
		fail := func(err error) tea.Msg { return mediaUploadMsg{generation: m.mediaGeneration, err: err} }
		path := m.attachPath
		if strings.HasPrefix(path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return fail(err)
			}
			path = filepath.Join(home, path[2:])
		}
		info, err := os.Stat(path)
		if err != nil {
			return fail(err)
		}
		if !info.Mode().IsRegular() || info.Size() > domain.MaxMediaBytes {
			return fail(errors.New("choose a regular image file no larger than 10 MiB"))
		}
		f, err := os.Open(path)
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		query := url.Values{"filename": {filepath.Base(path)}, "alt": {m.attachAlt}}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url+"/api/media?"+query.Encode(), io.LimitReader(f, domain.MaxMediaBytes+1))
		if err != nil {
			return fail(err)
		}
		req.Header.Set("X-Spindle-Client", "1")
		req.Header.Set("Content-Type", "application/octet-stream")
		response, err := m.client.Do(req)
		if err != nil {
			return fail(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(io.LimitReader(response.Body, 16384))
		if err != nil {
			return fail(err)
		}
		if response.StatusCode != http.StatusCreated {
			var value struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(data, &value)
			return fail(errors.New(value.Error))
		}
		var ref domain.MediaRef
		if err = json.Unmarshal(data, &ref); err != nil {
			return fail(err)
		}
		if err = domain.ValidateMediaRef(ref); err != nil {
			return fail(err)
		}
		return mediaUploadMsg{generation: m.mediaGeneration, ref: ref}
	}
}

func (m model) applyMediaUpload(msg mediaUploadMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.mediaGeneration || m.overlay != "attach-input" {
		return m, nil
	}
	m.mediaLoading = false
	m.mediaCancel = nil
	if msg.err != nil {
		m.mediaError = domain.Clean(msg.err.Error())
		return m, nil
	}
	m.attachments = append(m.attachments, msg.ref)
	m.overlay = ""
	m.notice = "Image added to this draft. It will be archived when you save."
	return m, nil
}

func (m model) attachmentInputView(width, height int) string {
	path, alt := m.attachPath, m.attachAlt
	if m.attachAltField {
		alt += "_"
	} else {
		path += "_"
	}
	message := "PNG / JPEG / GIF · 10 MiB · 16 megapixels · GIF first frame only"
	if m.mediaLoading {
		message = "Uploading image… Esc cancels and keeps your written draft."
	}
	if m.mediaError != "" {
		message = m.mediaError
	}
	rows := []string{"ATTACH IMAGE TO THIS DRAFT", "", "Local path: " + path, "", "Alt text: " + alt, "", message, "", "Tab changes field · Enter adds image · Esc cancels"}
	return strings.Join(pageRows(strings.Split(wrap(strings.Join(rows, "\n"), width-4), "\n"), 0, height-4), "\n")
}
