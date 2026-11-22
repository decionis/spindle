package main

import (
	"context"
	"crypto/tls"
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
	"text/tabwriter"
	"time"

	"spindle.local/spindle/internal/client"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/media"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/telegram"
	"spindle.local/spindle/internal/tui"
	"spindle.local/spindle/internal/web"
	"spindle.local/spindle/internal/wire"
	"spindle.local/spindle/internal/workspace"
)

// Set at release time with -ldflags "-X main.version=... -X main.commit=... -X main.date=...".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	os.Exit(exitCode(os.Args[1:], os.Stdout, os.Stderr))
}

// usageError is a mistake in how the command line was written. It exits 2.
// printed is true when the flag package has already shown the message.
type usageError struct {
	err     error
	printed bool
}

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

// parseFlags parses a flag set. The flag package has already printed a bad
// flag's message and the options, so that error is marked printed. Help is
// returned as flag.ErrHelp for exitCode to treat as success.
func parseFlags(f *flag.FlagSet, args []string) error {
	err := f.Parse(args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return err
	}
	return &usageError{err: err, printed: true}
}

// exitCode runs one command line and returns the process exit code: 0 for
// success and for --help, 2 for a command line that cannot be understood, and
// 1 for any other failure.
func exitCode(args []string, stdout, stderr io.Writer) int {
	err := runTo(stdout, args)
	var u *usageError
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &u):
		if !u.printed {
			fmt.Fprintln(stderr, "spindle:", err)
			fmt.Fprintln(stderr, "Run spindle --help for commands.")
		}
		return 2
	}
	fmt.Fprintln(stderr, "spindle:", err)
	return 1
}
func run(args []string) error { return runTo(os.Stdout, args) }

