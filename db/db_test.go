package db_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
// Postgres sends the rows of a query while it still works. A caller who takes the first row only must get an error that comes later.
func TestErrorAfterTheFirstRow(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		if d.Dialect().Name() != "postgres" {
			t.Skip("SQLite works on the next row only when the caller asks for it")
		}
		ctx := t.Context()
		const query = "SELECT 6 / (3 - n) FROM generate_series(1, 3) AS n"
		const division = "22012"
		is := func(what string, err error) {
			if e, ok := errors.AsType[interface {
				error
				SQLState() string
			}](err); !ok || e.SQLState() != division {
				t.Errorf("%s: %v, want a division by zero", what, err)
			}
		}
		is("One in Read", d.Read(ctx, func(tx *db.Tx) error {
			_, err := tx.One[int](query)
			return err
		}))
		is("One in Write", d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.One[int](query)
			return err
		}))
		is("Rows with a break", d.Write(ctx, func(tx *db.Tx) error {
			for v, err := range tx.Rows[int](query) {
				if err != nil || v != 3 {
					t.Errorf("the first row is %d, %v", v, err)
				}
				break
			}
			// This statement fails too, and its error says only that the transaction is broken.
			_, err := tx.One[int]("SELECT 1")
			return err
		}))
		is("Rows with a break at the end", d.Write(ctx, func(tx *db.Tx) error {
			for _, err := range tx.Rows[int](query) {
				return err // of the first row, so it is nil
			}
			return nil
		}))
	})
}

func TestWritesAreSerial(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		if err := d.Write(t.Context(), func(tx *db.Tx) error { return insert(tx, thing{base: base{1, "n"}, Raw: []byte{}}) }); err != nil {
			t.Fatal(err)
		}
		var most atomic.Int64
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				for range 5 {
					tries := int64(0)
					err := d.Write(t.Context(), func(tx *db.Tx) error {
						tries++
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
					for old := most.Load(); tries > old && !most.CompareAndSwap(old, tries); old = most.Load() {
					}
				}
			})
		}
		wg.Wait()
		if n := most.Load(); n > 4 {
			t.Errorf("a transaction ran %d times, and the fourth time it is alone", n)
		}
		_ = d.Read(t.Context(), func(tx *db.Tx) error {
			if v, err := tx.One[float64]("SELECT size FROM thing WHERE id = 1"); err != nil || v != 100 {
				t.Errorf("the number is %v, %v, want 100", v, err)
			}
			return nil
		})
	}, set)
}

