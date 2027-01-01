package rhythm

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
)

const (
	kim id.ID = 1 + iota
	lan
)

// world has two people. Kim is in Vietnam, 7 hours before UTC.
type world struct {
	*Service
	t     *testing.T
	ctx   context.Context
	d     *db.DB
	now   time.Time
	zones map[id.ID]string
	acts  map[id.ID][]Act
	asked int // how often the service asked for the acts
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: at("2027-03-03 12:00"), zones: map[id.ID]string{kim: "Asia/Ho_Chi_Minh", lan: ""}, acts: map[id.ID][]Act{}}
		s, err := New(d, Options{
			Kinds: []string{"practice.done"}, Now: func() time.Time { return w.now },
			Viewer: func(_ context.Context, person id.ID) (access.Viewer, error) {
				if _, ok := w.zones[person]; !ok {
					return access.Viewer{}, errs.New(errs.NotFound, "there is no such person")
				}
				return w.who(person), nil
			},
			Acts: func(_ context.Context, v access.Viewer, from, to time.Time) (list []Act, _ error) {
				w.asked++
				for _, a := range w.acts[v.User] {
					if !a.At.Before(from) && a.At.Before(to) {
						list = append(list, a)
					}
				}
				return list, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "rhythm", FS: (*Service)(nil).Migrations()})
}

// at reads a time in UTC.
func at(text string) time.Time {
	x, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		panic(err)
	}
	return x
}

func (w *world) who(person id.ID) access.Viewer {
	return access.Viewer{User: person, Zone: w.zones[person]}
}

// works adds acts, and sends the event of the last one.
func (w *world) works(person id.ID, card bool, times ...string) {
	w.t.Helper()
	for _, x := range times {
		w.acts[person] = append(w.acts[person], Act{at(x), card})
	}
	w.tell("practice.done", person, times[len(times)-1])
}

