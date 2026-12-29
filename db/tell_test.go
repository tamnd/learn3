package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"testing/synctest"
)

// broken fails some times before it takes a text.
type broken struct{ fails, calls int }

func (b *broken) Tell(context.Context, *sql.DB, []Told) error {
	b.calls++
	if b.calls <= b.fails {
		return errors.New("no connection")
	}
	return nil
}

func (b *broken) Hear(context.Context, *sql.DB, string, func(), func(string)) error { return nil }

func TestTellAgain(t *testing.T) {
	for _, c := range []struct {
		fails, calls int
		ok           bool
	}{{0, 1, true}, {2, 3, true}, {9, 3, false}} {
		synctest.Test(t, func(t *testing.T) {
			b := &broken{fails: c.fails}
			err := new(DB).sendList(b, []Told{{"live", "1"}})
			if (err == nil) != c.ok || b.calls != c.calls {
				t.Errorf("after %d failures: %d calls, %v", c.fails, b.calls, err)
			}
		})
	}
}
