package meet

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota // plans the meetings
	lan
	minh // is not in the group
)

const (
	circle id.ID = 100 // a group
	board  id.ID = 200 // a channel of it
	second id.ID = 201 // another one
)

type world struct {
	*Service
	t      *testing.T
	d      *db.DB
	now    time.Time
	rights map[[2]id.ID]Rights // of a person in a channel
	aud    access.Audience
	stop   id.ID  // who may not write
	asked  func() // runs each time that the service asks for a channel
}

func (w *world) as(p id.ID) access.Viewer {
	v := access.Viewer{User: p}
	if w.rights[[2]id.ID{p, board}].Read && p != 0 {
		v.Spaces = []id.ID{circle}
	}
	return v
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(err error, want errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Fatalf("got the error %v, want the kind %v", err, want)
	}
}

func (w *world) make(p id.ID, d Draft) []Meeting {
	w.t.Helper()
	list, err := w.Make(w.t.Context(), w.as(p), d)
	w.ok(err)
	return list
}

// next returns the titles and the hours of the meetings of a channel that are not over.
func (w *world) next(p, channel id.ID) string {
	w.t.Helper()
	_, list, err := w.Next(w.t.Context(), w.as(p), channel)
	w.ok(err)
	return lines(list)
}

func (w *world) mine(p id.ID) string {
	w.t.Helper()
	list, err := w.Mine(w.t.Context(), w.as(p))
	w.ok(err)
	return lines(list)
}

func lines(list []Meeting) string {
	var out []string
	for _, m := range list {
		out = append(out, m.Title+" "+m.Local().Format("02 Jan 15:04"))
	}
	return strings.Join(out, ", ")
}

var sets = []db.Set{event.Migrations, access.Migrations, {Feature: "meet", FS: files}}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{
			t: t, d: d, now: time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC), aud: access.In(circle), asked: func() {},
			rights: map[[2]id.ID]Rights{{kim, board}: {true, true, true}, {lan, board}: {true, false, true}, {kim, second}: {true, true, true}, {lan, second}: {true, false, true}},
		}
		ids, err := id.NewSource(1, nil)
		w.ok(err)
		w.Service, err = New(d, Options{
			Channels: func(_ context.Context, v access.Viewer, x id.ID) (Channel, error) {
				w.asked()
				return Channel{ID: x, Name: "Plan", Group: ref.Card{Ref: ref.Of(ref.Group, circle), Title: "Topology"}, Audience: w.aud, Rights: w.rights[[2]id.ID{v.User, x}]}, nil
			},
			Viewer: func(_ context.Context, p id.ID) (access.Viewer, error) {
				if p == minh {
					return access.Viewer{}, errs.New(errs.NotFound, "there is no such person")
				}
				return w.as(p), nil
			},
			Members: func(_ context.Context, _ access.Viewer, _ ref.Ref, people []id.ID) (out []access.Person, err error) {
				for _, p := range people {
					if w.rights[[2]id.ID{p, board}].Come {
						out = append(out, access.Person{ID: p, Handle: map[id.ID]string{kim: "kim", lan: "lan"}[p]})
					}
				}
				return out, nil
			},
			MayWrite: func(_ context.Context, v access.Viewer) error {
				if v.User == w.stop {
					return errs.New(errs.Denied, "you cannot write now")
				}
				return nil
			},
			IDs: ids, Now: func() time.Time { return w.now },
		})
		w.ok(err)
		fn(w)
	}, sets...)
}

func at(day, hour int) time.Time { return time.Date(2027, 3, day, hour, 0, 0, 0, time.UTC) }

