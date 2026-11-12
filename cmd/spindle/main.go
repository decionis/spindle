package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/media"
	"spindle.local/spindle/internal/tui"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "spindle:", err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	switch args[0] {
	case "demo", "serve":
		return serve(args[0], args[1:])
	case "tui":
		f := flag.NewFlagSet("tui", flag.ContinueOnError)
		base := f.String("url", "http://127.0.0.1:7331", "workspace URL")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return tui.Run(*base)
	case "ascii":
		f := flag.NewFlagSet("ascii", flag.ContinueOnError)
		width := f.Int("width", 60, "output columns (8-160)")
		plain := f.Bool("plain", false, "ASCII without terminal color")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return errors.New("usage: spindle ascii [--width 60] [--plain] image.png")
		}
		file, err := os.Open(f.Arg(0))
		if err != nil {
			return err
		}
		defer file.Close()
		out, err := media.Render(file, *width, !*plain && os.Getenv("NO_COLOR") == "")
		if err == nil {
			fmt.Print(out)
		}
		return err
	case "snapshot", "export":
		f := flag.NewFlagSet(args[0], flag.ContinueOnError)
		base := f.String("url", "http://127.0.0.1:7331", "workspace URL")
		id := f.String("id", "", "decision Message-ID for export")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		path := "/api/state"
		if args[0] == "export" {
			if *id == "" {
				return errors.New("export requires --id")
			}
			path = "/api/export?id=" + url.QueryEscape(*id)
		}
		client := http.Client{Timeout: 10 * time.Second}
		r, err := client.Get(strings.TrimRight(*base, "/") + path)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("workspace returned %s", r.Status)
		}
		_, err = io.Copy(os.Stdout, r.Body)
		return err
	case "version":
		fmt.Println("Spindle 0.1.0 · Kiroween 2026 local prototype")
		return nil
	case "help", "--help", "-h":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}
func usage() {
	fmt.Print("Spindle — a second life for developer conversations.\n\n  spindle demo [--tui]    Run a self-contained local IRC + NNTP workspace\n  spindle tui            Open the terminal UI for a running workspace\n  spindle serve          Connect the gateway to supplied IRC + NNTP endpoints\n  spindle snapshot       Print the current workspace as JSON\n  spindle export --id ID Export a decision thread as Markdown\n  spindle ascii IMAGE    Render a local PNG, JPEG, or first GIF frame\n\nUse a command's --help flag for its options.\n")
}

func serve(mode string, args []string) error {
	f := flag.NewFlagSet(mode, flag.ContinueOnError)
	addr := f.String("addr", "127.0.0.1:7331", "loopback HTTP address")
	data := f.String("data", ".spindle", "private local data directory")
	terminal := f.Bool("tui", false, "open the terminal UI")
	ircEndpoint := f.String("irc", "", "IRC endpoint (ircs://host:port for remote)")
	newsEndpoint := f.String("nntp", "", "NNTP endpoint (nntps://host:port for remote)")
	nick := f.String("nick", "you", "IRC nickname")
	workspaceID := f.String("workspace-id", "spindle-local", "stable workspace identity")
	ircUser := f.String("irc-user", "", "SASL account; password from SPINDLE_IRC_PASSWORD")
	newsUser := f.String("nntp-user", "", "NNTP account; password from SPINDLE_NNTP_PASSWORD")
	caFile := f.String("ca-cert", "", "PEM CA certificate to add to system trust for IRC/NNTP")
	if err := f.Parse(args); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("this local prototype must bind a numeric loopback address")
	}
	if mode == "serve" && (*ircEndpoint == "" || *newsEndpoint == "") {
		return errors.New("serve requires --irc and --nntp")
	}
	var roots *x509.CertPool
	if *caFile != "" {
		pem, err := os.ReadFile(*caFile)
		if err != nil {
			return err
		}
		roots, err = x509.SystemCertPool()
		if err != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return errors.New("ca-cert contains no CA certificates")
		}
	}
	ircAuth := wire.Credentials{Username: *ircUser}
	newsAuth := wire.Credentials{Username: *newsUser}
	if *ircUser != "" {
		ircAuth.Password = os.Getenv("SPINDLE_IRC_PASSWORD")
	}
	if *newsUser != "" {
		newsAuth.Password = os.Getenv("SPINDLE_NNTP_PASSWORD")
	}
	if err := os.MkdirAll(*data, 0700); err != nil {
		return err
	}
	unlock, err := lockDirectory(*data)
	if err != nil {
		return err
	}
	defer unlock()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if mode == "demo" {
		irc, err := lab.StartIRC()
		if err != nil {
			return err
		}
		defer irc.Close()
		news, err := lab.StartNews(filepath.Join(*data, "news.json"))
		if err != nil {
			return err
		}
		defer news.Close()
		*ircEndpoint, *newsEndpoint = irc.Endpoint(), news.Endpoint()
	}
	w, err := workspace.Open(ctx, workspace.Config{WorkspaceID: *workspaceID, IRC: *ircEndpoint, NNTP: *newsEndpoint, Nick: *nick, Cache: filepath.Join(*data, "workspace.json"), Store: filepath.Join(*data, "outbox.db"), Lab: mode == "demo", IRCAuth: ircAuth, NNTPAuth: newsAuth, RootCAs: roots})
	if err != nil {
		return err
	}
	defer w.Close()
	if mode == "demo" && len(w.Snapshot().Messages) == 0 {
		seedCtx, stop := context.WithTimeout(ctx, 10*time.Second)
		err := lab.Seed(seedCtx, *ircEndpoint)
		stop()
		if err != nil {
			return err
		}
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	base := "http://" + listener.Addr().String()
	server := http.Server{Handler: web.Handler(w), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 * 1024}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()
	defer server.Close()
	details := map[string]string{"workspace": base + "/app", "website": base, "irc": *ircEndpoint, "nntp": *newsEndpoint, "data": *data}
	record, _ := json.MarshalIndent(details, "", "  ")
	fmt.Printf("Spindle is running. %s\n%s\n\nCtrl+C to stop.\n", map[bool]string{true: "Local protocol lab; fictional sample conversations.", false: "Gateway using supplied endpoints."}[mode == "demo"], record)
	if *terminal {
		return tui.Run(base)
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
