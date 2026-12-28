package db_test

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

var set = db.Set{Feature: "thing", FS: fstest.MapFS{
	"0001_create.sql": {Data: []byte(`CREATE TABLE thing (
		id    {{id}},
		name  TEXT NOT NULL UNIQUE,
		about TEXT NOT NULL,
		size  {{real}} NOT NULL,
		open  {{int}} NOT NULL,
		raw   {{bytes}} NOT NULL,
		at    {{int}} NOT NULL
	) {{strict}};
	CREATE INDEX thing_at ON thing (at);`)},
	"0002_part.sql":       {Data: []byte(`CREATE TABLE thing_part (id {{id}}, thing {{int}} NOT NULL REFERENCES thing (id)) {{strict}};`)},
	"0003_x.sqlite.sql":   {Data: []byte(`CREATE TABLE only_sqlite (id {{id}}) {{strict}};`)},
	"0003_x.postgres.sql": {Data: []byte(`CREATE TABLE only_postgres (id {{id}}) {{strict}};`)},
}}

type base struct {
	ID   id.ID
	Name string
}

type thing struct {
	base
	About ref.Ref
	Size  float64
	Open  bool
	Raw   []byte
	When  time.Time `db:"at"`
}

func insert(tx *db.Tx, v thing) error {
	_, err := tx.Exec("INSERT INTO thing (id, name, about, size, open, raw, at) VALUES (?, ?, ?, ?, ?, ?, ?)", v.ID, v.Name, v.About, v.Size, v.Open, v.Raw, v.When)
	return err
}

func TestRoundTrip(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		want := thing{base{1 << 60, "what? a 'quoted' name"}, ref.Ref{Kind: ref.Volume, Key: "math/A1"}, 0.1, true, []byte{0, 1, 2}, time.UnixMilli(1_800_000_000_123).UTC()}
		zero := thing{base: base{2, ""}, Raw: []byte{}}
		err := d.Write(t.Context(), func(tx *db.Tx) error { return errors.Join(insert(tx, want), insert(tx, zero)) })
		if err != nil {
			t.Fatal(err)
		}
		err = d.Read(t.Context(), func(tx *db.Tx) error {
			got, err := tx.One[thing]("SELECT * FROM thing WHERE name = ? AND 'a?' = 'a?' -- a comment?\n", want.Name)
			if err != nil {
				return err
			}
			if got.ID != want.ID || got.About != want.About || got.Size != want.Size || !got.Open || !slices.Equal(got.Raw, want.Raw) || !got.When.Equal(want.When) {
				t.Errorf("got %+v, want %+v", got, want)
			}
			got, err = tx.One[thing]("SELECT * FROM thing WHERE id = ?", 2)
			if err != nil {
				return err
			}
			if !got.When.IsZero() || !got.About.IsZero() || got.Open {
				t.Errorf("the zero values are %+v", got)
			}
			both, err := tx.All[id.ID]("SELECT a.v FROM {{rows ids}} a WHERE a.v > ? ORDER BY a.v DESC", db.List([]id.ID{2, 1 << 60, 7}), 2)
			if err != nil || !slices.Equal(both, []id.ID{1 << 60, 7}) {
				t.Errorf("the rows of a list are %v, %v", both, err)
			}
			ids, err := tx.All[id.ID]("SELECT id FROM thing WHERE id {{in ids}} AND name {{in texts}} ORDER BY id", db.List([]id.ID{2, 1 << 60, 7}), db.List([]string{"", want.Name}))
			if err != nil {
				return err
			}
			if !slices.Equal(ids, []id.ID{2, 1 << 60}) {
				t.Errorf("ids = %v", ids)
			}
			if ids, err := tx.All[id.ID]("SELECT id FROM thing WHERE id {{in ids}}", db.List([]id.ID(nil))); err != nil || len(ids) != 0 {
				t.Errorf("an empty list gives %v, %v", ids, err)
			}
			if _, err := tx.One[int]("SELECT id FROM thing WHERE id = 3"); !errors.Is(err, errs.ErrNotFound) {
				t.Errorf("no row gives %v", err)
			}
			if _, err := tx.One[base]("SELECT id, name, size FROM thing"); err == nil || !strings.Contains(err.Error(), "size") {
				t.Errorf("a column with no field gives %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}, set)
}

func TestErrors(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		put := func(i id.ID, name string) error {
			return d.Write(t.Context(), func(tx *db.Tx) error { return insert(tx, thing{base: base{i, name}, Raw: []byte{}}) })
		}
		if err := put(1, "a"); err != nil {
			t.Fatal(err)
		}
		if err := put(1, "b"); !errors.Is(err, errs.ErrConflict) {
			t.Errorf("the same id gives %v", err)
		}
		if err := put(2, "a"); !errors.Is(err, errs.ErrConflict) {
			t.Errorf("the same name gives %v", err)
		}
		err := d.Write(t.Context(), func(tx *db.Tx) error {
			_, err := tx.Exec("INSERT INTO thing_part (id, thing) VALUES (1, 99)")
			return err
		})
		if !errors.Is(err, errs.ErrNotFound) {
			t.Errorf("a part of nothing gives %v", err)
		}
		err = d.Read(t.Context(), func(tx *db.Tx) error {
			_, err := tx.Exec("DELETE FROM thing")
			return err
		})
		if err == nil {
			t.Error("Read can write")
		}
	}, set)
}

func TestAfter(t *testing.T) {
	d := dbtest.SQLite(t, set)
	n := 0
	stop := errors.New("stop")
	err := d.Write(t.Context(), func(tx *db.Tx) error { tx.After(func() { n++ }); return stop })
	if !errors.Is(err, stop) || n != 0 {
		t.Errorf("after a rollback: %v, n = %d", err, n)
	}
	if err := d.Write(t.Context(), func(tx *db.Tx) error { tx.After(func() { n++ }); return nil }); err != nil || n != 1 {
		t.Errorf("after a commit: %v, n = %d", err, n)
	}
}

// Many writers read a number, add one, and write it. No step may be lost.
func TestWritesAreSerial(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		if err := d.Write(t.Context(), func(tx *db.Tx) error { return insert(tx, thing{base: base{1, "n"}, Raw: []byte{}}) }); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 10 {
					err := d.Write(t.Context(), func(tx *db.Tx) error {
						v, err := tx.One[float64]("SELECT size FROM thing WHERE id = 1")
						if err != nil {
							return err
						}
						_, err = tx.Exec("UPDATE thing SET size = ? WHERE id = 1", v+1)
						return err
					})
					if err != nil {
						t.Error(err)
					}
				}
			})
		}
		wg.Wait()
		_ = d.Read(t.Context(), func(tx *db.Tx) error {
			if v, err := tx.One[float64]("SELECT size FROM thing WHERE id = 1"); err != nil || v != 40 {
				t.Errorf("the number is %v, %v, want 40", v, err)
			}
			return nil
		})
	}, set)
}

func TestWritesKeepTheirOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := dbtest.SQLite(t, set)
		var order []int
		hold := make(chan struct{})
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				err := d.Write(t.Context(), func(*db.Tx) error {
					<-hold
					order = append(order, i)
					return nil
				})
				if err != nil {
					t.Error(err)
				}
			})
			synctest.Wait()
		}
		close(hold)
		wg.Wait()
		if !slices.IsSorted(order) || len(order) != 20 {
			t.Errorf("the writes ran in the order %v", order)
		}
	})
}

// Each transaction holds a connection. When it waits for another one, enough of them at the same time stop the program.
func TestNoTransactionInATransaction(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		type do = func(context.Context, func(*db.Tx) error) error
		none := func(*db.Tx) error { return nil }
		for what, pair := range map[string][2]do{
			"read in read":   {d.Read, d.Read},
			"write in read":  {d.Read, d.Write},
			"read in write":  {d.Write, d.Read},
			"write in write": {d.Write, d.Write},
		} {
			err := pair[0](t.Context(), func(*db.Tx) error { return pair[1](t.Context(), none) })
			if err == nil || !strings.Contains(err.Error(), "a transaction in a transaction") {
				t.Errorf("%s: %v", what, err)
			}
		}
		if err := errors.Join(d.Read(t.Context(), none), d.Write(t.Context(), none)); err != nil {
			t.Errorf("one after the other: %v", err)
		}
	})
}

