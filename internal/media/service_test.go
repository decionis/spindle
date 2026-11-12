package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

func sampleImage(t *testing.T) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, 40, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 40; x++ {
			im.Set(x, y, color.NRGBA{uint8(x * 5), uint8(y * 3), 128, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPrivateAssetRestartViewportAndIntegrity(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root, "test")
	if err != nil {
		t.Fatal(err)
	}
	data := sampleImage(t)
	ref, err := s.Import(t.Context(), bytes.NewReader(data), "diagram.png", "Deployment flow", "owner:test", "", "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if domain.ValidateMediaRef(ref) != nil || ref.Scope != "private" || !strings.HasPrefix(ref.Locator, "spindle://") {
		t.Fatal("incomplete durable envelope")
	}
	for _, ext := range []string{".bin", ".json"} {
		info, err := os.Stat(filepath.Join(s.root, ref.AssetID+ext))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("asset file not private", err)
		}
	}
	s, err = Open(root, "test")
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.Ref(ref.AssetID)
	if err != nil || stored != ref {
		t.Fatal("metadata did not survive restart")
	}
	options := Options{Width: 80, Height: 7, Mode: "ascii"}
	preview, err := s.Preview(t.Context(), ref, options)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(preview), "\n"), "\n")
	if len(lines) != 7 || len(lines[0]) != 7 || bytes.Contains(preview, []byte{0x1b}) {
		t.Fatalf("aspect ratio or plain mode changed: %dx%d", len(lines[0]), len(lines))
	}
	changed := ref
	changed.Hash = strings.Repeat("0", 64)
	if _, err = s.Preview(t.Context(), changed, options); err == nil {
		t.Fatal("cache returned another identity's pixels")
	}
	changed = ref
	changed.AltText = "Changed metadata"
	if _, err = s.Preview(t.Context(), changed, options); err == nil {
		t.Fatal("cache skipped metadata integrity")
	}
	if err = os.WriteFile(filepath.Join(s.root, ref.AssetID+".bin"), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Original(t.Context(), ref); err == nil {
		t.Fatal("tampered original downloaded")
	}
	other, _ := Open(root, "another-workspace")
	if _, err = other.Original(t.Context(), ref); !errors.Is(err, ErrUnavailable) {
		t.Fatal("private asset crossed workspace scope", err)
	}
}

func TestImportRejectsBytePixelTypeAndFilenameAttacks(t *testing.T) {
	s, _ := Open("", "test")
	data := sampleImage(t)
	large := append([]byte(nil), data...)
	binary.BigEndian.PutUint32(large[16:20], 5000)
	binary.BigEndian.PutUint32(large[20:24], 4000)
	binary.BigEndian.PutUint32(large[29:33], crc32.ChecksumIEEE(large[12:29]))
	cases := []struct {
		name           string
		data           []byte
		filename, mime string
	}{
		{"bytes", make([]byte, domain.MaxMediaBytes+1), "large.png", "image/png"},
		{"pixels", large, "large.png", "image/png"},
		{"mislabeled", data, "diagram.jpg", "image/jpeg"},
		{"traversal", data, "../diagram.png", "image/png"},
		{"control", data, "evil\x1b]52;c;payload.png", "image/png"},
		{"corrupt", data[:len(data)/2], "incomplete.png", "image/png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Import(t.Context(), bytes.NewReader(tc.data), tc.filename, "Caption", "owner:test", "", tc.mime)
			if err == nil {
				t.Fatal("unsafe image accepted")
			}
			if tc.name == "pixels" && !strings.Contains(err.Error(), "16 megapixels") {
				t.Fatal("pixel ceiling was not checked before decode", err)
			}
		})
	}
	if len(s.assets) != 0 {
		t.Fatal("rejected upload was persisted")
	}
}