func (w *world) tell(kind string, person id.ID, when string) {
	w.t.Helper()
	if err := w.hear(w.ctx, event.Event{Kind: kind, Actor: person, Author: person, At: at(when)}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) state(person id.ID) State {
	w.t.Helper()
	s, err := w.Get(w.ctx, w.who(person))
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *world) days(person id.ID, want ...string) {
	w.t.Helper()
	got := w.state(person).Days
	ok := len(got) == len(want)
	for i := 0; ok && i < len(got); i++ {
		ok = got[i].String() == want[i]
	}
	if !ok {
		w.t.Errorf("the days are %v, want %v", got, want)
	}
}

func TestDays(t *testing.T) {
	each(t, func(w *world) {
		w.days(kim)
		w.works(kim, false, "2027-03-01 05:00")
		w.days(kim, "2027-03-01")
		// In Vietnam it is 3 at night here, and 4 in the morning there.
		w.works(kim, false, "2027-03-02 20:00")
		w.days(kim, "2027-03-01", "2027-03-02")
		w.works(kim, false, "2027-03-02 21:00")
		w.days(kim, "2027-03-01", "2027-03-02", "2027-03-03")
		// A second event of a day asks for nothing.
		n := w.asked
		w.works(kim, false, "2027-03-02 22:00")
		if w.asked != n {
			t.Error("the service asked again for a day that it has")
		}
		// A day does not go away with its work.
		w.acts[kim] = nil
		w.days(kim, "2027-03-01", "2027-03-02", "2027-03-03")
	})
}

func TestCards(t *testing.T) {
	each(t, func(w *world) {
		w.works(kim, true, "2027-03-01 05:00", "2027-03-01 05:01", "2027-03-01 05:02", "2027-03-01 05:03")
		w.days(kim)
		// The fifth answer of the day before does not help.
		w.works(kim, true, "2027-02-28 05:00")
		w.days(kim)
		w.works(kim, true, "2027-03-01 06:00")
		w.days(kim, "2027-03-01")
	})
}

func TestPast(t *testing.T) {
	each(t, func(w *world) {
		w.acts[kim] = []Act{{At: at("2027-01-05 05:00")}, {At: at("2027-02-10 05:00")}, {At: at("2027-02-10 07:00")}}
		w.days(kim, "2027-01-05", "2027-02-10")
		var stored int
		count := func() int {
			err := w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
				stored, err = tx.One[int]("SELECT COUNT(*) FROM rhythm_day")
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			return stored
		}
		if count() != 0 {
			t.Error("a look at the days changed something")
		}
		w.works(kim, false, "2027-03-01 05:00")
		if count() != 3 {
			t.Errorf("the first event stored %d days", stored)
		}
		w.days(kim, "2027-01-05", "2027-02-10", "2027-03-01")
	})
}

func TestNoZone(t *testing.T) {
	each(t, func(w *world) {
		w.works(lan, false, "2027-03-01 22:00")
		w.days(lan, "2027-03-01")
		if s, err := w.SetGoal(w.ctx, w.who(lan), 5); err != nil || s.Goal != 5 {
			t.Errorf("the goal is %d: %v", s.Goal, err)
		}
		// Now the browser says where Lan is, and there it was the next day.
		w.zones[lan] = "Asia/Tokyo"
		w.days(lan, "2027-03-02")
		w.tell("practice.done", lan, "2027-03-01 22:00")
		w.days(lan, "2027-03-02")
		if s := w.state(lan); s.Goal != 5 {
			t.Errorf("the goal is %d after the count of the days", s.Goal)
		}
		// Somebody without an account any more.
		w.tell("practice.done", 77, "2027-03-01 22:00")
	})
}

func TestGoalAndPause(t *testing.T) {
	each(t, func(w *world) {
		v := w.who(kim)
		if s := w.state(kim); s.Goal != 3 || s.Row != 0 || s.Paused || s.Since != s.Today {
			t.Errorf("the first state is %+v", s)
		}
		for _, n := range []int{-1, 0, 1, 8} {
			if _, err := w.SetGoal(w.ctx, v, n); errs.KindOf(err) != errs.Invalid {
				t.Errorf("a goal of %d days: %v", n, err)
			}
		}
		for _, n := range []int{7, 2} {
			if s, err := w.SetGoal(w.ctx, v, n); err != nil || s.Goal != n {
				t.Errorf("the goal is %d, want %d: %v", s.Goal, n, err)
			}
		}
		week := must("2027-03-01")
		for _, c := range []struct {
			from  day.Day
			weeks int
		}{{week, 0}, {week, 13}, {week - 7*8 - 1, 1}, {week + 7*26 + 7, 1}} {
			if _, err := w.Pause(w.ctx, v, c.from, c.weeks); errs.KindOf(err) != errs.Invalid {
				t.Errorf("a pause from %s for %d weeks: %v", c.from, c.weeks, err)
			}
		}
		pause := func(from day.Day, n int) State {
			s, err := w.Pause(w.ctx, v, from, n)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		pause(week+2, 2)
		pause(week+7, 2)
		s := pause(week-20, 1)
		if len(s.Pauses) != 2 || s.Pauses[0] != (Pause{week - 21, 1}) || s.Pauses[1] != (Pause{week, 3}) || !s.Paused {
			t.Errorf("the pauses are %v", s.Pauses)
		}
		s, err := w.Resume(w.ctx, v, week+16)
		if err != nil || len(s.Pauses) != 1 || s.Paused {
			t.Errorf("after the end of a pause: %+v, %v", s, err)
		}
		if s, err = w.Resume(w.ctx, v, week+16); err != nil || len(s.Pauses) != 1 {
			t.Errorf("a pause that is not there: %+v, %v", s, err)
		}
		if _, err := w.Get(w.ctx, access.Viewer{}); errs.KindOf(err) != errs.SignIn {
			t.Errorf("a visitor: %v", err)
		}
		if _, err := w.SetGoal(w.ctx, access.Viewer{}, 3); errs.KindOf(err) != errs.SignIn {
			t.Errorf("a goal of a visitor: %v", err)
		}
	})
}

func TestExportAndErase(t *testing.T) {
	each(t, func(w *world) {
		for _, x := range []id.ID{kim, lan} {
			w.zones[x] = "UTC"
			w.works(x, false, "2027-03-01 05:00")
			if _, err := w.SetGoal(w.ctx, w.who(x), 4); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Pause(w.ctx, w.who(x), must("2027-03-08"), 1); err != nil {
				t.Fatal(err)
			}
		}
		var b bytes.Buffer
		a := archive.New(&b)
		if err := w.Export(w.ctx, kim, a.Folder("rhythm")); err != nil {
			t.Fatal(err)
		}
		if err := a.Close("test"); err != nil {
			t.Fatal(err)
		}
		got := file(t, b.Bytes(), "rhythm/rhythm.json")
		want := `{"days":["2027-03-01"],"goals":[{"week":"2027-03-01","days":4}],"pauses":["2027-03-08"]}`
		if got != want {
			t.Errorf("the export is %s", got)
		}
		delete(w.acts, kim)
		w.tell("account.erased", kim, "2027-03-03 12:00")
		if s := w.state(kim); s.All != 0 || s.Goal != 3 || len(s.Pauses) != 0 {
			t.Errorf("after the end of the account: %+v", s)
		}
		if s := w.state(lan); s.All != 1 || s.Goal != 4 || len(s.Pauses) != 1 {
			t.Errorf("the state of another person: %+v", s)
		}
	})
}

// file returns a JSON file of an archive in one line.
func file(t *testing.T, b []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	text, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := json.Compact(&out, text); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestTogether(t *testing.T) {
	each(t, func(w *world) {
		w.zones[lan] = "Europe/Paris"
		w.works(kim, false, "2027-02-26 09:00", "2027-03-01 09:00", "2027-03-03 09:00")
		w.works(lan, false, "2027-03-02 09:00")
		first := day.Of(at("2027-03-01 12:00"))
		got, err := w.Together(w.ctx, []id.ID{kim, lan, 9}, first, first+6)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || !slices.Equal(got[kim], []day.Day{first, first + 2}) || !slices.Equal(got[lan], []day.Day{first + 1}) {
			t.Errorf("the days are %v", got)
		}
		if got, err = w.Together(w.ctx, nil, first, first+6); err != nil || len(got) != 0 {
			t.Errorf("the days of nobody are %v, %v", got, err)
		}
	})
}
