package domain

import (
	"encoding/hex"
	"errors"
	"mime"
	"net/url"
	"regexp"
	"strings"

	"spindle.local/spindle/internal/termshare/cast"
)

const (
	KindImage             = "image"
	KindTerminalRecording = "terminal-recording"
	RecordingMIMEType     = "application/x-asciicast"
)

// IsRecording reports whether the reference is a terminal recording. Every
// other kind, including the empty kind of old articles, is an image.
func (m MediaRef) IsRecording() bool { return m.Kind == KindTerminalRecording }

const MaxMediaBytes = 10 * 1024 * 1024
const MaxImagePixels = 16_000_000
const MaxAttachments = 10

var assetIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func ValidAssetID(id string) bool { return assetIDPattern.MatchString(id) }

func ValidateMediaRef(ref MediaRef) error {
	if ref.Kind != "" && ref.Kind != KindImage && ref.Kind != KindTerminalRecording {
		return errors.New("unknown attachment kind")
	}
	if ref.Unavailable {
		return errors.New("attachment availability is not part of the envelope")
	}
	if !ValidAssetID(ref.AssetID) {
		return errors.New("invalid attachment asset ID")
	}
	hash, err := hex.DecodeString(ref.Hash)
	if err != nil || len(hash) != 32 || strings.ToLower(ref.Hash) != ref.Hash {
		return errors.New("attachment hash must be a lowercase SHA-256 digest")
	}
	typeName, params, err := mime.ParseMediaType(ref.MIMEType)
	if err != nil || typeName != ref.MIMEType || len(params) != 0 || len(typeName) > 80 || !strings.Contains(typeName, "/") {
		return errors.New("invalid attachment MIME type")
	}
	if ValidateText(ref.AltText, 240, false) != nil || ValidateText(ref.Filename, 120, false) != nil || strings.ContainsAny(ref.Filename, "/\\") || ValidateText(ref.AuthorID, 240, false) != nil {
		return errors.New("attachment requires a filename, alt text and author identity")
	}
	if ref.Scope != "private" && ref.Scope != "public" {
		return errors.New("invalid attachment access scope")
	}
	if ref.IsRecording() {
		if ref.MIMEType != RecordingMIMEType || ref.Width != 0 || ref.Height != 0 {
			return errors.New("a terminal recording must be application/x-asciicast")
		}
		if ref.Bytes < 1 || ref.Bytes > cast.MaxFileBytes || ref.DurationMS < 0 || ref.DurationMS > cast.MaxDurationSec*1000 ||
			ref.Cols < 1 || ref.Cols > cast.MaxCols || ref.Rows < 1 || ref.Rows > cast.MaxRows {
			return errors.New("terminal recording exceeds its size, duration or terminal limits")
		}
	} else {
		if ref.MIMEType == RecordingMIMEType || ref.DurationMS != 0 || ref.Cols != 0 || ref.Rows != 0 {
			return errors.New("recording fields are only valid on a terminal recording")
		}
		if ref.Bytes < 1 || ref.Bytes > MaxMediaBytes || ref.Width < 0 || ref.Height < 0 || ref.Width > 65535 || ref.Height > 65535 || int64(ref.Width)*int64(ref.Height) > MaxImagePixels {
			return errors.New("attachment exceeds its byte or pixel limits")
		}
	}
	u, err := url.Parse(ref.Locator)
	if err != nil || ValidateText(ref.Locator, 2048, false) != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "spindle") {
		return errors.New("attachment needs a durable HTTPS or Spindle asset locator")
	}
	return nil
}