func TestMeetings(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		one := w.make(kim, Draft{Channel: board, Title: " Chapter\n 2 ", Starts: at(3, 19), Place: "https://call.example.org/x?a=1", Note: "Bring the exercises.\r\nAll of them."})[0]
		if one.Title != "Chapter 2" || one.Minutes() != 60 || one.Zone != "UTC" || one.Series != 0 || one.Link() != "https://call.example.org/x?a=1" || one.Note != "Bring the exercises.\nAll of them." || !one.Edit {
			w.t.Errorf("got %+v", one)
		}
		w.make(kim, Draft{Channel: second, Title: "Talk", Starts: at(2, 9), Place: "Room 5"})
		if got := w.next(lan, board); got != "Chapter 2 03 Mar 19:00" {
			w.t.Errorf("got %q", got)
		}
		if got := w.mine(lan); got != "Talk 02 Mar 09:00, Chapter 2 03 Mar 19:00" {
			w.t.Errorf("got %q", got)
		}
		seen, c, err := w.Get(ctx, w.as(lan), one.ID)
		w.ok(err)
		if seen.Edit || c.Name != "Plan" || seen.Group.Title != "Topology" {
			w.t.Errorf("got %+v in %+v", seen, c)
		}

		// A person outside the group finds nothing.
		_, _, err = w.Get(ctx, w.as(minh), one.ID)
		w.kind(err, errs.NotFound)
		_, _, err = w.Next(ctx, w.as(minh), board)
		w.kind(err, errs.NotFound)
		if got := w.mine(minh); got != "" {
			w.t.Errorf("got %q", got)
		}
		_, err = w.Mine(ctx, access.Viewer{})
		w.kind(err, errs.SignIn)

		// Only a person with the right changes a meeting, and only the version that they read.
		title, later, minutes := "Chapter 3", at(4, 20), 90
		_, err = w.Change(ctx, w.as(lan), one.ID, Change{Version: 1, Title: &title})
		w.kind(err, errs.Denied)
		_, err = w.Make(ctx, w.as(lan), Draft{Channel: board, Title: "x", Starts: at(3, 19)})
		w.kind(err, errs.Denied)
		w.kind(w.Delete(ctx, w.as(lan), one.ID, false), errs.Denied)
		two, err := w.Change(ctx, w.as(kim), one.ID, Change{Version: 1, Title: &title, Starts: &later, Minutes: &minutes})
		w.ok(err)
		if two.Version != 2 || two.Minutes() != 90 || two.Place != one.Place || !two.Starts.Equal(later) {
			w.t.Errorf("got %+v", two)
		}
		_, err = w.Change(ctx, w.as(kim), one.ID, Change{Version: 1, Title: &title})
		w.kind(err, errs.Conflict)
		w.stop = kim
		w.kind(w.Delete(ctx, w.as(kim), one.ID, false), errs.Denied)
		w.stop = 0

		// A meeting goes on until its end, and then it is a past one.
		w.now = at(4, 21)
		if got := w.next(kim, board); got != "Chapter 3 04 Mar 20:00" {
			w.t.Errorf("got %q", got)
		}
		w.now = at(6, 0)
		_, past, more, err := w.Past(ctx, w.as(lan), board, 0)
		w.ok(err)
		if w.next(kim, board) != "" || lines(past) != "Chapter 3 04 Mar 20:00" || more {
			w.t.Errorf("got %q", lines(past))
		}
		note := "We did it." // the note of an old meeting can still change
		_, err = w.Change(ctx, w.as(kim), one.ID, Change{Version: 2, Note: &note})
		w.ok(err)
		w.ok(w.Delete(ctx, w.as(kim), one.ID, true))
		w.kind(w.Delete(ctx, w.as(kim), one.ID, false), errs.NotFound)
	})
}

