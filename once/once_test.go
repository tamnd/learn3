package once_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/once"
)

func TestAnswers(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ctx, a := t.Context(), once.Answers{DB: d}
		ok := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		start := func(person id.ID, name, print, want string, kind errs.Kind) {
			t.Helper()
			got, done, err := a.Start(ctx, person, name, []byte(print))
			if (err != nil) != (kind != 0) || err != nil && errs.KindOf(err) != kind || string(got) != want || done != (want != "") {
				t.Errorf("start %s of %d: %q %v %v, want %q and the kind %v", name, person, got, done, err, want, kind)
			}
		}
		start(1, "a", "x", "", 0)
		start(1, "a", "x", "", errs.Conflict)
		start(1, "a", "y", "", errs.Invalid)
		start(2, "a", "y", "", 0)
		ok(a.Finish(ctx, 1, "a", []byte("first")))
		start(1, "a", "x", "first", 0)
		start(1, "a", "y", "", errs.Invalid)

		// Forget is only for a request without an answer.
		ok(a.Forget(ctx, 1, "a"))
		ok(a.Forget(ctx, 2, "a"))
		start(1, "a", "x", "first", 0)
		start(2, "a", "z", "", 0)

		// After a day the name is free, also when the job did not run.
		age := func(person id.ID) {
			t.Helper()
			ok(d.Write(ctx, func(tx *db.Tx) error {
				_, err := tx.Exec("UPDATE once_answer SET at = ? WHERE person = ?", time.Now().Add(-once.Keep), person)
				return err
			}))
		}
		count := func(want int) {
			t.Helper()
			ok(d.Read(ctx, func(tx *db.Tx) error {
				n, err := tx.One[int]("SELECT count(*) FROM once_answer")
				if n != want {
					t.Errorf("%d answers, want %d", n, want)
				}
				return err
			}))
		}
		age(1)
		start(1, "a", "new", "", 0)
		age(1)
		ok(a.Clean().Run(ctx))
		count(1)
		ok(d.Write(ctx, func(tx *db.Tx) error { return once.Erase(tx, 2) }))
		count(0)
	}, once.Migrations)
}

// Of many equal requests at the same time, one does the work.
func TestOneStarts(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		var wg sync.WaitGroup
		var started atomic.Int32
		for range 8 {
			wg.Go(func() {
				_, _, err := once.Answers{DB: d}.Start(t.Context(), 1, "a", []byte("x"))
				if err == nil {
					started.Add(1)
				} else if errs.KindOf(err) != errs.Conflict {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if n := started.Load(); n != 1 {
			t.Errorf("%d requests started, want 1", n)
		}
	}, once.Migrations)
}