func TestWriteLocked(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		one := func(ctx context.Context, q string) error {
			return d.Write(ctx, func(tx *db.Tx) error { _, err := tx.Exec(q); return err })
		}
		if err := d.Write(t.Context(), func(tx *db.Tx) error {
			return errors.Join(insert(tx, thing{base: base{1, "a"}, Open: true, Raw: []byte{}}), insert(tx, thing{base: base{2, "b"}, Raw: []byte{}}))
		}); err != nil {
			t.Fatal(err)
		}
		const held = "SELECT open FROM thing WHERE id = 1 {{hold}}"

		// All of them add to one row and hold the other one.
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				for range 5 {
					if err := d.WriteLocked(t.Context(), func(tx *db.Tx) error {
						if open, err := tx.One[bool](held); err != nil || !open {
							return fmt.Errorf("open: %v, %w", open, err)
						}
						_, err := tx.Exec("UPDATE thing SET size = size + 1 WHERE id = 2")
						return err
					}); err != nil {
						t.Error(err)
					}
				}
			})
		}
		wg.Wait()

		// The other one closes while this one is at work. It comes before or after, and never between the look and the end.
		tries := 0
		err := d.WriteLocked(t.Context(), func(tx *db.Tx) error {
			tries++
			if _, err := tx.One[int]("SELECT COUNT(*) FROM thing"); err != nil {
				return err
			}
			if tries == 1 && d.Dialect().Name() == "postgres" {
				closed := make(chan error)
				go func() { closed <- one(t.Context(), "UPDATE thing SET open = 0 WHERE id = 1") }()
				if err := <-closed; err != nil {
					return err
				}
			}
			open, err := tx.One[bool](held)
			if err == nil && !open {
				err = errs.New(errs.Conflict, "closed")
			}
			return err
		})
		if d.Dialect().Name() == "postgres" && (errs.KindOf(err) != errs.Conflict || tries != 2) || d.Dialect().Name() == "sqlite" && (err != nil || tries != 1) {
			t.Errorf("after %d tries: %v", tries, err)
		}
		_ = d.Read(t.Context(), func(tx *db.Tx) error {
			if v, err := tx.One[float64]("SELECT size FROM thing WHERE id = 2"); err != nil || v != 100 {
				t.Errorf("the number is %v, %v, want 100", v, err)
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
		outer := func(ctx context.Context, fn func(*db.Tx) error) error {
			return d.Snapshot(ctx, func(context.Context) error { return fn(nil) })
		}
		for what, pair := range map[string][2]do{
			"read in read":   {d.Read, d.Read},
			"write in read":  {d.Read, d.Write},
			"read in write":  {d.Write, d.Read},
			"write in write": {d.Write, d.Write},

			"read in a snapshot without its context": {outer, d.Read},
			"write in a snapshot":                    {outer, d.Write},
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

func TestSnapshot(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		count := func(ctx context.Context) (n int) {
			t.Helper()
			err := d.Read(ctx, func(tx *db.Tx) (err error) {
				n, err = tx.One[int]("SELECT COUNT(*) FROM thing")
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		add := func(ctx context.Context) error {
			return d.Write(ctx, func(tx *db.Tx) error { return insert(tx, thing{base: base{1, "a"}, Raw: []byte{}}) })
		}
		err := d.Snapshot(t.Context(), func(ctx context.Context) error {
			before := count(ctx)
			// Another person writes at this moment.
			other := make(chan error)
			go func() { other <- add(t.Context()) }()
			if err := <-other; err != nil {
				return err
			}
			if n := count(ctx); n != before {
				t.Errorf("%d things and then %d in one snapshot", before, n)
			}
			// A snapshot in a snapshot is the same one.
			err := d.Snapshot(ctx, func(ctx context.Context) error {
				if n := count(ctx); n != before {
					t.Errorf("%d things in the inner snapshot, not %d", n, before)
				}
				return nil
			})
			// The rows of a Read are open while its function runs.
			nested := d.Read(ctx, func(*db.Tx) error { return d.Read(ctx, func(*db.Tx) error { return nil }) })
			if nested == nil {
				t.Error("a read in a read of a snapshot")
			}
			if add(ctx) == nil {
				t.Error("a write in a snapshot")
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := count(t.Context()); n != 1 {
			t.Errorf("%d things after it", n)
		}
		wrong := errors.New("no")
		if err := d.Snapshot(t.Context(), func(context.Context) error { return wrong }); !errors.Is(err, wrong) {
			t.Error(err)
		}
	}, set)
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
		if err := errors.Join(d.Tell(name+" other", "no"), d.Tell(name, "at once")); err != nil {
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

// TestTellMany sends texts from many callers. All of them arrive, and those of one caller in their order.
func TestTellMany(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ctx, stop := context.WithCancel(t.Context())
		name := "tell " + rand.Text()
		ready, got, end := make(chan bool), make(chan string, 1000), make(chan error, 1)
		go func() {
			end <- d.Hear(ctx, name, func() { close(ready) }, func(text string) { got <- text })
		}()
		<-ready
		var wg sync.WaitGroup
		for i := range 5 {
			wg.Go(func() {
				for n := range 50 {
					err := d.Write(ctx, func(tx *db.Tx) error { return tx.Tell(name, fmt.Sprintf("%d %02d", i, n)) })
					if err != nil {
						t.Error(err)
					}
				}
			})
		}
		wg.Wait()
		last := map[string]string{}
		for range 250 {
			select {
			case text := <-got:
				who, n, _ := strings.Cut(text, " ")
				if n <= last[who] {
					t.Errorf("%q came after %q", text, last[who])
				}
				last[who] = n
			case <-time.After(20 * time.Second):
				t.Fatal("a text is missing")
			}
		}
		if err := d.Tell(name, strings.Repeat("a", db.MaxTell+1)); err == nil {
			t.Error("a text can be too long")
		}
		stop()
		if err := <-end; !errors.Is(err, context.Canceled) {
			t.Errorf("Hear ends with %v", err)
		}
	})
}

func TestExec(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ctx := t.Context()
		if err := d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("CREATE TABLE holder (name TEXT PRIMARY KEY, n BIGINT)")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i := range 10 {
			wg.Go(func() {
				name := fmt.Sprint("reader ", i)
				if n, err := d.Exec(ctx, "INSERT INTO holder (name, n) VALUES (?, 0)", name); n != 1 || err != nil {
					t.Errorf("Exec = %d, %v", n, err)
				}
				for range 20 {
					if n, err := d.Exec(ctx, "UPDATE holder SET n = n + 1 WHERE name = ?", name); n != 1 || err != nil {
						t.Errorf("Exec = %d, %v", n, err)
					}
				}
			})
		}
		wg.Wait()
		if n, err := d.Exec(ctx, "DELETE FROM holder WHERE n = ?", 20); n != 10 || err != nil {
			t.Errorf("Exec = %d, %v", n, err)
		}
		err := d.Snapshot(ctx, func(ctx context.Context) error {
			_, err := d.Exec(ctx, "DELETE FROM holder")
			return err
		})
		if err == nil {
			t.Error("Exec works inside a Snapshot")
		}
		err = d.Write(ctx, func(*db.Tx) error {
			_, err := d.Exec(ctx, "DELETE FROM holder")
			return err
		})
		if err == nil {
			t.Error("Exec works inside a transaction")
		}
	})
}
