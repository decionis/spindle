package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/termshare/cast"
)

var ErrBusy = errors.New("two image jobs are already running; try again shortly")
var ErrNotImage = errors.New("a terminal recording is not an image and has no image preview")
var ErrNotRecording = errors.New("this attachment is not a terminal recording")
var ErrUnavailable = errors.New("attachment unavailable here; its caption and hash are still saved")

const renderBudget = 2 * time.Second
const cacheBudget = 8 * 1024 * 1024

type asset struct {
	Ref  domain.MediaRef
	Data []byte
}
type cacheEntry struct {
	key  string
	data []byte
}

// Service owns a private asset directory and a two-worker budget shared by
// uploads, downloads and previews. A timed-out decoder retains its worker until
// it exits, so repeated cancellations cannot create unbounded background work.
type Service struct {
	root, namespace string
	workers         chan struct{}
	client          *http.Client
	budget          time.Duration
	mu              sync.Mutex
	assets          map[string]asset // used only by ephemeral workspaces
	scans           map[string]RecordingScan
	cache           []cacheEntry
	cacheBytes      int
}

func Open(root, workspace string) (*Service, error) {
	sum := sha256.Sum256([]byte(workspace))
	namespace := hex.EncodeToString(sum[:16])
	if root != "" {
		root = filepath.Join(root, namespace)
		if err := os.MkdirAll(root, 0700); err != nil {
			return nil, err
		}
		if err := os.Chmod(root, 0700); err != nil {
			return nil, err
		}
	}
	return &Service{root: root, namespace: namespace, workers: make(chan struct{}, 2), client: secureClient(), budget: renderBudget, assets: map[string]asset{}, scans: map[string]RecordingScan{}}, nil
}

func (s *Service) job(ctx context.Context, fn func(context.Context) (asset, error)) (asset, error) {
	return s.jobWithin(ctx, s.budget, fn)
}

// Bounded runs fn in one of the two shared workers with its own deadline. It
// returns ErrBusy when both workers are taken and the context error when the
// deadline passes. On timeout fn is abandoned, not stopped: it keeps its
// worker until it returns, so fn must watch ctx and return soon after it ends.
// fn must not touch state the caller reads after a timeout.
func (s *Service) Bounded(ctx context.Context, budget time.Duration, fn func(context.Context) error) error {
	_, err := s.jobWithin(ctx, budget, func(ctx context.Context) (asset, error) { return asset{}, fn(ctx) })
	return err
}

func (s *Service) jobWithin(ctx context.Context, budget time.Duration, fn func(context.Context) (asset, error)) (asset, error) {
	if err := ctx.Err(); err != nil {
		return asset{}, err
	}
	select {
	case s.workers <- struct{}{}:
	default:
		return asset{}, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	type result struct {
		value asset
		err   error
	}
	resultCh := make(chan result, 1)
	go func() {
		value, err := fn(ctx)
		// Free the worker before the caller can see the result. Freeing it
		// afterwards let a caller's next job find the pool still full and get
		// ErrBusy, as a recording upload did right after its own render.
		<-s.workers
		resultCh <- result{value, err}
	}()
	select {
	case <-ctx.Done():
		return asset{}, ctx.Err()
	case out := <-resultCh:
		return out.value, out.err
	}
}

func (s *Service) Import(ctx context.Context, reader io.Reader, filename, alt, author, origin, claimedType string) (domain.MediaRef, error) {
	value, err := s.job(ctx, func(ctx context.Context) (asset, error) {
		data, err := readBounded(ctx, reader)
		if err != nil {
			return asset{}, err
		}
		config, mime, err := inspect(data)
		if err != nil {
			return asset{}, err
		}
		if claimedType != "" && claimedType != "application/octet-stream" && claimedType != mime {
			return asset{}, errors.New("the declared image type does not match its contents")
		}
		// Decode once before storage: a plausible header alone is not an image.
		if _, _, err := image.Decode(contextReader{ctx, bytes.NewReader(data)}); err != nil {
			return asset{}, errors.New("image is incomplete or corrupt")
		}
		sum := sha256.Sum256(data)
		id := domain.NewID()
		locator := "spindle://" + s.namespace + "/" + id
		if origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
				return asset{}, errors.New("media origin must be an HTTPS origin")
			}
			locator = "https://" + u.Host + "/api/media/original?asset=" + id
		}
		ref := domain.MediaRef{AssetID: id, Hash: hex.EncodeToString(sum[:]), MIMEType: mime, Bytes: int64(len(data)), Width: config.Width, Height: config.Height, Filename: filename, AltText: alt, AuthorID: author, Scope: "private", Locator: locator}
		if err := domain.ValidateMediaRef(ref); err != nil {
			return asset{}, err
		}
		if err := ctx.Err(); err != nil {
			return asset{}, err
		}
		if err := s.persist(ctx, ref, data); err != nil {
			return asset{}, err
		}
		return asset{Ref: ref}, nil
	})
	return value.Ref, err
}

