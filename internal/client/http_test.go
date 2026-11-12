package client

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCredentialsRequireVerifiedTLSAndStayAtOrigin(t *testing.T) {
	t.Setenv("SPINDLE_ACCESS_TOKEN", "test-owner-token")
	t.Setenv("SPINDLE_CA_CERT", "")
	if _, err := New("http://127.0.0.1:7331"); err == nil {
		t.Fatal("token allowed over plaintext")
	}
	called := 0
	destination := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called++; w.WriteHeader(200) }))
	defer destination.Close()
	gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-owner-token" || r.Header.Get("X-Spindle-Client") != "1" {
			t.Error("missing credentials")
		}
		http.Redirect(w, r, destination.URL, http.StatusFound)
	}))
	defer gateway.Close()
	c, err := New(gateway.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Get(gateway.URL); err == nil {
		t.Fatal("untrusted TLS accepted")
	}
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: gateway.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SPINDLE_CA_CERT", ca)
	c, err = New(gateway.URL)
	if err != nil {
		t.Fatal(err)
	}
	response, err := c.Get(gateway.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 302 || called != 0 {
		t.Fatal("redirect forwarded credentials")
	}
	if _, err := c.Get(destination.URL); err == nil || called != 0 {
		t.Fatal("cross-origin request accepted")
	}
}
