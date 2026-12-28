package live_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
)

// People come to two spaces, and they go away when they say it, when they are silent, and when their streams end.
func TestHere(t *testing.T) {
	var clock atomic.Int64
	clock.Store(1_800_000_000)
	s := start(t, dbtest.SQLite(t), live.Options{Now: func() time.Time { return time.Unix(clock.Load(), 0) }})
	ctx := t.Context()
	come := func(space, person id.ID) {
		t.Helper()
		if err := s.hub.Come(ctx, space, person); err != nil {
			t.Fatal(err)
		}
		clock.Add(1)
	}
	here := func(space id.ID, want ...id.ID) {
		t.Helper()
		if got := s.hub.Here(space); !slices.Equal(got, want) {
			t.Errorf("in %d there are %d, want %d", space, got, want)
		}
	}
	here(7)
	come(7, 2)
	come(7, 1)
	come(8, 1)
	come(7, 2)
	here(7, 2, 1)
	here(8, 1)

	clock.Add(60)
	come(7, 1)
	clock.Add(40)
	here(7, 1)
	here(8)
	come(7, 2)
	here(7, 1, 2) // the one who was away for a while is the last one

	come(8, 1)
	if err := s.hub.Leave(ctx, 1); err != nil {
		t.Fatal(err)
	}
	here(7, 2)
	here(8)
	s.write(func(tx *db.Tx) error { return live.End(tx, 2) })
	here(7)
}

// A signal without a transaction reaches the same streams. A person who comes or leaves is not a signal for them.
func TestSay(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s := start(t, d, live.Options{})
		one, two := s.stream("user=61&space=67"), s.stream("user=62&space=67")
		if err := errors.Join(
			s.hub.Come(t.Context(), 67, 61),
			s.hub.Leave(t.Context(), 61),
			s.hub.Say(t.Context(), live.Signal{Space: 67, Kind: "a"}),
			s.hub.Say(t.Context(), live.Signal{Person: 62, Kind: "b", Data: 1}),
		); err != nil {
			t.Fatal(err)
		}
		one.gets(`{"kind":"a","space":"0000000000023"}`)
		two.gets(`{"kind":"a","space":"0000000000023"}`)
		two.gets(`{"kind":"b","data":1}`)
	})
}