// runTo runs a command; usage text goes to stdout.
func runTo(stdout io.Writer, args []string) error {
	if len(args) == 0 {
		usage(stdout)
		return nil
	}
	switch args[0] {
	case "demo", "serve":
		return serve(args[0], args[1:])
	case "tui":
		f := flag.NewFlagSet("tui", flag.ContinueOnError)
		base := f.String("url", "http://127.0.0.1:7331", "workspace URL")
		drafts := f.String("drafts", "", "private terminal draft file (default: per-workspace user cache)")
		if err := parseFlags(f, args[1:]); err != nil {
			return err
		}
		if err := requireTerminal(stdioFunc()); err != nil {
			return err
		}
		return tui.RunWithDrafts(*base, *drafts)
	case "recover":
		f := flag.NewFlagSet("recover", flag.ContinueOnError)
		base := f.String("url", "http://127.0.0.1:7331", "workspace URL")
		id := f.String("id", "", "original operation ID")
		file := f.String("file", "", "completed original-article JSON template")
		if err := parseFlags(f, args[1:]); err != nil {
			return err
		}
		if *id == "" || *file == "" {
			return errors.New("recover requires --id and --file; download the template from browser recovery details")
		}
		input, err := os.Open(*file)
		if err != nil {
			return err
		}
		defer input.Close()
		var draft workspace.LegacyDraft
		if err := json.NewDecoder(io.LimitReader(input, 128*1024)).Decode(&draft); err != nil {
			return err
		}
		body, err := json.Marshal(map[string]any{"operation_id": *id, "draft": draft})
		if err != nil {
			return err
		}
		httpClient, err := client.New(*base)
		if err != nil {
			return err
		}
		r, err := http.NewRequest("POST", strings.TrimRight(*base, "/")+"/api/operations/recover", strings.NewReader(string(body)))
		if err != nil {
			return err
		}
		r.Header.Set("Content-Type", "application/json")
		response, err := httpClient.Do(r)
		if err != nil {
			return explainUnreachable(*base, err)
		}
		defer response.Body.Close()
		if response.StatusCode >= 400 {
			return fmt.Errorf("recovery rejected (%s); original content and hash must match", response.Status)
		}
		_, err = io.Copy(os.Stdout, response.Body)
		return err
	case "record":
		return runRecord(osStdio(), args[1:])
	case "share":
		return runShare(osStdio(), args[1:])
	case "play":
		return runPlay(osStdio(), args[1:])
	case "ascii":
		f := flag.NewFlagSet("ascii", flag.ContinueOnError)
		width := f.Int("width", 60, "output columns (8-160)")
		height := f.Int("height", 24, "maximum output rows (1-100)")
		renderer := f.String("renderer", "builtin", "builtin or optional chafa (ASCII)")
		plain := f.Bool("plain", false, "ASCII without terminal color")
		if err := parseFlags(f, args[1:]); err != nil {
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
		mode := "ascii"
		if !*plain && os.Getenv("NO_COLOR") == "" {
			mode = "truecolor"
		}
		out, err := media.RenderLocal(context.Background(), file, media.Options{Width: *width, Height: *height, Mode: mode}, *renderer)
		if err == nil {
			fmt.Print(out)
		}
		return err
	case "snapshot", "export":
		f := flag.NewFlagSet(args[0], flag.ContinueOnError)
		base := f.String("url", "http://127.0.0.1:7331", "workspace URL")
		id := f.String("id", "", "decision Message-ID for export")
		if err := parseFlags(f, args[1:]); err != nil {
			return err
		}
		path := "/api/state"
		if args[0] == "export" {
			if *id == "" {
				return errors.New("export requires --id")
			}
			path = "/api/export?id=" + url.QueryEscape(*id)
		}
		httpClient, err := client.New(*base)
		if err != nil {
			return err
		}
		r, err := httpClient.Get(strings.TrimRight(*base, "/") + path)
		if err != nil {
			return explainUnreachable(*base, err)
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("workspace returned %s", r.Status)
		}
		_, err = io.Copy(os.Stdout, r.Body)
		return err
	case "migrate":
		return migrate(args[1:])
	case "version":
		fmt.Printf("Spindle %s (%s, %s)\n", version, commit, date)
		return nil
	case "help", "--help", "-h":
		usage(stdout)
		return nil
	default:
		return &usageError{err: fmt.Errorf("unknown command %q", args[0])}
	}
}

// usage writes the command list, with the descriptions in one column.
func usage(w io.Writer) {
	fmt.Fprint(w, "Spindle — a second life for developer conversations.\n\n")
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, row := range [][2]string{
		{"spindle demo [--tui]", "Run a self-contained local IRC + NNTP workspace"},
		{"spindle demo --open", "Run the demo and open the browser workspace"},
		{"spindle demo --sample retry|cache", "Run the demo with a longer fictional discussion (developer study)"},
		{"spindle tui", "Open the terminal UI for a running workspace"},
		{"spindle serve", "Connect the gateway to supplied IRC + NNTP endpoints"},
		{"spindle snapshot", "Print the current workspace as JSON"},
		{"spindle export --id ID", "Export a decision thread as Markdown"},
		{"spindle recover", "Re-send an unsure decision with --id and --file"},
		{"spindle ascii IMAGE", "Render a local PNG, JPEG, or first GIF frame"},
		{"spindle record -- CMD", "Record a terminal command (Ctrl+] stops) and upload it privately"},
		{"spindle share -- CMD", "Share a terminal command live and read-only (Ctrl+] stops); not recorded"},
		{"spindle play ID|--file", "Play a terminal recording; --text for plain text"},
		{"spindle migrate --data DIR", "Upgrade the SQLite outbox in DIR, report the schema, and exit"},
		{"spindle version", "Print the version"},
	} {
		fmt.Fprintf(t, "  %s\t%s\n", row[0], row[1])
	}
	t.Flush()
	fmt.Fprint(w, "\nUse a command's --help flag for its options.\n")
}

// migrate opens the outbox in --data, which applies any pending schema
// upgrades, checks the result and exits. It starts no servers. It refuses to
// run while a gateway holds the data directory, and it creates nothing when
// there is no database yet (the first deploy).
func migrate(args []string) error {
	f := flag.NewFlagSet("migrate", flag.ContinueOnError)
	data := f.String("data", "", "data directory holding outbox.db (required)")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if *data == "" {
		return errors.New("migrate requires --data DIR")
	}
	path := filepath.Join(*data, "outbox.db")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		fmt.Println("migrate: no database yet; nothing to migrate")
		return nil
	} else if err != nil {
		return err
	}
	unlock, err := lockDirectory(*data)
	if err != nil {
		return err
	}
	defer unlock()
	s, err := store.Open(path)
	if err != nil {
		return err
	}
	defer s.Close()
	report, err := s.SchemaCheck()
	if err != nil {
		return err
	}
	fmt.Printf("migrate: schema ok, %d tables, integrity %s\n", report.Tables, report.Integrity)
	return nil
}

