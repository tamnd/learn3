package learn3_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/ref"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// named is a feature that can do nothing.
type named string

func (n named) Name() string { return string(n) }

// tables is a feature that has tables and forgets the data of people.
type tables struct{ named }

func (tables) Migrations() fs.FS { return fstest.MapFS{} }

// words is a feature that uses every interface.
type words struct {
	named
	db     *db.DB
	heard  chan event.Event
	worked chan struct{}
	erased error
}

func (w *words) Migrations() fs.FS {
	return fstest.MapFS{"0001_word.sql": {Data: []byte("CREATE TABLE " + w.Name() + " (author {{int}} NOT NULL, word TEXT NOT NULL) {{strict}};")}}
}

func (w *words) add(ctx context.Context, author id.ID, word string) error {
	return w.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("INSERT INTO "+w.Name()+" (author, word) VALUES (?, ?)", author, word); err != nil {
			return err
		}
		return event.Append(tx, event.Event{Kind: w.Name() + ".added", Actor: author, Object: ref.Of(ref.User, author), Author: author}, nil)
	})
}

func (w *words) all(t *testing.T, author id.ID) (list []string) {
	t.Helper()
	err := w.db.Read(t.Context(), func(tx *db.Tx) (err error) {
		list, err = tx.All[string]("SELECT word FROM "+w.Name()+" WHERE author = ? ORDER BY word", author)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

type addReq struct {
	Word string `json:"word"`
}

func (w *words) Routes(m *httpx.Mux) {
	m.JSON[addReq, httpx.None]("POST /api/v1/"+w.Name(), func(ctx context.Context, r addReq) (httpx.None, error) {
		return httpx.None{}, w.add(ctx, access.From(ctx).User, r.Word)
	})
}

func (w *words) Subscribe(b *event.Bus) {
	b.On(w.Name(), nil, func(_ context.Context, e event.Event) error { w.heard <- e; return nil })
}

func (w *words) Jobs() []job.Job {
	return []job.Job{{Name: w.Name() + ".work", When: job.Every(time.Millisecond), Run: func(context.Context) error {
		select {
		case w.worked <- struct{}{}:
		default:
		}
		return nil
	}}}
}

func (w *words) Kinds() []ref.Kind { return []ref.Kind{ref.Kind(w.Name())} }

func (w *words) Resolve(_ context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	for _, r := range refs {
		if r.Key == "broken" {
			return nil, errors.New("broken")
		}
		if r.Key != "secret" || v.SignedIn() {
			out[r] = ref.Card{Ref: r, Title: w.Name() + " " + r.Key}
		}
	}
	return out, nil
}

func (w *words) Export(ctx context.Context, person id.ID, a *archive.Folder) error {
	return w.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[string]("SELECT word FROM "+w.Name()+" WHERE author = ? ORDER BY word", person)
		if err != nil || len(list) == 0 {
			return err
		}
		return errors.Join(a.JSON("words.json", list), a.Text("notes/a & b.md", "# Words\n"))
	})
}

func (w *words) Erase(tx *db.Tx, person id.ID) error {
	if w.erased != nil {
		return w.erased
	}
	_, err := tx.Exec("DELETE FROM "+w.Name()+" WHERE author = ?", person)
	return err
}

func newWords(d *db.DB, name string) *words {
	return &words{named: named(name), db: d, heard: make(chan event.Event, 100), worked: make(chan struct{}, 1)}
}

func newApp(t *testing.T, d *db.DB, features ...learn3.Feature) *learn3.App {
	t.Helper()
	app, err := learn3.New(learn3.Config{DB: d, Log: quiet, Name: "Test"}, features...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestNewRefusesAWrongSet(t *testing.T) {
	d := dbtest.SQLite(t)
	for _, c := range []struct {
		name     string
		cfg      learn3.Config
		features []learn3.Feature
		want     string
	}{
		{"no database", learn3.Config{}, nil, "no database"},
		{"a name two times", learn3.Config{DB: d}, []learn3.Feature{named("a"), named("a")}, `the name "a" is in use`},
		{"a name of the kernel", learn3.Config{DB: d}, []learn3.Feature{named("event")}, `the name "event" is in use`},
		{"tables with no export", learn3.Config{DB: d}, []learn3.Feature{tables{"a"}}, "a: it has tables, so it needs the methods Export and Erase"},
	} {
		if _, err := learn3.New(c.cfg, c.features...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
	same := []learn3.Feature{newWords(d, "a"), kinds{"b"}}
	if _, err := learn3.New(learn3.Config{DB: d}, same...); err == nil || !strings.Contains(err.Error(), `already resolves the kind "a"`) {
		t.Errorf("two features with one kind: %v", err)
	}
}

type kinds struct{ named }

func (kinds) Kinds() []ref.Kind { return []ref.Kind{"a"} }
func (kinds) Resolve(context.Context, access.Viewer, []ref.Ref) (map[ref.Ref]ref.Card, error) {
	return nil, nil
}

func TestApp(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := newWords(d, "word")
		app, err := learn3.New(learn3.Config{DB: d, Log: quiet, Name: "Test", Version: "v9"}, named("empty"), w)
		if err != nil {
			t.Fatal(err)
		}
		if err := app.Ready(t.Context()); err == nil {
			t.Error("the app is ready before its migrations")
		}
		if err := app.Run(t.Context()); err == nil || errors.Is(err, context.Canceled) {
			t.Errorf("the app runs before its migrations: %v", err)
		}
		if _, err := app.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := app.Ready(t.Context()); err != nil {
			t.Error(err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error)
		go func() { done <- app.Run(ctx) }()

		r := httptest.NewRequestWithContext(access.With(ctx, access.Viewer{User: 7}), "POST", "/api/v1/word", strings.NewReader(`{"word":"rank"}`))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, r)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
		if e := <-w.heard; e.Kind != "word.added" || e.Actor != 7 {
			t.Errorf("the reader got %+v", e)
		}
		<-w.worked

		rec = httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "GET", "/api/v1/openapi.json", nil))
		for _, want := range []string{`"title": "Test"`, `"version": "v9"`, `"/api/v1/word"`} {
			if !strings.Contains(rec.Body.String(), want) {
				t.Errorf("the OpenAPI document has no %s: %s", want, rec.Body)
			}
		}

		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run ended with %v", err)
		}
	})
}