// ImportRecording validates a whole asciicast file with the cast reader and
// stores it privately like an image: same hashing, locator and scope. The
// duration, size in cells and byte count come from the file, never from the
// caller. The bytes never reach an image decoder. Nothing is stored when the
// file or the caption is rejected.
func (s *Service) ImportRecording(ctx context.Context, reader io.Reader, caption, author string) (domain.MediaRef, error) {
	if err := domain.ValidateText(caption, 240, false); err != nil {
		return domain.MediaRef{}, errors.New("a recording needs a one-line caption of at most 240 bytes")
	}
	value, err := s.job(ctx, func(ctx context.Context) (asset, error) {
		data, err := io.ReadAll(io.LimitReader(contextReader{ctx, reader}, cast.MaxFileBytes+1))
		if err != nil {
			return asset{}, err
		}
		if len(data) > cast.MaxFileBytes {
			return asset{}, &cast.LimitError{Limit: cast.LimitBytes}
		}
		file, err := cast.Read(bytes.NewReader(data))
		if err != nil {
			return asset{}, fmt.Errorf("not a valid terminal recording: %w", err)
		}
		var last float64
		for _, e := range file.Events {
			last = math.Max(last, e.Time)
		}
		sum := sha256.Sum256(data)
		id := domain.NewID()
		ref := domain.MediaRef{Kind: domain.KindTerminalRecording, AssetID: id, Hash: hex.EncodeToString(sum[:]), MIMEType: domain.RecordingMIMEType, Bytes: int64(len(data)), DurationMS: int(math.Round(last * 1000)), Cols: file.Header.Width, Rows: file.Header.Height, Filename: "terminal-recording.cast", AltText: caption, AuthorID: author, Scope: "private", Locator: "spindle://" + s.namespace + "/" + id}
		if err := domain.ValidateMediaRef(ref); err != nil {
			return asset{}, err
		}
		if err := ctx.Err(); err != nil {
			return asset{}, err
		}
		if err := s.persist(ctx, ref, data); err != nil {
			return asset{}, err
		}
		return asset{Ref: ref}, nil
	})
	return value.Ref, err
}

// RecordingBytes returns the stored bytes of a recording after checking them
// against the reference's size and SHA-256. It does no rendering and takes no
// worker; call it from inside Bounded.
func (s *Service) RecordingBytes(ctx context.Context, ref domain.MediaRef) ([]byte, error) {
	if !ref.IsRecording() {
		return nil, ErrNotRecording
	}
	if err := domain.ValidateMediaRef(ref); err != nil {
		return nil, err
	}
	local, err := s.Ref(ref.AssetID)
	if err != nil || local != ref {
		return nil, ErrUnavailable
	}
	var data []byte
	if s.root == "" {
		s.mu.Lock()
		data = append([]byte(nil), s.assets[ref.AssetID].Data...)
		s.mu.Unlock()
	} else {
		f, err := os.OpenInRoot(s.root, ref.AssetID+".bin")
		if err != nil {
			return nil, ErrUnavailable
		}
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(contextReader{ctx, f}, cast.MaxFileBytes+1))
		if err != nil {
			return nil, err
		}
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != ref.Bytes || hex.EncodeToString(sum[:]) != ref.Hash {
		return nil, errors.New("recording content failed its size or SHA-256 check")
	}
	return data, ctx.Err()
}

