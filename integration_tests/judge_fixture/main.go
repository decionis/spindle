// Test-only hosted HTTPS gateway for running deploy/judge/smoke-share.sh
// without Docker. It starts the lab IRC and NNTP servers (spindle serve only
// takes ircs/nntps endpoints) and serves web.NewHandler in hosted mode over
// TLS with the certificate given on the command line.
//
//	go run ./integration_tests/judge_fixture -cert c.pem -key k.pem -env /tmp/x/env
//
// It writes SPINDLE_HOST and SPINDLE_OWNER_TOKEN to the -env file (mode 600).
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/workspace"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	certFile := flag.String("cert", "", "certificate chain PEM for localhost")
	keyFile := flag.String("key", "", "private key PEM")
	envFile := flag.String("env", "", "where to write SPINDLE_HOST and SPINDLE_OWNER_TOKEN")
	flag.Parse()
	if *certFile == "" || *keyFile == "" || *envFile == "" {
		return fmt.Errorf("-cert, -key and -env are required")
	}
	certificate, err := tls.LoadX509KeyPair(*certFile, *keyFile)
	if err != nil {
		return err
	}
	data, err := os.MkdirTemp("", "spindle-judge-fixture-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(data)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	irc, err := lab.StartIRC()
	if err != nil {
		return err
	}
	defer irc.Close()
	news, err := lab.StartNews(filepath.Join(data, "news.json"))
	if err != nil {
		return err
	}
	defer news.Close()
	w, err := workspace.Open(ctx, workspace.Config{IRC: irc.Endpoint(), NNTP: news.Endpoint(), Nick: "you", Cache: filepath.Join(data, "workspace.json"), Store: filepath.Join(data, "outbox.db"), Lab: true})
	if err != nil {
		return err
	}
	defer w.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host := fmt.Sprintf("localhost:%d", listener.Addr().(*net.TCPAddr).Port)
	owner := domain.NewID() + domain.NewID()
	handler, err := web.NewHandler(w, web.Config{PublicURL: "https://" + host, OwnerToken: owner, SessionsPath: filepath.Join(data, "sessions.json")})
	if err != nil {
		return err
	}
	server := http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}}
	defer server.Close()
	go func() { _ = server.ServeTLS(listener, "", "") }()
	if err := os.WriteFile(*envFile, []byte("SPINDLE_HOST="+host+"\nSPINDLE_OWNER_TOKEN="+owner+"\n"), 0o600); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}