func TestAWaitingWriteCanStop(t *testing.T) {
	d := dbtest.SQLite(t, set)
	err := d.Write(t.Context(), func(*db.Tx) error {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		second := make(chan error)
		go func() { second <- d.Write(ctx, func(*db.Tx) error { return nil }) }()
		if err := <-second; !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a second write gave %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The context can end after the last query and before the commit.
func TestAStopBeforeTheCommit(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		for name, do := range map[string]func(context.Context, func(*db.Tx) error) error{"read": d.Read, "write": d.Write} {
			ctx, cancel := context.WithCancel(t.Context())
			err := do(ctx, func(tx *db.Tx) error {
				cancel()
				_ = tx.Raw().Rollback() // database/sql does this in another goroutine, at any time after the stop
				return nil
			})
			if !errors.Is(err, context.Canceled) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}, set)
}

func TestMigrate(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		done, err := d.Migrate(t.Context(), set)
		if err != nil || len(done) != 3 {
			t.Fatalf("Migrate = %v, %v", done, err)
		}
		if done, err = d.Migrate(t.Context(), set); err != nil || len(done) != 0 {
			t.Errorf("a second Migrate = %v, %v", done, err)
		}
		changed := db.Set{Feature: "thing", FS: fstest.MapFS{"0001_create.sql": {Data: []byte("SELECT 1")}}}
		if _, err := d.Migrate(t.Context(), changed); err == nil {
			t.Error("a changed file gives no error")
		}
		next := db.Set{Feature: "other", FS: fstest.MapFS{"0001_a.sql": {Data: []byte("CREATE TABLE a (id {{id}})")}, "0002_b.sql": {Data: []byte("CREATE TABEL")}}}
		if p, err := d.Pending(t.Context(), set, next); err != nil || len(p) != 2 {
			t.Errorf("Pending = %v, %v", p, err)
		}
		if done, err := d.Migrate(t.Context(), next); err == nil || len(done) != 1 {
			t.Errorf("a wrong file gives %v, %v", done, err)
		}
		gap := db.Set{Feature: "gap", FS: fstest.MapFS{"0002_a.sql": {}}}
		if _, err := d.Migrate(t.Context(), gap); err == nil {
			t.Error("a missing number gives no error")
		}
	})
}

func TestOpen(t *testing.T) {
	for _, a := range []string{"", "learn3.db", "mysql://x", "sqlite:", "sqlite:x.db?sync=maybe"} {
		if d, err := db.Open(context.Background(), a); err == nil {
			d.Close()
			t.Errorf("Open(%q) gives no error", a)
		}
	}
}

func TestNotify(t *testing.T) {
	d := dbtest.SQLite(t)
	d.Notify("a") // nobody waits
	a, b := d.Changed("a"), d.Changed("b")
	d.Notify("a")
	<-a
	select {
	case <-b:
		t.Error("the wrong name woke")
	case <-d.Changed("a"):
		t.Error("a new wait ended at once")
	default:
	}
}

func TestTell(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ctx, stop := context.WithCancel(t.Context())
		name := "tell " + rand.Text() // all schemas of a Postgres server share the names
		ready, got, end := make(chan bool), make(chan string, 10), make(chan error, 1)
		go func() {
			end <- d.Hear(ctx, name, func() { close(ready) }, func(text string) { got <- text })
		}()
		select {
		case <-ready:
		case err := <-end:
			t.Fatal(err)
		}
		no := errors.New("no")
		for text, want := range map[string]error{"lost": no, "it's here": nil} {
			err := d.Write(ctx, func(tx *db.Tx) error {
				if err := errors.Join(tx.Tell(name, text), tx.Tell(name+" other", text)); err != nil {
					return err
				}
				return want
			})
			if !errors.Is(err, want) {
				t.Fatal(err)
			}
		}
		if text := <-got; text != "it's here" || len(got) > 0 {
			t.Errorf("heard %q, and %d more", text, len(got))
		}
		if err := errors.Join(d.Tell(ctx, name+" other", "no"), d.Tell(ctx, name, "at once")); err != nil {
			t.Fatal(err)
		}
		if text := <-got; text != "at once" || len(got) > 0 {
			t.Errorf("heard %q, and %d more", text, len(got))
		}
		stop()
		if err := <-end; !errors.Is(err, context.Canceled) {
			t.Errorf("Hear ends with %v", err)
		}
	})
}