func serve(mode string, args []string) error {
	f := flag.NewFlagSet(mode, flag.ContinueOnError)
	// Flags that only make sense with real endpoints are registered for serve
	// only, so `spindle demo --help` lists what demo actually accepts.
	serveString := func(name, value, usage string) *string {
		if mode == "serve" {
			return f.String(name, value, usage)
		}
		return &value
	}
	addr := f.String("addr", "127.0.0.1:7331", "gateway listen address; use 127.0.0.1:0 for any free port")
	data := f.String("data", "", "private data directory (default: "+defaultDataHint(mode)+")")
	terminal := f.Bool("tui", false, "open the terminal UI")
	openBrowser := f.Bool("open", false, "open the workspace in your web browser")
	ircEndpoint := serveString("irc", "", "IRC endpoint (ircs://host:port for remote)")
	ircNetwork := serveString("irc-network", "", "stable IRC network identity (defaults to endpoint; retain across address changes)")
	newsEndpoint := serveString("nntp", "", "NNTP endpoint (nntps://host:port for remote)")
	sample := ""
	if mode == "demo" {
		f.StringVar(&sample, "sample", "", "load a fictional study discussion ("+strings.Join(lab.SampleNames(), " or ")+") into its own data folder, demo-sample-NAME; to start over pass a fresh --data")
	}
	nick := f.String("nick", "you", "IRC nickname")
	workspaceID := f.String("workspace-id", "spindle-local", "stable workspace identity")
	ircUser := serveString("irc-user", "", "SASL account; password from SPINDLE_IRC_PASSWORD")
	newsUser := serveString("nntp-user", "", "NNTP account; password from SPINDLE_NNTP_PASSWORD")
	caFile := serveString("ca-cert", "", "PEM CA certificate to add to system trust for IRC/NNTP")
	publicURL := serveString("public-url", "", "explicit HTTPS origin for hosted owner/device sessions")
	tlsCert := serveString("tls-cert", "", "HTTPS certificate chain PEM")
	tlsKey := serveString("tls-key", "", "HTTPS private key PEM")
	telegramEnabled := f.Bool("telegram", false, "enable opt-in Telegram pairing using environment credentials")
	telegramConfig := f.String("telegram-config", "", "enable Telegram using a private env-style configuration file")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if err := validateSample(sample); err != nil {
		return err
	}
	if *terminal {
		if err := requireTerminal(stdioFunc()); err != nil {
			return err
		}
	}
	if *data == "" && sample != "" {
		*data = sampleDataDir(sample)
	}
	if *data == "" {
		var notice string
		*data, notice = defaultDataDir(mode, *workspaceID)
		if notice != "" {
			fmt.Fprintln(os.Stderr, notice)
		}
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if *publicURL == "" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("non-loopback binding requires public-url, tls-cert, tls-key and SPINDLE_OWNER_TOKEN")
	}
	var certificate tls.Certificate
	if *publicURL != "" {
		if mode == "demo" {
			return errors.New("demo fixtures stay on loopback; hosted access requires serve")
		}
		if *terminal {
			return errors.New("for a hosted gateway, start spindle tui separately with SPINDLE_ACCESS_TOKEN")
		}
		if *tlsCert == "" || *tlsKey == "" || len(os.Getenv("SPINDLE_OWNER_TOKEN")) < 32 {
			return errors.New("hosted access requires tls-cert, tls-key and SPINDLE_OWNER_TOKEN (at least 32 bytes)")
		}
		certificate, err = tls.LoadX509KeyPair(*tlsCert, *tlsKey)
		if err != nil {
			return err
		}
	} else if *tlsCert != "" || *tlsKey != "" {
		return errors.New("TLS certificates require public-url")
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
	var demoIRC *lab.IRC
	if mode == "demo" {
		irc, err := lab.StartIRC()
		if err != nil {
			return err
		}
		defer irc.Close()
		demoIRC = irc
		news, err := lab.StartNews(filepath.Join(*data, "news.json"))
		if err != nil {
			return err
		}
		defer news.Close()
		*ircEndpoint, *newsEndpoint = irc.Endpoint(), news.Endpoint()
	}
	w, err := workspace.Open(ctx, workspace.Config{WorkspaceID: *workspaceID, NetworkID: *ircNetwork, IRC: *ircEndpoint, NNTP: *newsEndpoint, Nick: *nick, Cache: filepath.Join(*data, "workspace.json"), Store: filepath.Join(*data, "outbox.db"), Lab: mode == "demo", IRCAuth: ircAuth, NNTPAuth: newsAuth, RootCAs: roots})
	if err != nil {
		return err
	}
	defer w.Close()
	var bridge *telegram.Bridge
	if *telegramEnabled || *telegramConfig != "" {
		token, username, err := telegram.ReadConfig(*telegramConfig)
		if err != nil {
			return err
		}
		api, err := telegram.NewAPI(token, "")
		if err != nil {
			return err
		}
		checkCtx, stop := context.WithTimeout(ctx, 10*time.Second)
		bot, err := api.Me(checkCtx)
		stop()
		if err != nil {
			return err
		}
		if username != "" && !strings.EqualFold(username, bot.Username) {
			return errors.New("Telegram bot does not match the configured username")
		}
		bridge, err = telegram.Open(ctx, telegram.Config{API: api, Journal: w, Bot: bot, Thread: w.ProviderThread, Reply: w.TelegramReply, Revoke: w.Revoke})
		if err != nil {
			return err
		}
		bridgeCtx, stopBridge := context.WithCancel(ctx)
		bridgeDone := make(chan struct{})
		go func() { defer close(bridgeDone); bridge.Run(bridgeCtx) }()
		defer func() { stopBridge(); <-bridgeDone }()
	}
	if mode == "demo" {
		seedTimeout := 10 * time.Second
		if sample != "" {
			seedTimeout = 90 * time.Second
		}
		seedCtx, stop := context.WithTimeout(ctx, seedTimeout)
		err := seedDemo(seedCtx, w, demoIRC, *data, sample)
		stop()
		if err != nil {
			return err
		}
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		if isAddrInUse(err) {
			return fmt.Errorf("address %s is already in use, probably by another Spindle. Stop it, or pick another port with --addr 127.0.0.1:0", *addr)
		}
		return err
	}
	base := "http://" + listener.Addr().String()
	if *publicURL != "" {
		base = strings.TrimRight(*publicURL, "/")
	}
	handler, err := web.NewHandler(w, web.Config{PublicURL: *publicURL, OwnerToken: os.Getenv("SPINDLE_OWNER_TOKEN"), SessionsPath: filepath.Join(*data, "sessions.json"), SharesPath: filepath.Join(*data, "shares.json"), Telegram: bridge})
	if err != nil {
		_ = listener.Close()
		return err
	}
	server := http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 * 1024}
	serverErr := make(chan error, 1)
	go func() {
		if *publicURL != "" {
			server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
			serverErr <- server.ServeTLS(listener, "", "")
		} else {
			serverErr <- server.Serve(listener)
		}
	}()
	defer server.Close()
	// Scripts and tests read the "Open the workspace:" line; keep its shape.
	kind := map[bool]string{true: "local demo with fictional sample conversations", false: "gateway using your IRC and NNTP servers"}[mode == "demo"]
	if abs, err := filepath.Abs(*data); err == nil {
		*data = abs
	}
	fmt.Printf("Spindle is running (%s).\n\n  Open the workspace:  %s/app\n  Website:             %s\n  Data folder:         %s\n  IRC:                 %s\n  NNTP:                %s\n\nPress Ctrl+C to stop.\n", kind, base, base, *data, *ircEndpoint, *newsEndpoint)
	if *openBrowser && !*terminal {
		if err := openURL(base + "/app"); err != nil {
			fmt.Fprintln(os.Stderr, "Could not open a browser:", err)
		}
	}
	if *terminal {
		// Share drafts with `spindle tui --url` for the same gateway; move
		// drafts an older release kept in the data folder.
		return tui.RunWithLegacyDrafts(base, filepath.Join(*data, "tui-drafts.json"))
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
