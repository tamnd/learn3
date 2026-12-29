// Package learn3 joins features into one app.
//
// A feature is one product, as posts or notes. Each one is a package that works by itself. New takes the features that you want and finds out what each of them can do: tables, routes, event readers, jobs, cards for references, and the export and the erasure of the data of a person.
//
//	d, err := db.Open(ctx, "sqlite:learn3.db")
//	app, err := learn3.New(learn3.Config{DB: d}, posts, postapi.New(posts, postapi.Options{}))
//	err = app.Migrate(ctx)
//	go app.Run(ctx)
//	http.ListenAndServe(":4330", app.Handler())
//
// The app does not listen on a port, and it reads no file and no environment variable. The program does that. So you can put the handler of an app into a server that you already have.
package learn3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/once"
	"github.com/tamnd/learn3/ref"
)

// Feature is one product. A type with only a name is a valid feature. The other interfaces of this package are optional, and New looks for each of them.
type Feature interface{ Name() string }

type (
	// Migrator has tables. The files are SQL, and they run under the name of the feature.
	Migrator interface{ Migrations() fs.FS }

	// Router has JSON routes or pages.
	Router interface{ Routes(m *httpx.Mux) }

	// Subscriber reads events.
	Subscriber interface{ Subscribe(b *event.Bus) }

	// Worker has work on a schedule.
	Worker interface{ Jobs() []job.Job }

	// Resolver gives the title and the address for references of its kinds. It leaves out what does not exist and what the viewer may not see.
	Resolver interface {
		Kinds() []ref.Kind
		Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error)
	}

	// Keeper keeps data of people. Each feature with tables must be one. A feature that stores nothing about people does nothing in both methods, and says so in a comment.
	Keeper interface {
		// Export writes everything that the feature has about a person into its folder.
		Export(ctx context.Context, person id.ID, f *archive.Folder) error
		// Erase deletes everything that the feature has about a person. All features do it in one transaction.
		Erase(tx *db.Tx, person id.ID) error
	}
)

// Config has what all features share.
type Config struct {
	DB  *db.DB
	Log *slog.Logger

	// Name and Version are the title and the version in the OpenAPI document.
	Name, Version string

	// HTTP has the settings for all routes, as the sign-in and the error page. Its Log is Log above when it is nil.
	HTTP httpx.Options

	// KeepEvents is how long an event stays after it happened, 90 days when zero.
	KeepEvents time.Duration
}

// Stream is the address of the live signals, for the option Live of the shell.
const Stream = "/api/v1/stream"

// App is a set of features that share one database and one address.
type App struct {
	cfg      Config
	features []Feature
	sets     []db.Set
	bus      *event.Bus
	jobs     *job.Runner
	mux      *httpx.Mux
	cards    map[ref.Kind]Resolver
	handler  http.Handler
	live     *live.Hub
}

// New joins features. It returns an error when two features have the same name, when two of them resolve the same kind of reference, or when a feature has tables and is not a Keeper.
func New(cfg Config, features ...Feature) (*App, error) {
	if cfg.DB == nil {
		return nil, errors.New("learn3: the config has no database")
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.HTTP.Log == nil {
		cfg.HTTP.Log = cfg.Log
	}
	answers := once.Answers{DB: cfg.DB}
	if cfg.HTTP.Answers == nil {
		cfg.HTTP.Answers = answers
	}
	if cfg.KeepEvents == 0 {
		cfg.KeepEvents = 90 * 24 * time.Hour
	}
	if cfg.Name == "" {
		cfg.Name = "learn3"
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.HTTP.Share == nil {
		cfg.HTTP.Share = cfg.DB.Share
	}
	a := &App{
		cfg:      cfg,
		features: features,
		sets:     []db.Set{event.Migrations, job.Migrations, access.Migrations, once.Migrations},
		bus:      event.NewBus(cfg.DB, cfg.Log),
		jobs:     job.NewRunner(cfg.DB, cfg.Log),
		mux:      httpx.New(cfg.HTTP),
		cards:    map[ref.Kind]Resolver{},
		live:     live.NewHub(cfg.DB, live.Options{Log: cfg.Log, Viewer: cfg.HTTP.Authenticate}),
	}
	names := map[string]bool{"event": true, "job": true, "access": true, "once": true}
	for _, f := range features {
		if names[f.Name()] {
			return nil, fmt.Errorf("learn3: the name %q is in use", f.Name())
		}
		names[f.Name()] = true
		if err := a.add(f); err != nil {
			return nil, fmt.Errorf("learn3: %s: %w", f.Name(), err)
		}
	}
	clean := job.Job{Name: "event.clean", When: job.Daily(3, 20), Run: func(ctx context.Context) error {
		_, clean := a.bus.Clean(ctx, time.Now().Add(-cfg.KeepEvents))
		_, forget := a.bus.Forget(ctx, time.Now().AddDate(0, 0, -1))
		return errors.Join(clean, forget)
	}}
	if err := a.jobs.Add(clean, answers.Clean()); err != nil {
		return nil, err
	}
	a.mux.Page("GET /api/v1/openapi.json", func(w http.ResponseWriter, _ *http.Request) error {
		b, err := a.OpenAPI()
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b) // an error here means that the client left
		return nil
	})
	a.mux.Page("GET "+Stream, a.live.Serve, httpx.Member())
	a.handler = a.mux.Handler()
	return a, nil
}

func (a *App) add(f Feature) error {
	if m, ok := f.(Migrator); ok {
		if _, ok := f.(Keeper); !ok {
			return errors.New("it has tables, so it needs the methods Export and Erase")
		}
		a.sets = append(a.sets, db.Set{Feature: f.Name(), FS: m.Migrations()})
	}
	if r, ok := f.(Resolver); ok {
		for _, k := range r.Kinds() {
			if a.cards[k] != nil {
				return fmt.Errorf("another feature already resolves the kind %q", k)
			}
			a.cards[k] = r
		}
	}
	if s, ok := f.(Subscriber); ok {
		s.Subscribe(a.bus)
	}
	if w, ok := f.(Worker); ok {
		if err := a.jobs.Add(w.Jobs()...); err != nil {
			return err
		}
	}
	if r, ok := f.(Router); ok {
		r.Routes(a.mux)
	}
	return nil
}

// Handler returns the handler for all routes of all features.
func (a *App) Handler() http.Handler { return a.handler }

// Scopes returns what an API token can be allowed to do.
func (a *App) Scopes() []string { return a.mux.Scopes() }

// OpenAPI returns the OpenAPI document of all JSON routes.
func (a *App) OpenAPI() ([]byte, error) { return a.mux.OpenAPI(a.cfg.Name, a.cfg.Version) }

// Migrate brings the tables of all features to the state that this version needs, and returns the files that it ran.
func (a *App) Migrate(ctx context.Context) ([]db.Applied, error) {
	return a.cfg.DB.Migrate(ctx, a.sets...)
}

// Ready returns an error when the app cannot do its work, because the database does not answer or a migration has not run. With names, it looks only at the tables of these features and at the ones that all features share.
func (a *App) Ready(ctx context.Context, features ...string) error {
	sets := a.sets
	if len(features) > 0 {
		sets = slices.DeleteFunc(slices.Clone(sets), func(s db.Set) bool {
			return !slices.Contains(features, s.Feature) && slices.ContainsFunc(a.features, func(f Feature) bool { return f.Name() == s.Feature })
		})
	}
	list, err := a.cfg.DB.Pending(ctx, sets...)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return fmt.Errorf("learn3: %d migrations have not run, the first is %s of %s", len(list), list[0].Name, list[0].Feature)
	}
	return nil
}