// The members of a group say that they come to a meeting.
func TestCome(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		list := w.make(kim, Draft{Channel: board, Title: "Circle", Starts: at(3, 19), Weeks: 2})
		one, two := list[0].ID, list[1].ID
		comes := func(p, meeting id.ID) string {
			w.t.Helper()
			c, err := w.Coming(ctx, w.as(p), meeting)
			w.ok(err)
			var out []string
			for _, x := range c.People {
				out = append(out, x.Handle)
			}
			if c.Me {
				out = append(out, "me")
			}
			return strings.Join(out, " ")
		}
		w.ok(w.Come(ctx, w.as(lan), one, true))
		w.ok(w.Come(ctx, w.as(lan), one, true))
		w.ok(w.Come(ctx, w.as(lan), two, true))
		w.ok(w.Come(ctx, w.as(kim), one, true))
		if a, b := comes(kim, one), comes(lan, two); a != "kim lan me" || b != "lan me" {
			w.t.Errorf("got %q and %q", a, b)
		}
		w.ok(w.Come(ctx, w.as(kim), one, false))
		if got := comes(kim, one); got != "lan" {
			w.t.Errorf("got %q", got)
		}

		// A person who can only read the channel sees no names and cannot come.
		w.rights[[2]id.ID{minh, board}] = Rights{Read: true}
		if got := comes(minh, one); got != "" {
			w.t.Errorf("a person who is not a member sees %q", got)
		}
		w.kind(w.Come(ctx, w.as(minh), one, true), errs.Denied)
		delete(w.rights, [2]id.ID{minh, board})
		w.kind(w.Come(ctx, w.as(minh), one, true), errs.NotFound)

		// Another title changes nothing. For another time each person has to say it again.
		title, later := "First", at(3, 20)
		_, err := w.Change(ctx, w.as(kim), one, Change{Version: 1, Title: &title})
		w.ok(err)
		if got := comes(kim, one); got != "lan" {
			w.t.Errorf("got %q", got)
		}
		_, err = w.Change(ctx, w.as(kim), one, Change{Version: 2, Starts: &later})
		w.ok(err)
		if a, b := comes(kim, one), comes(kim, two); a != "" || b != "lan" {
			w.t.Errorf("got %q and %q", a, b)
		}

		// A person who left the group is not in the list, and nobody comes to a meeting that is over.
		w.rights[[2]id.ID{lan, board}] = Rights{Read: true}
		if got := comes(kim, two); got != "" {
			w.t.Errorf("got %q", got)
		}
		w.now = at(4, 0)
		w.kind(w.Come(ctx, w.as(kim), one, true), errs.Conflict)

		// Nothing stays of a meeting that is deleted, or of a person who is.
		left := func() int {
			w.t.Helper()
			n := 0
			w.ok(w.d.Read(ctx, func(tx *db.Tx) (err error) {
				n, err = tx.One[int]("SELECT COUNT(*) FROM meet_come")
				return err
			}))
			return n
		}
		w.ok(w.Come(ctx, w.as(kim), two, true))
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		if n := left(); n != 1 {
			w.t.Errorf("%d words stay", n)
		}
		w.ok(w.Delete(ctx, w.as(kim), two, false))
		if n := left(); n != 0 {
			w.t.Errorf("%d words stay", n)
		}
		three := w.make(kim, Draft{Channel: board, Title: "Last", Starts: at(5, 19)})[0].ID
		w.ok(w.Come(ctx, w.as(kim), three, true))
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Shift(tx, board, access.Audience{}) }))
		if n := left(); n != 0 {
			w.t.Errorf("%d words stay", n)
		}
	})
}

func TestSeries(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		// The clocks in Berlin change on 28 March 2027. The meeting stays at seven in the evening.
		start, err := At("2027-03-15T19:00", "Europe/Berlin")
		w.ok(err)
		list := w.make(kim, Draft{Channel: board, Title: "Circle", Starts: start, Zone: "Europe/Berlin", Weeks: 4})
		if got := w.next(lan, board); got != "Circle 15 Mar 19:00, Circle 22 Mar 19:00, Circle 29 Mar 19:00, Circle 05 Apr 19:00" {
			w.t.Errorf("got %q", got)
		}
		if a, b := list[1].Starts.Hour(), list[2].Starts.Hour(); a != 18 || b != 17 {
			w.t.Errorf("got the hours %d and %d in UTC", a, b)
		}
		for _, m := range list {
			if m.Series != list[0].ID || m.Minutes() != 60 {
				w.t.Errorf("got %+v", m)
			}
		}
		w.ok(w.Delete(ctx, w.as(kim), list[1].ID, false))
		w.ok(w.Delete(ctx, w.as(kim), list[2].ID, true))
		if got := w.next(lan, board); got != "Circle 15 Mar 19:00" {
			w.t.Errorf("got %q", got)
		}
	})
}

func TestDraft(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		for field, d := range map[string]Draft{
			"title":   {Starts: at(3, 19), Title: " "},
			"title ":  {Starts: at(3, 19), Title: strings.Repeat("ộ", MaxTitle+1)},
			"place":   {Starts: at(3, 19), Title: "x", Place: strings.Repeat("x", MaxPlace+1)},
			"note":    {Starts: at(3, 19), Title: "x", Note: strings.Repeat("x", MaxNote+1)},
			"zone":    {Starts: at(3, 19), Title: "x", Zone: "Local"},
			"zone ":   {Starts: at(3, 19), Title: "x", Zone: "Mars/Olympus"},
			"minutes": {Starts: at(3, 19), Title: "x", Minutes: -1},
			"weeks":   {Starts: at(3, 19), Title: "x", Weeks: MaxWeeks + 1},
			"starts":  {Title: "x"},
			"starts ": {Starts: at(3, 19).AddDate(3, 0, 0), Title: "x"},
		} {
			d.Channel = board
			_, err := w.Make(ctx, w.as(kim), d)
			w.kind(err, errs.Invalid)
			if e, ok := errors.AsType[*errs.Error](err); !ok || e.Field != strings.TrimSpace(field) {
				w.t.Errorf("got the error %v for the field %s", err, field)
			}
		}
		for range MaxUpcoming / 50 {
			w.make(kim, Draft{Channel: board, Title: "x", Starts: at(3, 19), Weeks: 50})
		}
		_, err := w.Make(ctx, w.as(kim), Draft{Channel: board, Title: "x", Starts: at(3, 19)})
		w.kind(err, errs.Conflict)

		// The old ones come in parts.
		w.now = at(3, 19).AddDate(2, 0, 0)
		var last id.ID
		n := 0
		for part := 1; ; part++ {
			_, list, more, err := w.Past(ctx, w.as(lan), board, last)
			w.ok(err)
			if !slices.IsSortedFunc(list, func(a, b Meeting) int { return b.Starts.Compare(a.Starts) }) {
				w.t.Error("the meetings are not in the order of their days")
			}
			if n += len(list); !more {
				break
			}
			last = list[len(list)-1].ID
		}
		if n != MaxUpcoming {
			w.t.Errorf("got %d old meetings", n)
		}
	})
}

