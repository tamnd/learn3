package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	_ "github.com/tamnd/learn3/db/postgres" // postgres:// in --database
	_ "github.com/tamnd/learn3/db/sqlite"   // sqlite: in --database
	"github.com/tamnd/learn3/full"
)

type settings struct {
	listen   string
	data     string
	database string
	log      string

	name     string
	signUp   string
	insecure bool
	proxies  []netip.Prefix
}

// settingsFrom reads the flags. The environment gives the default of each flag. A command adds its own flags with more.
func settingsFrom(command string, args []string, env func(string) string, stderr io.Writer, more ...func(*flag.FlagSet)) (settings, error) {
	var s settings
	var proxies string
	fs := flag.NewFlagSet("learn3 "+command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	add := func(p *string, name, value, text string) {
		if v := env("LEARN3_" + strings.ToUpper(name)); v != "" {
			value = v
		}
		fs.StringVar(p, name, value, text)
	}
	add(&s.data, "data", "data", "the `folder` for all files of learn3")
	add(&s.database, "database", "sqlite:learn3.db", "the `address` of the database, as sqlite:learn3.db in the data folder or postgres://user@host/name")
	if command == "serve" {
		add(&s.listen, "listen", "127.0.0.1:4330", "the `address` for HTTP")
		add(&s.log, "log", "text", "the `form` of the log, text or json")
		add(&s.name, "name", "learn3", "the `name` of the site")
		add(&s.signUp, "signup", string(account.Invite), "`who` can make an account: invite, open or closed")
		add(&proxies, "proxies", "", "the `addresses` of the proxies in front of the server, with commas between them")
		insecure, _ := strconv.ParseBool(env("LEARN3_INSECURE"))
		fs.BoolVar(&s.insecure, "insecure", insecure, "let people sign in over plain HTTP, for a test on your own computer")
	}
	for _, f := range more {
		f(fs)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return s, err
		}
		return s, errUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "learn3 %s: %q is not a setting\n", command, fs.Arg(0))
		return s, errUsage
	}
	if command != "serve" {
		return s, nil
	}
	if s.log != "text" && s.log != "json" {
		fmt.Fprintf(stderr, "learn3 serve: --log is text or json, not %q\n", s.log)
		return s, errUsage
	}
	if !slices.Contains([]account.SignUpMode{account.Invite, account.Open, account.Closed}, account.SignUpMode(s.signUp)) {
		fmt.Fprintf(stderr, "learn3 serve: --signup is invite, open or closed, not %q\n", s.signUp)
		return s, errUsage
	}
	for text := range strings.FieldsFuncSeq(proxies, func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := prefix(text)
		if err != nil {
			fmt.Fprintf(stderr, "learn3 serve: --proxies has %q, which is not an address\n", text)
			return s, errUsage
		}
		s.proxies = append(s.proxies, p)
	}
	return s, nil
}

// prefix reads an address, as 10.0.0.2, or a network, as 10.0.0.0/8.
func prefix(text string) (netip.Prefix, error) {
	if strings.Contains(text, "/") {
		return netip.ParsePrefix(text)
	}
	a, err := netip.ParseAddr(text)
	if err != nil {
		return netip.Prefix{}, err
	}
	return a.Prefix(a.BitLen())
}

// site is the app with what the caller closes at the end.
type site struct {
	*full.Site
	db    *db.DB
	files *blob.Folder
}

func (s *site) Close() error { return errors.Join(s.db.Close(), s.files.Close()) }

// open makes the site. The caller closes it.
func open(ctx context.Context, s settings, log *slog.Logger) (_ *site, err error) {
	if err := os.MkdirAll(s.data, 0o700); err != nil {
		return nil, err
	}
	addr := s.database
	if name, ok := strings.CutPrefix(addr, "sqlite:"); ok && !filepath.IsAbs(name) {
		addr = "sqlite:" + filepath.ToSlash(filepath.Join(s.data, name))
	}
	files, err := blob.NewFolder(filepath.Join(s.data, "files"))
	if err != nil {
		return nil, err
	}
	d, err := db.Open(ctx, addr)
	if err != nil {
		files.Close()
		return nil, err
	}
	out := &site{db: d, files: files}
	out.Site, err = full.New(full.Options{
		DB: d, Files: files, Log: log, Version: versionText(), Name: s.name,
		SignUp: account.SignUpMode(s.signUp), Insecure: s.insecure, Proxies: s.proxies,
	})
	if err != nil {
		out.Close()
		return nil, err
	}
	return out, nil
}

func migrate(ctx context.Context, s settings, stdout io.Writer) error {
	site, err := open(ctx, s, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer site.Close()
	list, err := site.App.Migrate(ctx)
	for _, m := range list {
		fmt.Fprintf(stdout, "%s %s\n", m.Feature, m.Name)
	}
	if err == nil {
		fmt.Fprintf(stdout, "%d migrations ran\n", len(list))
	}
	return err
}

func newLog(form string, w io.Writer) *slog.Logger {
	if form == "json" {
		return slog.New(slog.NewJSONHandler(w, nil))
	}
	return slog.New(slog.NewTextHandler(w, nil))
}

// serve runs the server until the context ends. Then it takes no new requests and gives the open ones 20 seconds.
func serve(ctx context.Context, s settings, stderr io.Writer) error {
	log := newLog(s.log, stderr)
	site, err := open(ctx, s, log)
	if err != nil {
		return err
	}
	defer site.Close()
	app := site.App
	if err := app.Ready(ctx); err != nil {
		return fmt.Errorf("%w. Run learn3 migrate with the same settings", err)
	}
	l, err := new(net.ListenConfig).Listen(ctx, "tcp", s.listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           handler(app),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("learn3 is ready", "address", "http://"+l.Addr().String(), "version", versionText())

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	worker := make(chan error, 1)
	go func() { defer cancel(); worker <- app.Run(ctx) }()
	served := make(chan error, 1)
	go func() { defer cancel(); served <- srv.Serve(l) }()

	<-ctx.Done()
	log.Info("learn3 stops")
	end, stop := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer stop()
	errStop := srv.Shutdown(end)
	errServe, errWork := <-served, <-worker
	if errors.Is(errServe, http.ErrServerClosed) {
		errServe = nil
	}
	if errors.Is(errWork, context.Canceled) {
		errWork = nil
	}
	return errors.Join(errStop, errServe, errWork)
}

// handler adds the two addresses for the machine that watches the server: /healthz says that the process lives, and /readyz says that it can work.
func handler(app *learn3.App) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", app.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := app.Ready(r.Context()); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	return mux
}
