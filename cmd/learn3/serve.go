package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	_ "github.com/tamnd/learn3/db/postgres" // postgres:// in --database
	_ "github.com/tamnd/learn3/db/sqlite"   // sqlite: in --database
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/mail"
)

// site is the app with what the caller closes at the end.
type site struct {
	*full.Site
	db    *db.DB
	files *blob.Folder
	mail  *mail.Queue // nil when the site sends no mail
}

// Close gives the letters that wait some seconds to go out.
func (s *site) Close() error {
	var err error
	if s.mail != nil {
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		err = s.mail.Close(ctx)
	}
	return errors.Join(err, s.db.Close(), s.files.Close())
}

// pictures is the folder in the data folder for the pictures of people.
const pictures = "files"

// open makes the site. The caller closes it.
func open(ctx context.Context, s settings, log *slog.Logger) (_ *site, err error) {
	if err := os.MkdirAll(s.data, 0o700); err != nil {
		return nil, err
	}
	files, err := blob.NewFolder(s.in(pictures))
	if err != nil {
		return nil, err
	}
	addr, _ := s.address()
	d, err := db.Open(ctx, addr)
	if err != nil {
		files.Close()
		return nil, err
	}
	out := &site{db: d, files: files}
	var letters mail.Sender // a nil *mail.Queue in it would not be nil
	if s.server != nil {
		out.mail = mail.NewQueue(s.server, log)
		letters = out.mail
	}
	out.Site, err = full.New(full.Options{
		DB: d, Files: files, Log: log, Version: versionText(), Name: s.name, URL: s.url, Mail: letters,
		SignUp: account.SignUpMode(s.signUp), Insecure: s.insecure, Proxies: s.nets,
		More: []learn3.Feature{nightly{s, files, log}},
	})
	if err != nil {
		out.Close()
		return nil, err
	}
	return out, nil
}

func migrate(ctx context.Context, args []string, env func(string) string, stdout, stderr io.Writer) error {
	s, err := settingsFrom("migrate", args, env, stderr)
	if err != nil {
		return err
	}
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
		fmt.Fprintf(stdout, "%s ran\n", count(len(list), "migration"))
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
func serve(ctx context.Context, args []string, env func(string) string, stderr io.Writer) error {
	s, err := settingsFrom("serve", args, env, stderr)
	if err != nil {
		return err
	}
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