// Run brings events to their readers, does the jobs and sends live signals to open pages, until the context ends. A program that only answers requests can leave it out when another process on the same database runs it. Then it runs only Live().Run, or its pages get no signals.
func (a *App) Run(ctx context.Context) error {
	if err := a.Ready(ctx); err != nil {
		return err
	}
	// When one of them stops, the others must stop too.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var errBus, errJobs, errLive error
	wg.Go(func() { defer cancel(); errBus = a.bus.Run(ctx) })
	wg.Go(func() { defer cancel(); errJobs = a.jobs.Run(ctx) })
	wg.Go(func() { defer cancel(); errLive = a.live.Run(ctx) })
	wg.Wait()
	if err := errors.Join(notCanceled(errBus), notCanceled(errJobs), notCanceled(errLive)); err != nil {
		return err
	}
	return ctx.Err()
}

func notCanceled(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

// Bus returns the event bus, for a host that looks at its state or repeats failed events.
func (a *App) Bus() *event.Bus { return a.bus }

// Jobs returns the runner of the jobs, for a host that looks at their state.
func (a *App) Jobs() *job.Runner { return a.jobs }

// Live returns the hub with the open streams.
func (a *App) Live() *live.Hub { return a.live }

// Cards returns the titles and addresses of references, for the viewer in the context. A reference that is not in the map does not exist, or the viewer may not see it, or no feature knows its kind. Cards is a ref.Lookup.
func (a *App) Cards(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	groups := map[Resolver][]ref.Ref{}
	seen := map[ref.Ref]bool{}
	var order []Resolver
	for _, r := range refs {
		res := a.cards[r.Kind]
		if res == nil || seen[r] {
			continue
		}
		seen[r] = true
		if groups[res] == nil {
			order = append(order, res)
		}
		groups[res] = append(groups[res], r)
	}
	v := access.From(ctx)
	out := make(map[ref.Ref]ref.Card, len(seen))
	for _, res := range order {
		cards, err := res.Resolve(ctx, v, groups[res])
		if err != nil {
			return nil, err
		}
		for r, c := range cards {
			out[r] = c
		}
	}
	return out, nil
}

// Export writes a zip file with the data of a person to w. After an error the file is not complete, so do not write directly to a client.
func (a *App) Export(ctx context.Context, person id.ID, w io.Writer) error {
	z := archive.New(w)
	for _, f := range a.features {
		k, ok := f.(Keeper)
		if !ok {
			continue
		}
		if err := k.Export(ctx, person, z.Folder(f.Name())); err != nil {
			return fmt.Errorf("learn3: export from %s: %w", f.Name(), err)
		}
	}
	return z.Close(a.cfg.Name)
}

// Erase deletes the data of a person in all features, in one transaction, and writes the event "account.erased". After an error nothing is deleted.
func (a *App) Erase(ctx context.Context, person id.ID) error {
	return a.cfg.DB.Write(ctx, func(tx *db.Tx) error {
		// The last feature goes first, because a feature can use the ones before it.
		for i := len(a.features) - 1; i >= 0; i-- {
			k, ok := a.features[i].(Keeper)
			if !ok {
				continue
			}
			if err := k.Erase(tx, person); err != nil {
				return fmt.Errorf("learn3: erase in %s: %w", a.features[i].Name(), err)
			}
		}
		if err := errors.Join(access.EraseLinks(tx, person), once.Erase(tx, person), live.End(tx, person)); err != nil {
			return err
		}
		return event.Append(tx, event.Event{Kind: "account.erased", Actor: person, Object: ref.Of(ref.User, person), Author: person}, nil)
	})
}
