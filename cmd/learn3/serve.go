package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	_ "github.com/tamnd/learn3/db/postgres" // postgres:// in --database
	_ "github.com/tamnd/learn3/db/sqlite"   // sqlite: in --database
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/outside"
	"github.com/tamnd/learn3/webpush"
)

// site is the app with what the caller closes at the end.
type site struct {
	*full.Site
	db    *db.DB
	files *blob.Folder
	mail  *mail.Queue    // nil when the site sends no mail
	push  *webpush.Queue // nil when the site sends no push messages
}

// Close gives the letters and the push messages that wait some seconds to go out.
func (s *site) Close() error {
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	var err error
	if s.mail != nil {
		err = s.mail.Close(ctx)
	}
	if s.push != nil {
		err = errors.Join(err, s.push.Close(ctx))
	}
	return errors.Join(err, s.db.Close(), s.files.Close())
}

// pictures is the folder in the data folder for the pictures of people.
const pictures = "files"

// noLimits switches off the limits of speed. Only the tests that measure or kill a server set it.
var noLimits bool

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
	var pushes webpush.Sender
	if strings.HasPrefix(s.url, "https://") { // browsers take no push messages from another site
		out.push = webpush.NewQueue(webpush.New(s.url), log)
		pushes = out.push
	}
	var key []byte
	if s.url != "" && !s.single {
		if key, err = secretKey(s.in(keyFile)); err != nil {
			out.Close()
			return nil, err
		}
	}
	out.Site, err = full.New(full.Options{
		DB: d, Files: files, Log: log, Version: versionText(), Name: s.name, URL: s.url, Mail: letters, Push: pushes, Key: key, Outside: &outside.Client{Agent: "learn3 (+" + cmp.Or(s.url, "https://github.com/tamnd/learn3") + ")"},
		SignUp: account.SignUpMode(s.signUp), Insecure: s.insecure, Proxies: s.nets, Features: s.parts, Networks: parts(s.networks), Single: s.single, NoLimits: noLimits,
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
	if !s.single {
		if err := ready(ctx, site); err != nil {
			return err
		}
	}
	l, err := new(net.ListenConfig).Listen(ctx, "tcp", s.listen)
	if err != nil {
		return err
	}
	defer l.Close() //nolint:errcheck // the server closes it before
	if s.single {
		if err := prepare(ctx, s, site, l.Addr(), log); err != nil {
			return err
		}
	}
	if err := eraseAgain(ctx, s, site, log); err != nil {
		return fmt.Errorf("the accounts that people deleted: %w", err)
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

// prepare makes the tables and the account for one person who has not run any other command.
func prepare(ctx context.Context, s settings, site *site, at net.Addr, log *slog.Logger) error {
	if a, ok := at.(*net.TCPAddr); !ok || !a.IP.IsLoopback() {
		return fmt.Errorf("--single has no sign-in, so it does not listen on %s, which other computers can reach. Leave --listen out, or use 127.0.0.1", at)
	}
	if site.App.Ready(ctx) != nil {
		// Without the table of the migrations, the database is new. An error of another table does not say this, because it can be the table of a new feature.
		if _, err := site.db.Pending(ctx); err == nil && s.backups != "" {
			name, _, err := s.writeBackup(ctx, site.files)
			if err != nil {
				return fmt.Errorf("the backup before the migrations: %w", err)
			}
			log.Info("backup is ready", "file", name)
		}
		if _, err := site.App.Migrate(ctx); err != nil {
			return err
		}
	}
	_, err := site.Accounts.Sole(ctx)
	switch errs.KindOf(err) {
	case errs.NotFound:
		// Nobody needs the password, because there is no sign-in. "learn3 user password learner" gives a new one.
		_, err = site.Accounts.Add(ctx, "learner", "Learner", rand.Text()+rand.Text(), account.Owner)
	case errs.Conflict:
		err = fmt.Errorf("%w, so start the server without --single", err)
	}
	if err != nil {
		return err
	}
	log.Info("there is no sign-in: each program on this computer has the rights of the only account")
	return nil
}

// ready returns an error when the database needs migrations. A command gives the names of the features that it works with, because a site of learn3 serve --single does not have the tables of all features.
func ready(ctx context.Context, site *site, features ...string) error {
	if err := site.App.Ready(ctx, features...); err != nil {
		return fmt.Errorf("%w. Run learn3 migrate with the same settings", err)
	}
	return nil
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