func TestShift(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.make(kim, Draft{Channel: board, Title: "Circle", Starts: at(3, 19)})
		w.make(kim, Draft{Channel: second, Title: "Talk", Starts: at(3, 20)})
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Shift(tx, board, access.In(board)) }))
		if got := w.mine(lan); got != "Talk 03 Mar 20:00" {
			w.t.Errorf("got %q", got)
		}

		// The channel closes while a person makes a meeting there: the new one has the new audience.
		times := 0
		w.asked = func() {
			if times++; times == 2 {
				w.aud = access.In(second)
			}
		}
		w.make(kim, Draft{Channel: second, Title: "More", Starts: at(3, 21)})
		if got := w.mine(lan); got != "" {
			w.t.Errorf("got %q", got)
		}

		// The person leaves the group in that moment: only their new meeting goes away.
		times = 0
		w.asked = func() {
			if times++; times == 2 {
				delete(w.rights, [2]id.ID{kim, second})
			}
		}
		_, err := w.Make(ctx, w.as(kim), Draft{Channel: second, Title: "Lost", Starts: at(3, 22)})
		w.kind(err, errs.NotFound)
		if got := w.next(lan, second); got != "Talk 03 Mar 20:00, More 03 Mar 21:00" {
			w.t.Errorf("got %q", got)
		}
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Shift(tx, second, access.Audience{}) }))
		if got := w.next(lan, second); got != "" {
			w.t.Errorf("got %q", got)
		}
	})
}

func TestCalendar(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.make(kim, Draft{Channel: board, Title: "Circle", Starts: at(3, 19)})
		w.make(kim, Draft{Channel: board, Title: "Before", Starts: at(1, 9)})
		titles := func(secret string) string {
			w.t.Helper()
			list, err := w.ByCalendar(ctx, secret)
			w.ok(err)
			return lines(list)
		}
		if made, err := w.CalendarMade(ctx, w.as(lan)); err != nil || !made.IsZero() {
			w.t.Errorf("got %v and %v", made, err)
		}
		old, err := w.NewCalendar(ctx, w.as(lan))
		w.ok(err)
		w.now = at(20, 0) // a meeting that is over stays there for some time
		if got := titles(old); got != "Before 01 Mar 09:00, Circle 03 Mar 19:00" {
			w.t.Errorf("got %q", got)
		}
		secret, err := w.NewCalendar(ctx, w.as(lan))
		w.ok(err)
		_, err = w.ByCalendar(ctx, old)
		w.kind(err, errs.NotFound)
		if made, err := w.CalendarMade(ctx, w.as(lan)); err != nil || made.IsZero() {
			w.t.Errorf("got %v and %v", made, err)
		}

		// A person who leaves the group loses its meetings at once.
		delete(w.rights, [2]id.ID{lan, board})
		if got := titles(secret); got != "" {
			w.t.Errorf("got %q", got)
		}
		w.ok(w.StopCalendar(ctx, w.as(lan)))
		_, err = w.ByCalendar(ctx, secret)
		w.kind(err, errs.NotFound)

		// The calendar of a person who is gone, and a secret of another thing.
		secret, err = w.NewCalendar(ctx, w.as(minh))
		w.ok(err)
		_, err = w.ByCalendar(ctx, secret)
		w.kind(err, errs.NotFound)
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error {
			_, secret, err = access.NewLink(tx, kim, ref.Of(ref.Note, id.ID(7)), time.Time{})
			return err
		}))
		_, err = w.ByCalendar(ctx, secret)
		w.kind(err, errs.NotFound)
	})
}
