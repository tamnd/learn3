package db_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// A shared transaction keeps an answer, and each caller gets a copy of it. The answers to other questions are not mixed up with it.
func TestSharedAnswers(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		err := d.Write(t.Context(), func(tx *db.Tx) error {
			return errors.Join(insert(tx, thing{base: base{1, "a"}, Raw: []byte("x")}), insert(tx, thing{base: base{2, "b"}, Raw: []byte("y")}))
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, done := d.Share(t.Context())
		defer done()
		for range 2 {
			err := d.Read(ctx, func(tx *db.Tx) error {
				const ids, name = "SELECT id FROM thing WHERE id >= ? ORDER BY id", "SELECT name FROM thing WHERE id = ?"
				all, err := tx.All[id.ID](ids, 1)
				if err != nil || !slices.Equal(all, []id.ID{1, 2}) {
					t.Errorf("all ids: %v, %v", all, err)
				}
				all[0] = 9
				if first, err := tx.One[id.ID](ids, 1); err != nil || first != 1 {
					t.Errorf("the first id: %v, %v", first, err)
				}
				if rest, err := tx.All[id.ID](ids, 2); err != nil || !slices.Equal(rest, []id.ID{2}) {
					t.Errorf("the ids from 2: %v, %v", rest, err)
				}
				for i, want := range []string{"a", "b"} {
					if got, err := tx.One[string](name, i+1); err != nil || got != want {
						t.Errorf("the name of %d: %q, %v", i+1, got, err)
					}
				}
				// Bytes are not kept, because a caller can change them.
				raw, err := tx.One[[]byte]("SELECT raw FROM thing WHERE id = ?", 1)
				if err != nil || string(raw) != "x" {
					t.Errorf("the bytes: %q, %v", raw, err)
				} else {
					raw[0] = '!'
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}, set)
}

func TestShare(t *testing.T) {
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
		next := id.ID(0)
		add := func(ctx context.Context) {
			t.Helper()
			next++
			if err := d.Write(ctx, func(tx *db.Tx) error { return insert(tx, thing{base: base{next, next.String()}, Raw: []byte{}}) }); err != nil {
				t.Fatal(err)
			}
		}
		want := func(what string, got, want int) {
			t.Helper()
			if got != want {
				t.Errorf("%s: %d things, not %d", what, got, want)
			}
		}
		// An answer that a read gives, and that is not a fault, keeps the transaction.
		none := func(ctx context.Context) {
			t.Helper()
			err := d.Read(ctx, func(tx *db.Tx) error {
				_, err := tx.One[int]("SELECT id FROM thing WHERE id = 99")
				return err
			})
			if errs.KindOf(err) != errs.NotFound {
				t.Fatal(err)
			}
		}
		ctx, done := d.Share(t.Context())
		defer done()

		want("the first read", count(ctx), 0)
		add(t.Context()) // another person
		none(ctx)
		want("a read in the same transaction", count(ctx), 0)
		err := d.Snapshot(ctx, func(ctx context.Context) error {
			want("a snapshot in it", count(ctx), 0)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		// A goroutine that reads at the same time has its own transaction.
		err = d.Read(ctx, func(tx *db.Tx) error {
			other := make(chan int)
			go func() { other <- count(ctx) }()
			want("a read at the same time", <-other, 1)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		add(ctx)
		want("a read after an own write", count(ctx), 2)
		add(t.Context())
		want("a read after it", count(ctx), 2)
		if _, err := d.Exec(ctx, "DELETE FROM thing WHERE id = 1"); err != nil {
			t.Fatal(err)
		}
		want("a read after an own statement", count(ctx), 2)

		// A wrong statement breaks a transaction of Postgres, and the next read must not notice it.
		for _, report := range []bool{true, false} {
			err = d.Read(ctx, func(tx *db.Tx) error {
				_, err := tx.One[int]("SELECT nothing FROM thing")
				if report {
					return err
				}
				return nil
			})
			if report && err == nil {
				t.Error("a wrong statement gives no error")
			}
			want("a read after an error", count(ctx), 2)
		}

		// The same for a read whose time is over, and for a panic.
		short, stop := context.WithCancel(ctx)
		err = d.Read(short, func(tx *db.Tx) error {
			stop()
			_, err := tx.One[int]("SELECT COUNT(*) FROM thing")
			return err
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("a read that was stopped gives %v", err)
		}
		if err := d.Read(short, func(*db.Tx) error { return nil }); !errors.Is(err, context.Canceled) {
			t.Errorf("a read with a context that ended gives %v", err)
		}
		want("a read after a stopped one", count(ctx), 2)
		func() {
			defer func() { _ = recover() }()
			_ = d.Read(ctx, func(*db.Tx) error { panic("no") })
		}()
		want("a read after a panic", count(ctx), 2)

		done()
		add(t.Context())
		want("a read after the end", count(ctx), 3)
		add(t.Context())
		want("a second read after the end", count(ctx), 4)
	}, set)
}

// Two goroutines use one context. A read after an own write sees the write, also when the other goroutine reads during the write.
func TestShareWriteBesideRead(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ctx, done := d.Share(t.Context())
		defer done()
		names := func(ctx context.Context) (n int) {
			t.Helper()
			err := d.Read(ctx, func(tx *db.Tx) (err error) {
				n, err = tx.One[int]("SELECT COUNT(*) FROM thing")
				return err
			})
			if err != nil {
				t.Error(err)
			}
			return n
		}
		add := func(n id.ID, during func()) {
			t.Helper()
			err := d.Write(ctx, func(tx *db.Tx) error {
				if during != nil {
					during()
				}
				return insert(tx, thing{base: base{n, n.String()}, Raw: []byte{}})
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		beside := func(fn func()) {
			var wg sync.WaitGroup
			wg.Go(fn)
			wg.Wait()
		}

		// The write is whole while the other goroutine reads.
		err := d.Read(ctx, func(tx *db.Tx) error {
			if _, err := tx.One[int]("SELECT COUNT(*) FROM thing"); err != nil {
				return err
			}
			beside(func() {
				add(1, nil)
				if n := names(ctx); n != 1 {
					t.Errorf("a read after the write, beside another read: %d things, not 1", n)
				}
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := names(ctx); n != 1 {
			t.Errorf("a read after both: %d things, not 1", n)
		}

		// The other goroutine starts a transaction in the middle of the write.
		add(2, func() {
			beside(func() {
				if n := names(ctx); n != 1 {
					t.Errorf("a read during the write: %d things, not 1", n)
				}
			})
		})
		if n := names(ctx); n != 2 {
			t.Errorf("a read after the write: %d things, not 2", n)
		}
	}, set)
}

// The end can come while a read runs. The transaction must not stay open after it, because the pool has only a few connections.
func TestShareEndsBesideRead(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		for range 200 {
			ctx, done := d.Share(t.Context()) // this context lives until the end of the test, as the one of a stream
			var wg sync.WaitGroup
			wg.Go(func() {
				err := d.Read(ctx, func(tx *db.Tx) error {
					_, err := tx.One[int]("SELECT COUNT(*) FROM thing")
					return err
				})
				if err != nil {
					t.Error(err)
				}
			})
			wg.Go(done)
			wg.Wait()
		}
	}, set)
}
