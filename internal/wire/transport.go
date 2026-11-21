package wire

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// Credentials stay out of endpoint URLs and protocol traces.
type Credentials struct {
	Username string
	Password string
}

func (a Credentials) enabled() bool { return a.Username != "" || a.Password != "" }

func (a Credentials) validate(endpoint string) error {
	if !a.enabled() {
		return nil
	}
	if a.Username == "" || a.Password == "" || len(a.Username) > 200 || len(a.Password) > 2000 || strings.ContainsAny(a.Username, " \t\r\n\x00") || strings.ContainsAny(a.Password, "\r\n\x00") {
		return errors.New("authentication requires a valid username and password")
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "ircs" && u.Scheme != "nntps") {
		return errors.New("password authentication requires TLS, including on loopback")
	}
	return nil
}

// verifyError names the transport, cause and setting for a failed TLS
// verification. Other dial errors pass through unchanged. The message is built
// from fixed text so it cannot carry endpoint userinfo or credentials.
func verifyError(transport string, err error) error {
	var verify *tls.CertificateVerificationError
	if !errors.As(err, &verify) {
		return err
	}
	cause := "certificate could not be verified"
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &unknown):
		cause = "unknown certificate authority"
	case errors.As(err, &host):
		cause = "certificate does not match the host"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		cause = "certificate expired or not yet valid"
	}
	return fmt.Errorf("%s TLS verification failed: %s; check the %s endpoint and trusted CA settings", transport, cause, transport)
}

// Dial permits plaintext only over numeric loopback. RootCAs can add a private
// CA; certificate chain, hostname and expiry verification always remain on.
func Dial(ctx context.Context, endpoint string) (net.Conn, error) {
	return dial(ctx, endpoint, nil)
}

func dial(ctx context.Context, endpoint string, roots *x509.CertPool) (net.Conn, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("use an irc(s):// or nntp(s)://host:port endpoint without credentials, path or query")
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil {
		return nil, errors.New("protocol endpoint requires a hostname and port")
	}
	d := net.Dialer{Timeout: 4 * time.Second}
	switch u.Scheme {
	case "ircs", "nntps":
		return (&tls.Dialer{NetDialer: &d, Config: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}).DialContext(ctx, "tcp", u.Host)
	case "irc", "nntp":
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, errors.New("plaintext protocols are restricted to numeric loopback addresses")
		}
		return d.DialContext(ctx, "tcp", u.Host)
	default:
		return nil, errors.New("unsupported protocol scheme")
	}
}
