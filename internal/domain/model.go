// Package domain contains the portable conversation model. No UI or protocol
// adapter owns the identity of a decision.
package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const Group = "spindle.decisions"
const Channel = "#build-room"

type Message struct {
	ID        string    `json:"id"`
	NetworkID string    `json:"network_id,omitempty"`
	EventID   string    `json:"event_id,omitempty"`
	ActorID   string    `json:"actor_id,omitempty"`
	Author    string    `json:"author"`
	Channel   string    `json:"channel"`
	Text      string    `json:"text"`
	Time      time.Time `json:"time"`
	Origin    string    `json:"origin"`
	ReplyTo   string    `json:"reply_to,omitempty"`
	RequestID string    `json:"request_id,omitempty"`
}

// MediaRef keeps an attachment identifiable when its private bytes are unavailable.
// MediaRef is the envelope of an attachment. Kind is empty for images, which
// keeps their JSON, and so their payload hash, identical to older releases.
// Terminal recordings use the same envelope with Kind, DurationMS, Cols and
// Rows set; AltText holds the required one-line caption.
type MediaRef struct {
	Kind     string `json:"kind,omitempty"`
	AssetID  string `json:"asset_id"`
	Hash     string `json:"hash"`
	MIMEType string `json:"mime_type"`
	AltText  string `json:"alt_text"`
	Filename string `json:"filename"`
	AuthorID string `json:"author_id"`
	Scope    string `json:"scope"`
	Locator  string `json:"locator"`
	Bytes    int64  `json:"bytes"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`

	DurationMS int `json:"duration_ms,omitempty"`
	Cols       int `json:"cols,omitempty"`
	Rows       int `json:"rows,omitempty"`

	// Unavailable is set only on copies handed to views and exports when the
	// local bytes of a recording are gone. It is never stored or sent to NNTP.
	Unavailable bool `json:"unavailable,omitempty"`
}

type Article struct {
	ID           string     `json:"id"`
	Subject      string     `json:"subject"`
	Author       string     `json:"author"`
	Body         string     `json:"body"`
	Group        string     `json:"group"`
	Time         time.Time  `json:"time"`
	References   []string   `json:"references"`
	SourceIDs    []string   `json:"source_ids"`
	Sources      []Message  `json:"sources,omitempty"`
	Origin       string     `json:"origin"`
	Attachments  []MediaRef `json:"attachments,omitempty"`
	MediaWarning bool       `json:"media_warning,omitempty"`

	// Parent is the Message-ID this reply answers. Threads fills it for views
	// and the API; it is never stored or sent to NNTP (References carries it).
	Parent string `json:"parent,omitempty"`
}

type Thread struct {
	MissingRoot bool      `json:"missing_root,omitempty"`
	Root        Article   `json:"root"`
	Replies     []Article `json:"replies"`
}

type Handoff struct {
	ID       string    `json:"id"`
	ThreadID string    `json:"thread_id"`
	Status   string    `json:"status"`
	Time     time.Time `json:"time"`
}

// OperationState mirrors store.State* constants without importing the store
// package from domain (domain has no outbound dependencies).
const (
	OpQueued    = "queued"
	OpPosting   = "posting"
	OpUncertain = "uncertain"
	OpSaved     = "saved"
	OpFailed    = "failed"
)

type Trace struct {
	Protocol  string    `json:"protocol"`
	Direction string    `json:"direction"`
	Detail    string    `json:"detail"`
	Time      time.Time `json:"time"`
}

// Clean strips terminal control characters at the trust boundary. Renderers
// must still escape HTML separately; this is not an HTML sanitizer.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
}

func ValidateText(s string, maxBytes int, multiline bool) error {
	if !utf8.ValidString(s) || strings.TrimSpace(s) == "" {
		return errors.New("text must contain valid UTF-8")
	}
	if len(s) > maxBytes {
		return fmt.Errorf("text must be at most %d bytes", maxBytes)
	}
	if Clean(s) != s || strings.ContainsRune(s, '\r') || (!multiline && strings.ContainsAny(s, "\n\t")) {
		return errors.New("text contains unsupported control characters")
	}
	return nil
}