func TestCards(t *testing.T) {
	d := dbtest.SQLite(t)
	app := newApp(t, d, newWords(d, "a"), newWords(d, "b"))
	r := func(s string) ref.Ref {
		k, key, _ := strings.Cut(s, ":")
		return ref.Ref{Kind: ref.Kind(k), Key: key}
	}
	refs := []ref.Ref{r("a:1"), r("b:2"), r("a:1"), r("c:3"), r("a:secret")}
	for _, c := range []struct {
		viewer access.Viewer
		want   []string
	}{
		{access.Viewer{}, []string{"a 1", "b 2"}},
		{access.Viewer{User: 1}, []string{"a 1", "a secret", "b 2"}},
	} {
		cards, err := app.Cards(access.With(t.Context(), c.viewer), refs)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, card := range cards {
			got = append(got, card.Title)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	if _, err := app.Cards(t.Context(), []ref.Ref{r("a:broken")}); err == nil {
		t.Error("an error of a resolver is lost")
	}
}

func TestExportAndErase(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		a, b := newWords(d, "aword"), newWords(d, "bword")
		app := newApp(t, d, a, b)
		for _, f := range []*words{a, b} {
			for _, person := range []id.ID{7, 8} {
				if err := f.add(t.Context(), person, "rank"); err != nil {
					t.Fatal(err)
				}
			}
		}

		var buf bytes.Buffer
		if err := app.Export(t.Context(), 7, &buf); err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, f := range z.File {
			names = append(names, f.Name)
		}
		if want := []string{"aword/words.json", "aword/notes/a & b.md", "bword/words.json", "bword/notes/a & b.md", "index.html"}; !slices.Equal(names, want) {
			t.Errorf("got %q, want %q", names, want)
		}
		page, err := fs.ReadFile(z, "index.html")
		if err != nil {
			t.Fatal(err)
		}
		if want := `<a href="aword/notes/a%20&amp;%20b.md">aword/notes/a &amp; b.md</a>`; !strings.Contains(string(page), want) {
			t.Errorf("the page has no %s:\n%s", want, page)
		}

		// An error in one feature leaves everything as it was.
		a.erased = errors.New("no")
		if err := app.Erase(t.Context(), 7); !errors.Is(err, a.erased) {
			t.Errorf("got %v", err)
		}
		if len(b.all(t, 7)) != 1 {
			t.Error("the failed erasure deleted a word")
		}
		a.erased = nil
		if err := app.Erase(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
		for _, f := range []*words{a, b} {
			if len(f.all(t, 7)) != 0 || len(f.all(t, 8)) != 1 {
				t.Errorf("%s: the words are %q and %q", f.Name(), f.all(t, 7), f.all(t, 8))
			}
		}
		if err := app.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		var last event.Event
		for len(a.heard) > 0 {
			last = <-a.heard
		}
		if last.Kind != "account.erased" || last.Object != ref.Of(ref.User, 7) {
			t.Errorf("the last event is %+v", last)
		}
	})
}

// outside is a feature that writes a file above its folder.
type outside struct{ named }

func (outside) Export(_ context.Context, _ id.ID, a *archive.Folder) error {
	return a.Text("../other/file", "")
}
func (outside) Erase(*db.Tx, id.ID) error { return nil }

func TestAFeatureStaysInItsFolder(t *testing.T) {
	app := newApp(t, dbtest.SQLite(t), outside{"a"})
	if err := app.Export(t.Context(), 7, io.Discard); err == nil {
		t.Error("a feature wrote a file outside its folder")
	}
}

func TestAnEmptyAppRunsUntilTheEnd(t *testing.T) {
	d := dbtest.SQLite(t)
	app := newApp(t, d)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := app.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run ended with %v", err)
	}
}
