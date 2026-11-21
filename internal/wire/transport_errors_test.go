package wire

import (
	"context"
	"crypto/x509"
	"net/textproto"
	"strings"
	"testing"
)

func TestTLSFailureNamesTransportCauseAndSetting(t *testing.T) {
	for _, test := range []struct {
		name, cause           string
		wrong, expired, other bool
	}{
		{"untrusted", "unknown certificate authority", false, false, true},
		{"wrong-host", "certificate does not match the host", true, false, false},
		{"expired", "certificate expired or not yet valid", false, true, false},
	} {
		for _, transport := range []string{"IRC", "NNTP"} {
			t.Run(test.name+"/"+transport, func(t *testing.T) {
				cert, roots := testCertificate(t, test.wrong, test.expired)
				endpoint := transcriptServer(t, cert, func(p *textproto.Conn) error { _, _ = p.ReadLine(); return nil })
				if test.other {
					roots = x509.NewCertPool()
				}
				var err error
				if transport == "IRC" {
					_, err = ConnectIRCWithOptions(context.Background(), "ircs://"+endpoint, "tester", IRCOptions{RootCAs: roots}, nil, nil, nil)
				} else {
					_, err = (NNTP{Endpoint: "nntps://" + endpoint, RootCAs: roots}).Articles(context.Background())
				}
				if err == nil {
					t.Fatal("invalid certificate accepted")
				}
				for _, want := range []string{transport + " TLS verification failed", test.cause, "check the " + transport + " endpoint and trusted CA settings"} {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("error %q lacks %q", err, want)
					}
				}
			})
		}
	}
}

func TestAuthenticationRejectionNamesTransportAndSetting(t *testing.T) {
	cert, roots := testCertificate(t, false, false)
	ircEndpoint := transcriptServer(t, cert, func(p *textproto.Conn) error {
		for range 3 {
			if _, err := p.ReadLine(); err != nil {
				return err
			}
		}
		_ = p.PrintfLine(":server CAP * LS :message-tags echo-message sasl=PLAIN")
		for range 2 {
			if _, err := p.ReadLine(); err != nil {
				return err
			}
			if err := p.PrintfLine(":server CAP * ACK :message-tags echo-message sasl"); err != nil {
				return err
			}
			break
		}
		if _, err := p.ReadLine(); err != nil {
			return err
		}
		_ = p.PrintfLine("AUTHENTICATE +")
		if _, err := p.ReadLine(); err != nil {
			return err
		}
		_ = p.PrintfLine(":server 904 tester :denied")
		_, _ = p.ReadLine()
		return nil
	})
	_, err := ConnectIRCWithOptions(context.Background(), "ircs://"+ircEndpoint, "tester", IRCOptions{Auth: Credentials{"tester", "pw-irc"}, RootCAs: roots}, nil, nil, nil)
	want := "IRC authentication rejected (904): check the IRC username and password settings"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}

	nntpEndpoint := transcriptServer(t, cert, func(p *textproto.Conn) error {
		_ = p.PrintfLine("200 ready")
		if _, err := p.ReadLine(); err != nil {
			return err
		}
		_ = p.PrintfLine("500 legacy server")
		if _, err := p.ReadLine(); err != nil {
			return err
		}
		_ = p.PrintfLine("381 password")
		if _, err := p.ReadLine(); err != nil {
			return err
		}
		return p.PrintfLine("481 denied")
	})
	_, err = (NNTP{Endpoint: "nntps://" + nntpEndpoint, Auth: Credentials{"reader", "pw-nntp"}, RootCAs: roots}).Articles(context.Background())
	want = "NNTP authentication rejected (481): check the NNTP username and password settings"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}
