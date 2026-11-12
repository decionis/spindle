// Test-only HTTPS gateway with isolated fictional protocol fixtures.
package main

import (
	"context"
	"encoding/json"
	"fmt"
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
	data, err := os.MkdirTemp("", "spindle-hosted-browser-")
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
	if err := lab.Seed(ctx, irc.Endpoint()); err != nil {
		return err
	}
	server := httptest.NewUnstartedServer(nil)
	owner := domain.NewID() + domain.NewID()
	server.Config.Handler, err = web.NewHandler(w, web.Config{PublicURL: "https://" + server.Listener.Addr().String(), OwnerToken: owner, SessionsPath: filepath.Join(data, "sessions.json")})
	if err != nil {
		server.Close()
		return err
	}
	server.StartTLS()
	defer server.Close()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]string{"url": server.URL + "/app", "token": owner}); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}