var messageIDPattern = regexp.MustCompile(`^<[A-Za-z0-9._-]+@[A-Za-z0-9.-]+>$`)
var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,80}$`)

func ValidMessageID(id string) bool { return len(id) <= 240 && messageIDPattern.MatchString(id) }
func ValidRequestID(id string) bool { return requestIDPattern.MatchString(id) }

// IRC message IDs are opaque server values, not our client request IDs. Base64
// punctuation and case must survive capture, NNTP headers and retries intact.
func ValidSourceID(id string) bool {
	if len(id) == 0 || len(id) > 240 {
		return false
	}
	for _, b := range []byte(id) {
		if b < 33 || b > 126 {
			return false
		}
	}
	return true
}

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func ArticleID(kind string, keys ...string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + strings.Join(keys, "\x00")))
	return "<" + hex.EncodeToString(sum[:20]) + "@spindle.local>"
}

// RootID is independent of selection order and title edits. Retrying the same
// selection cannot silently create a second decision.
func RootID(ids []string) string {
	keys := append([]string(nil), ids...)
	sort.Strings(keys)
	return ArticleID("resurrect:"+Group, keys...)
}

// MaxReferences bounds the References header of one article.
const MaxReferences = 20

// ReplyReferences returns the References for an answer to parent: the parent's
// own References followed by its Message-ID (RFC 5536: root first, direct
// parent last). Past MaxReferences the middle is dropped and the root and the
// most recent parents stay (RFC 5537 3.4.4).
func ReplyReferences(parent Article) []string {
	refs := append(append([]string(nil), parent.References...), parent.ID)
	if len(refs) > MaxReferences {
		refs = append([]string{refs[0]}, refs[len(refs)-(MaxReferences-1):]...)
	}
	return refs
}

// ParentID is the direct parent named by References, or "" for a root.
func (a Article) ParentID() string {
	if len(a.References) == 0 {
		return ""
	}
	return a.References[len(a.References)-1]
}

func Threads(articles []Article) []Thread {
	roots := map[string]Article{}
	replies := map[string][]Article{}
	known := map[string]bool{}
	for _, a := range articles {
		known[a.ID] = true
		if len(a.References) == 0 {
			roots[a.ID] = a
		}
	}
	for _, a := range articles {
		if len(a.References) > 0 {
			// An answer whose parent is not cached still shows, under the root.
			a.Parent = a.ParentID()
			if !known[a.Parent] {
				a.Parent = a.References[0]
			}
			replies[a.References[0]] = append(replies[a.References[0]], a)
		}
	}
	result := make([]Thread, 0, len(roots)+len(replies))
	for id, root := range roots {
		result = append(result, Thread{Root: root, Replies: append([]Article{}, replies[id]...)})
		delete(replies, id)
	}
	for id, children := range replies {
		result = append(result, Thread{MissingRoot: true, Root: Article{ID: id, Group: Group, Subject: "Original decision unavailable", Author: "unknown", Time: children[0].Time, Body: "The original article has not been received. These replies keep its Message-ID and will reconnect when it arrives.", Origin: "missing"}, Replies: append([]Article{}, children...)})
	}
	for i := range result {
		sort.Slice(result[i].Replies, func(a, b int) bool {
			left, right := result[i].Replies[a], result[i].Replies[b]
			if left.Time.Equal(right.Time) {
				return left.ID < right.ID
			}
			return left.Time.Before(right.Time)
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Root.Time.Equal(result[j].Root.Time) {
			return result[i].Root.ID < result[j].Root.ID
		}
		return result[i].Root.Time.After(result[j].Root.Time)
	})
	return result
}

// SaveJSON publishes a complete snapshot after fsync. The enclosing component
// serializes writers and only updates its in-memory state after this succeeds.
func SaveJSON(path string, value any) error {
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".spindle-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	// Windows cannot fsync a directory handle: Sync returns "Access is denied",
	// which made every cache, archive and session write fail there. The file
	// data is already fsynced above; NTFS journals the rename itself.
	if runtime.GOOS == "windows" {
		return nil
	}
	if dir, e := os.Open(filepath.Dir(path)); e == nil {
		defer dir.Close()
		return dir.Sync()
	}
	return nil
}

func LoadJSON(path string, value any) error {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, value); err != nil {
		return fmt.Errorf("read %s: %w (file preserved)", path, err)
	}
	return nil
}