// Exists reports whether the bytes and metadata of an asset are stored here.
func (s *Service) Exists(id string) bool {
	if _, err := s.Ref(id); err != nil {
		return false
	}
	if s.root == "" {
		return true
	}
	f, err := os.OpenInRoot(s.root, id+".bin")
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// persist stores the bytes and metadata of a validated reference under the
// private asset root, or in memory for an ephemeral workspace. Images and
// recordings share it, so both get the same file modes and cleanup.
func (s *Service) persist(ctx context.Context, ref domain.MediaRef, data []byte) error {
	id := ref.AssetID
	if s.root == "" {
		s.mu.Lock()
		s.assets[id] = asset{ref, append([]byte(nil), data...)}
		s.mu.Unlock()
	} else {
		path := filepath.Join(s.root, id+".bin")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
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
		if err == nil {
			err = domain.SaveJSON(filepath.Join(s.root, id+".json"), ref)
		}
		if err != nil {
			_ = os.Remove(path)
			return err
		}
	}
	return nil
}

// Delete removes a locally stored asset's bytes and metadata. Deleting an
// asset that is not stored here is not an error: the result is the same.
func (s *Service) Delete(id string) error {
	if !domain.ValidAssetID(id) {
		return ErrUnavailable
	}
	if s.root == "" {
		s.mu.Lock()
		delete(s.assets, id)
		delete(s.scans, id)
		s.mu.Unlock()
		return nil
	}
	for _, name := range []string{id + ".bin", id + ".json", id + scanSuffix} {
		if err := os.Remove(filepath.Join(s.root, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Service) Ref(id string) (domain.MediaRef, error) {
	if !domain.ValidAssetID(id) {
		return domain.MediaRef{}, ErrUnavailable
	}
	if s.root == "" {
		s.mu.Lock()
		item, ok := s.assets[id]
		s.mu.Unlock()
		if !ok {
			return domain.MediaRef{}, ErrUnavailable
		}
		return item.Ref, nil
	}
	f, err := os.OpenInRoot(s.root, id+".json")
	if err != nil {
		return domain.MediaRef{}, ErrUnavailable
	}
	defer f.Close()
	var ref domain.MediaRef
	if json.NewDecoder(io.LimitReader(f, 16384)).Decode(&ref) != nil || ref.AssetID != id || domain.ValidateMediaRef(ref) != nil {
		return domain.MediaRef{}, ErrUnavailable
	}
	return ref, nil
}

func (s *Service) bytes(ctx context.Context, ref domain.MediaRef) ([]byte, error) {
	if ref.IsRecording() {
		return nil, ErrNotImage
	}
	if err := domain.ValidateMediaRef(ref); err != nil {
		return nil, err
	}
	var data []byte
	local, err := s.Ref(ref.AssetID)
	if err == nil {
		if local != ref {
			return nil, errors.New("attachment metadata does not match the stored asset")
		}
		if s.root == "" {
			s.mu.Lock()
			data = append([]byte(nil), s.assets[ref.AssetID].Data...)
			s.mu.Unlock()
		} else {
			f, err := os.OpenInRoot(s.root, ref.AssetID+".bin")
			if err != nil {
				return nil, ErrUnavailable
			}
			data, err = readBounded(ctx, f)
			_ = f.Close()
			if err != nil {
				return nil, err
			}
		}
	} else {
		// Credentials and private locators never leave their original workspace.
		// Remote public references are fetched only after an authorized user asks.
		u, _ := url.Parse(ref.Locator)
		if u.Scheme != "https" || ref.Scope != "public" {
			return nil, ErrUnavailable
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref.Locator, nil)
		if err != nil {
			return nil, ErrUnavailable
		}
		req.Header.Set("Accept", "image/png, image/jpeg, image/gif")
		response, err := s.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ErrUnavailable
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK || response.ContentLength > domain.MaxMediaBytes {
			return nil, ErrUnavailable
		}
		data, err = readBounded(ctx, response.Body)
		if err != nil {
			return nil, err
		}
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != ref.Bytes || hex.EncodeToString(sum[:]) != ref.Hash {
		return nil, errors.New("attachment content failed its size or SHA-256 check")
	}
	config, mime, err := inspect(data)
	if err != nil {
		return nil, err
	}
	if mime != ref.MIMEType || config.Width != ref.Width || config.Height != ref.Height {
		return nil, errors.New("attachment content does not match its image metadata")
	}
	return data, ctx.Err()
}

func (s *Service) Original(ctx context.Context, ref domain.MediaRef) ([]byte, error) {
	value, err := s.job(ctx, func(ctx context.Context) (asset, error) { b, e := s.bytes(ctx, ref); return asset{Data: b}, e })
	return value.Data, err
}

func (s *Service) Preview(ctx context.Context, ref domain.MediaRef, options Options) ([]byte, error) {
	if ref.IsRecording() {
		return nil, ErrNotImage
	}
	if err := domain.ValidateMediaRef(ref); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	identity, _ := json.Marshal(ref)
	refHash := sha256.Sum256(identity)
	key := fmt.Sprintf("%s/%x/%d/%d/%s", ref.Hash, refHash, options.Width, options.Height, options.Mode)
	// Authorization of the article/ref is performed by the caller on every
	// request, including cache hits. Only verified generated pixels are cached.
	s.mu.Lock()
	for _, entry := range s.cache {
		if entry.key == key {
			out := append([]byte(nil), entry.data...)
			s.mu.Unlock()
			return out, nil
		}
	}
	s.mu.Unlock()
	value, err := s.job(ctx, func(ctx context.Context) (asset, error) {
		data, err := s.bytes(ctx, ref)
		if err != nil {
			return asset{}, err
		}
		out, err := render(ctx, bytes.NewReader(data), options)
		return asset{Data: out}, err
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	for len(s.cache) > 0 && (s.cacheBytes+len(value.Data) > cacheBudget || len(s.cache) >= 16) {
		s.cacheBytes -= len(s.cache[0].data)
		s.cache = s.cache[1:]
	}
	if len(value.Data) <= cacheBudget {
		s.cache = append(s.cache, cacheEntry{key, append([]byte(nil), value.Data...)})
		s.cacheBytes += len(value.Data)
	}
	s.mu.Unlock()
	return value.Data, nil
}
