// Test-only gateway with isolated fictional protocol fixtures. By default it
// is the hosted HTTPS gateway. With -plain it is the loopback HTTP demo
// gateway, which browser tests use when they need a gateway they can stop and
// start again on the same address (-addr) and data folder (-data), or a short
// viewing-link lifetime.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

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
	plain := flag.Bool("plain", false, "serve the loopback HTTP demo gateway instead of hosted HTTPS")
	addr := flag.String("addr", "", "listen address (default: a free loopback port)")
	linkTTL := flag.Duration("link-ttl", 0, "test-only viewing-link lifetime (default: 30 minutes)")
	dataDir := flag.String("data", "", "data folder to keep between runs (default: a temporary folder removed on exit)")
	flag.Parse()
	data := *dataDir
	if data == "" {
		var err error
		data, err = os.MkdirTemp("", "spindle-hosted-browser-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(data)
	}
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
	if err := lab.Seed(ctx, irc.Endpoint()); err != nil {
		return err
	}
	server := httptest.NewUnstartedServer(nil)
	if *addr != "" {
		listener, err := net.Listen("tcp", *addr)
		if err != nil {
			server.Close()
			return err
		}
		server.Listener.Close()
		server.Listener = listener
	}
	owner := domain.NewID() + domain.NewID()
	config := web.Config{SharesPath: filepath.Join(data, "shares.json"), ShareLinkTTL: *linkTTL}
	if !*plain {
		config.PublicURL, config.OwnerToken, config.SessionsPath = "https://"+server.Listener.Addr().String(), owner, filepath.Join(data, "sessions.json")
	}
	server.Config.Handler, err = web.NewHandler(w, config)
	if err != nil {
		server.Close()
		return err
	}
	if *plain {
		server.Start()
		owner = ""
	} else {
		server.StartTLS()
	}
	defer server.Close()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]string{"url": server.URL + "/app", "token": owner}); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}
