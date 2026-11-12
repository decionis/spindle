// Package client keeps CLI/TUI authentication inside a verified gateway origin.
package client

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func New(base string) (*http.Client, error) {
	token := os.Getenv("SPINDLE_ACCESS_TOKEN")
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("workspace URL must be a single HTTP(S) origin without credentials")
	}
	if token != "" && u.Scheme != "https" {
		return nil, errors.New("access tokens require an HTTPS workspace")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if path := os.Getenv("SPINDLE_CA_CERT"); path != "" {
		pem, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("SPINDLE_CA_CERT contains no CA certificate")
		}
		transport.TLSClientConfig.RootCAs = roots
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: &authenticated{origin: strings.TrimRight(base, "/"), token: token, next: transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

type authenticated struct {
	origin, token string
	next          http.RoundTripper
}

func (a *authenticated) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme+"://"+r.URL.Host != a.origin {
		return nil, errors.New("refusing to send gateway credentials to another origin")
	}
	copy := r.Clone(r.Context())
	if a.token != "" {
		copy.Header.Set("Authorization", "Bearer "+a.token)
	}
	copy.Header.Set("X-Spindle-Client", "1")
	return a.next.RoundTrip(copy)
}
