package wire

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
)

func testCertificate(t *testing.T, wrongHost, expired bool) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Spindle test CA"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ = x509.ParseCertificate(caDER)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if wrongHost {
		leaf.IPAddresses = nil
		leaf.DNSNames = []string{"other.example.invalid"}
	}
	if expired {
		leaf.NotAfter = now.Add(-time.Minute)
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	return tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: key}, roots
}

func transcriptServer(t *testing.T, cert tls.Certificate, serve func(*textproto.Conn) error) string {
	t.Helper()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		done <- serve(textproto.NewConn(c))
	}()
	t.Cleanup(func() {
		_ = l.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return l.Addr().String()
}

func expectLine(p *textproto.Conn, want string) error {
	got, err := p.ReadLine()
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("unexpected command (expected %s)", strings.Fields(want)[0])
	}
	return nil
}

func TestIRCSASLMultiLineCapabilitiesAndChunkBoundary(t *testing.T) {
	cert, roots := testCertificate(t, false, false)
	password := strings.Repeat("p", 297) // 300 bytes with PLAIN separators => exactly 400 encoded bytes.
	endpoint := transcriptServer(t, cert, func(p *textproto.Conn) error {
		for _, line := range []string{"CAP LS 302", "NICK tester", "USER tester 0 * :Spindle client"} {
			if err := expectLine(p, line); err != nil {
				return err
			}
		}
		_ = p.PrintfLine(":server CAP * LS * :message-tags")
		_ = p.PrintfLine(":server CAP * LS :echo-message sasl=EXTERNAL,PLAIN")
		if err := expectLine(p, "CAP REQ :message-tags echo-message sasl"); err != nil {
			return err
		}
		_ = p.PrintfLine(":server CAP * ACK :message-tags echo-message sasl")
		if err := expectLine(p, "AUTHENTICATE PLAIN"); err != nil {
			return err
		}
		_ = p.PrintfLine("AUTHENTICATE +")
		if err := expectLine(p, "AUTHENTICATE "+base64.StdEncoding.EncodeToString([]byte("\x00u\x00"+password))); err != nil {
			return err
		}
		if err := expectLine(p, "AUTHENTICATE +"); err != nil {
			return err
		}
		_ = p.PrintfLine(":server 903 tester :SASL successful")
		if err := expectLine(p, "CAP END"); err != nil {
			return err
		}
		_ = p.PrintfLine(":server 001 tester :Welcome")
		if err := expectLine(p, "JOIN "+domain.Channel); err != nil {
			return err
		}
		_ = p.PrintfLine(":server 366 tester %s :End of names", domain.Channel)
		line, err := p.ReadLine()
		if err != nil {
			return err
		}
		m, err := ParseIRC(line)
		if err != nil || m.Command != "PRIVMSG" {
			return errors.New("expected message after authentication")
		}
		_ = p.PrintfLine("@msgid=Opaque+/ID=;+spindle.local/request=%s :tester!u@host PRIVMSG %s :%s", m.Tags["+spindle.local/request"], domain.Channel, m.Params[1])
		_, _ = p.ReadLine() // Keep connection open until the test closes it.
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var traces []string
	c, err := ConnectIRCWithOptions(ctx, "ircs://"+endpoint, "tester", IRCOptions{Auth: Credentials{"u", password}, RootCAs: roots}, func(_, _, detail string) { traces = append(traces, detail) }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Send(ctx, "authenticated message", "test", "sasl-request-1")
	c.Close()
	if err != nil || got.ID != "Opaque+/ID=" {
		t.Fatalf("receipt: %+v, %v", got, err)
	}
	if strings.Contains(strings.Join(traces, "\n"), password) {
		t.Fatal("password leaked into trace")
	}
}

func TestNNTPAuthenticationReaderModeAndReadOnlyGreeting(t *testing.T) {
	cert, roots := testCertificate(t, false, false)
	endpoint := transcriptServer(t, cert, func(p *textproto.Conn) error {
		_ = p.PrintfLine("201 authenticate to read")
		if err := expectLine(p, "CAPABILITIES"); err != nil {
			return err
		}
		_ = p.PrintfLine("480 authentication required")
		if err := expectLine(p, "AUTHINFO USER reader"); err != nil {
			return err
		}
		_ = p.PrintfLine("381 password required")
		if err := expectLine(p, "AUTHINFO PASS secret"); err != nil {
			return err
		}
		_ = p.PrintfLine("281 authenticated")
		if err := expectLine(p, "CAPABILITIES"); err != nil {
			return err
		}
		_ = p.PrintfLine("101 capabilities")
		_ = p.PrintfLine("VERSION 2\r\nMODE-READER\r\n.")
		if err := expectLine(p, "MODE READER"); err != nil {
			return err
		}
		_ = p.PrintfLine("201 reader mode")
		if err := expectLine(p, "CAPABILITIES"); err != nil {
			return err
		}
		_ = p.PrintfLine("101 capabilities")
		_ = p.PrintfLine("VERSION 2\r\nREADER\r\nOVER\r\n.")
		if err := expectLine(p, "GROUP "+domain.Group); err != nil {
			return err
		}
		return p.PrintfLine("211 0 0 0 %s", domain.Group)
	})
	n := NNTP{Endpoint: "nntps://" + endpoint, Auth: Credentials{"reader", "secret"}, RootCAs: roots}
	if articles, err := n.Articles(context.Background()); err != nil || len(articles) != 0 {
		t.Fatalf("read: %v %v", articles, err)
	}
}

func TestIRCSASLFailureStopsRegistration(t *testing.T) {
	cert, roots := testCertificate(t, false, false)
	endpoint := transcriptServer(t, cert, func(p *textproto.Conn) error {
		for range 3 {
			if _, err := p.ReadLine(); err != nil {
				return err
			}
		}
		_ = p.PrintfLine(":server CAP * LS :message-tags echo-message sasl=PLAIN")
		if err := expectLine(p, "CAP REQ :message-tags echo-message sasl"); err != nil {
			return err
		}
		_ = p.PrintfLine(":server CAP * ACK :message-tags echo-message sasl")
		if err := expectLine(p, "AUTHENTICATE PLAIN"); err != nil {
			return err
		}
		_ = p.PrintfLine("AUTHENTICATE +")
		if _, err := p.ReadLine(); err != nil {
			return err
		}
		_ = p.PrintfLine(":server 904 tester :private-password rejected")
		if line, err := p.ReadLine(); err == nil {
			return fmt.Errorf("client continued after rejected authentication: %q", line)
		}
		return nil
	})
	c, err := ConnectIRCWithOptions(context.Background(), "ircs://"+endpoint, "tester", IRCOptions{Auth: Credentials{"tester", "private-password"}, RootCAs: roots}, nil, nil, nil)
	if c != nil {
		c.Close()
		t.Fatal("connection returned despite authentication failure")
	}
	if err == nil || !strings.Contains(err.Error(), "904") || strings.Contains(err.Error(), "private-password") {
		t.Fatalf("unsafe or missing failure: %v", err)
	}
}

func TestAuthenticationRejectionDoesNotExposeSecrets(t *testing.T) {
	cert, roots := testCertificate(t, false, false)
	endpoint := transcriptServer(t, cert, func(p *textproto.Conn) error {
		_ = p.PrintfLine("200 ready")
		if err := expectLine(p, "CAPABILITIES"); err != nil {
			return err
		}
		_ = p.PrintfLine("500 legacy server")
		if err := expectLine(p, "AUTHINFO USER reader"); err != nil {
			return err
		}
		_ = p.PrintfLine("381 password")
		if err := expectLine(p, "AUTHINFO PASS private-value"); err != nil {
			return err
		}
		return p.PrintfLine("481 private-value was rejected")
	})
	_, err := (NNTP{Endpoint: "nntps://" + endpoint, Auth: Credentials{"reader", "private-value"}, RootCAs: roots}).Articles(context.Background())
	if err == nil || !strings.Contains(err.Error(), "481") || strings.Contains(err.Error(), "private-value") {
		t.Fatalf("unsafe or missing failure: %v", err)
	}
	for _, ep := range []string{"irc://127.0.0.1:1", "nntp://127.0.0.1:1"} {
		if err := (Credentials{"user", "secret"}).validate(ep); err == nil {
			t.Fatal("passwords allowed over plaintext")
		}
	}
}

func TestTLSRejectsUntrustedWrongHostAndExpiredCertificates(t *testing.T) {
	for _, test := range []struct {
		name                      string
		wrong, expired, untrusted bool
	}{
		{"untrusted", false, false, true}, {"wrong-host", true, false, false}, {"expired", false, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			cert, roots := testCertificate(t, test.wrong, test.expired)
			endpoint := transcriptServer(t, cert, func(p *textproto.Conn) error { _, _ = p.ReadLine(); return nil })
			if test.untrusted {
				roots = x509.NewCertPool()
			}
			c, err := dial(context.Background(), "ircs://"+endpoint, roots)
			if c != nil {
				_ = c.Close()
			}
			if err == nil {
				t.Fatal("invalid certificate accepted")
			}
		})
	}
}