func TestTwoWorkersStayBoundedAfterDeadlineAndCancellation(t *testing.T) {
	s, _ := Open("", "test")
	s.budget = 35 * time.Millisecond
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	returned := make(chan error, 2)
	defer close(release)
	for range 2 {
		go func() {
			_, err := s.job(t.Context(), func(context.Context) (asset, error) { started <- struct{}{}; <-release; return asset{}, nil })
			returned <- err
		}()
	}
	for range 2 {
		<-started
	}
	if _, err := s.job(t.Context(), func(context.Context) (asset, error) { t.Error("third worker ran"); return asset{}, nil }); !errors.Is(err, ErrBusy) {
		t.Fatal("worker budget not enforced", err)
	}
	for range 2 {
		if err := <-returned; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("render did not time out", err)
		}
	}
	if len(s.workers) != 2 {
		t.Fatal("timed-out work released capacity before it stopped")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.job(cancelled, func(context.Context) (asset, error) { t.Error("cancelled work ran"); return asset{}, nil }); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored", err)
	}
}

func TestRemoteImageRequiresPublicScopeAndVerifiedContents(t *testing.T) {
	data := sampleImage(t)
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	}))
	defer server.Close()
	s, _ := Open("", "test")
	// Inject the test CA and local endpoint only for this content pipeline test;
	// the production public-network policy is exercised separately below.
	s.client = server.Client()
	sum := sha256.Sum256(data)
	ref := domain.MediaRef{AssetID: "remote-asset", Hash: hex.EncodeToString(sum[:]), MIMEType: "image/png", Bytes: int64(len(data)), Width: 40, Height: 80, Filename: "remote.png", AltText: "Remote diagram", AuthorID: "external", Scope: "private", Locator: server.URL + "/image"}
	if _, err := s.Original(t.Context(), ref); !errors.Is(err, ErrUnavailable) || requests != 0 {
		t.Fatal("private remote locator fetched")
	}
	ref.Scope = "public"
	if _, err := s.Original(t.Context(), ref); err != nil || requests != 1 {
		t.Fatal("public TLS image failed verification", err)
	}
	ref.Hash = strings.Repeat("0", 64)
	if _, err := s.Original(t.Context(), ref); err == nil {
		t.Fatal("remote content hash was not checked")
	}
}

func TestHostedFetchPolicyRejectsPrivateAndRedirectDestinations(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.2", "169.254.169.254", "100.64.0.1", "192.0.2.1", "198.18.0.1", "224.0.0.1", "240.1.1.1", "::1", "::ffff:127.0.0.1", "::127.0.0.1", "fc00::1", "fe80::1", "64:ff9b::a00:1", "2002:a00:1::"} {
		if publicIP(netip.MustParseAddr(ip)) {
			t.Errorf("unsafe destination accepted: %s", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !publicIP(netip.MustParseAddr(ip)) {
			t.Errorf("public destination rejected: %s", ip)
		}
	}
	client := secureClient()
	for _, raw := range []string{"http://example.com/image", "https://user:secret@example.com/image", "https://example.com:8443/image", "https://127.0.0.1/image", "https://[::1]/image"} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", raw, nil)
		_, err := client.Do(req)
		cancel()
		if err == nil {
			t.Fatal("unsafe download accepted", raw)
		}
	}
	first, _ := http.NewRequest("GET", "https://example.com/image", nil)
	for _, raw := range []string{"https://elsewhere.com/image", "http://example.com/image", "https://example.com:8443/image"} {
		u, _ := url.Parse(raw)
		if client.CheckRedirect(&http.Request{URL: u}, []*http.Request{first}) == nil {
			t.Fatal("unsafe redirect accepted", raw)
		}
	}
	if client.CheckRedirect(first, []*http.Request{first, first, first, first}) == nil {
		t.Fatal("redirect loop was not bounded")
	}
}

func TestLocalRendererHonorsCancellationAndNativeGraphicsGate(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := RenderLocal(ctx, bytes.NewReader(sampleImage(t)), Options{Width: 80, Height: 24, Mode: "ascii"}, "builtin"); !errors.Is(err, context.Canceled) {
		t.Fatal("local render ignored cancellation", err)
	}
	for _, renderer := range []string{"kitty", "sixel", "sh -c anything"} {
		if _, err := RenderLocal(t.Context(), bytes.NewReader(sampleImage(t)), Options{Width: 80, Height: 24, Mode: "ascii"}, renderer); err == nil {
			t.Fatal("unverified renderer enabled")
		}
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := RenderLocal(t.Context(), bytes.NewReader(sampleImage(t)), Options{Width: 80, Height: 24, Mode: "ascii"}, "chafa"); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatal("missing Chafa did not have a useful fallback", err)
	}
}
