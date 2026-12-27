package list

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
	crowd // the first of many people without a name
)

type world struct {
	*Service
	t      *testing.T
	ctx    context.Context
	d      *db.DB
	now    time.Time
	hidden map[id.ID][]id.ID // whom a person muted or blocked
	blocks [][2]id.ID
	gone   []id.ID
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if i > 0 && !slices.Contains(w.gone, i) {
			out[i] = access.Person{ID: i, Handle: []string{"", "kim", "lan", "minh", "crowd"}[min(i, crowd)]}
		}
	}
	return out, nil
}

func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }

func (w *world) Hidden(_ context.Context, p id.ID) ([]id.ID, error) { return w.hidden[p], nil }

func (w *world) Blocks(_ context.Context, a, b id.ID) (bool, error) {
	return slices.Contains(w.blocks, [2]id.ID{a, b}) || slices.Contains(w.blocks, [2]id.ID{b, a}), nil
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), hidden: map[id.ID][]id.ID{}}
		s, err := New(d, Options{People: w, Now: func() time.Time {
			w.now = w.now.Add(time.Second)
			return w.now
		}})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "list", FS: (*Service)(nil).Migrations()})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(want errs.Kind, err error) {
	w.t.Helper()
	if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != want {
		w.t.Fatalf("the error is %v, want the kind %v", err, want)
	}
}

func as(p id.ID) access.Viewer { return access.Viewer{User: p} }

func (w *world) list(p id.ID, name string, public bool, people ...id.ID) id.ID {
	w.t.Helper()
	l, err := w.Create(w.ctx, as(p), Draft{Name: name, Public: public})
	w.ok(err)
	for _, x := range people {
		w.ok(w.Add(w.ctx, as(p), l.ID, x))
	}
	return l.ID
}

// names checks the names of lists.
func (w *world) names(want string, lists []List, err error) {
	w.t.Helper()
	w.ok(err)
	var got []string
	for _, l := range lists {
		got = append(got, l.Name)
	}
	if s := strings.Join(got, ","); s != want {
		w.t.Fatalf("the lists are %q, want %q", s, want)
	}
}

func (w *world) on(p, list id.ID, want ...id.ID) {
	w.t.Helper()
	got, err := w.Members(w.ctx, as(p), list)
	w.ok(err)
	if !slices.Equal(got, want) {
		w.t.Fatalf("the people are %v, want %v", got, want)
	}
}

func TestList(t *testing.T) {
	each(t, func(w *world) {
		l, err := w.Create(w.ctx, as(kim), Draft{Name: "  Topology\n\u202e people ", About: "They draw\twell"})
		w.ok(err)
		if l.Name != "Topology people" || l.About != "They draw well" || l.Public || !l.Mine || l.Owner.Handle != "kim" || l.People != 0 {
			t.Errorf("the list is %+v", l)
		}
		w.ok(w.Add(w.ctx, as(kim), l.ID, lan))
		w.ok(w.Add(w.ctx, as(kim), l.ID, lan)) // a second time changes nothing
		w.ok(w.Add(w.ctx, as(kim), l.ID, minh))
		w.ok(w.Add(w.ctx, as(kim), l.ID, kim)) // your own posts can be there too
		w.on(kim, l.ID, kim, minh, lan)
		w.ok(w.Remove(w.ctx, as(kim), l.ID, minh))
		w.ok(w.Remove(w.ctx, as(kim), l.ID, minh))
		w.on(kim, l.ID, kim, lan)
		w.ok(w.Add(w.ctx, as(kim), l.ID, minh)) // the owner took this person off, so the owner can add them again
		people, err := w.Service.People(w.ctx, as(kim), l.ID)
		w.ok(err)
		if len(people) != 3 || people[0].Handle != "minh" {
			t.Errorf("the people are %v", people)
		}

		// Nobody else can see a private list, or learn that it is there.
		for _, v := range []access.Viewer{as(lan), {}} {
			_, err := w.Get(w.ctx, v, l.ID)
			w.kind(errs.NotFound, err)
			_, err = w.Members(w.ctx, v, l.ID)
			w.kind(errs.NotFound, err)
			w.names("", must(w.Of(w.ctx, v, kim)), nil)
		}
		w.kind(errs.NotFound, w.Add(w.ctx, as(lan), l.ID, lan))
		w.kind(errs.NotFound, w.Remove(w.ctx, as(lan), l.ID, lan))
		w.kind(errs.NotFound, w.Follow(w.ctx, as(lan), l.ID))
		w.kind(errs.NotFound, w.Delete(w.ctx, as(lan), l.ID))
		w.names("", must(w.With(w.ctx, as(lan))), nil)

		name, about, yes := "Knots", "", true
		l, err = w.Edit(w.ctx, as(kim), l.ID, Edit{Name: &name, About: &about, Public: &yes})
		w.ok(err)
		if l.Name != "Knots" || l.About != "" || !l.Public || l.People != 3 {
			t.Errorf("the list is %+v", l)
		}
		l, err = w.Get(w.ctx, as(lan), l.ID)
		w.ok(err)
		if l.Mine || l.Follows || !l.On {
			t.Errorf("for another person, the list is %+v", l)
		}
		_, err = w.Edit(w.ctx, as(lan), l.ID, Edit{Name: &about})
		w.kind(errs.Denied, err)
		_, err = w.Edit(w.ctx, as(kim), l.ID, Edit{Name: &about})
		w.kind(errs.Invalid, err)
		w.kind(errs.Denied, w.Delete(w.ctx, as(lan), l.ID))
		w.ok(w.Delete(w.ctx, as(kim), l.ID))
		_, err = w.Get(w.ctx, as(kim), l.ID)
		w.kind(errs.NotFound, err)
	})
}

func must(l []List, err error) []List {
	if err != nil {
		panic(err)
	}
	return l
}

func TestWrong(t *testing.T) {
	each(t, func(w *world) {
		l := w.list(kim, "Topology", true)
		_, err := w.Create(w.ctx, access.Viewer{}, Draft{Name: "x"})
		w.kind(errs.SignIn, err)
		_, err = w.Create(w.ctx, as(kim), Draft{Name: " \n "})
		w.kind(errs.Invalid, err)
		_, err = w.Create(w.ctx, as(kim), Draft{Name: strings.Repeat("ố", MaxName+1)})
		w.kind(errs.Invalid, err)
		_, err = w.Create(w.ctx, as(kim), Draft{Name: strings.Repeat("ố", MaxName), About: strings.Repeat("ố", MaxAbout+1)})
		w.kind(errs.Invalid, err)
		w.kind(errs.SignIn, w.Add(w.ctx, access.Viewer{}, l, lan))
		w.kind(errs.SignIn, w.Follow(w.ctx, access.Viewer{}, l))
		w.kind(errs.Invalid, w.Follow(w.ctx, as(kim), l))
		w.gone = []id.ID{lan}
		w.kind(errs.NotFound, w.Add(w.ctx, as(kim), l, lan))
		w.kind(errs.NotFound, w.Add(w.ctx, as(kim), 99, minh))
		_, err = w.Followed(w.ctx, access.Viewer{})
		w.kind(errs.SignIn, err)
	})
}

func TestLimits(t *testing.T) {
	each(t, func(w *world) {
		var last id.ID
		for i := range MaxLists {
			last = w.list(kim, fmt.Sprintf("%03d", i), true)
			w.ok(w.Follow(w.ctx, as(minh), last))
		}
		_, err := w.Create(w.ctx, as(kim), Draft{Name: "one more"})
		w.kind(errs.Conflict, err)
		more := w.list(lan, "of another person", true)
		w.kind(errs.Conflict, w.Follow(w.ctx, as(minh), more))
		w.ok(w.Follow(w.ctx, as(minh), last)) // it is one of the 100

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			for i := range MaxPeople {
				if _, err := tx.Exec("INSERT INTO list_member (list, person, at, gone) VALUES (?, ?, ?, 0)", more, crowd+id.ID(i), i); err != nil {
					return err
				}
			}
			return nil
		}))
		w.kind(errs.Conflict, w.Add(w.ctx, as(lan), more, kim))
		w.ok(w.Add(w.ctx, as(lan), more, crowd))
	})
}

func TestFollow(t *testing.T) {
	each(t, func(w *world) {
		l := w.list(kim, "Topology", true, minh)
		w.ok(w.Follow(w.ctx, as(lan), l))
		w.ok(w.Follow(w.ctx, as(lan), l))
		w.names("Topology", must(w.Followed(w.ctx, as(lan))), nil)
		if got, err := w.Get(w.ctx, as(lan), l); err != nil || !got.Follows || got.On {
			t.Errorf("the list is %+v, %v", got, err)
		}
		w.hidden[lan] = []id.ID{kim} // a mute hides the list, and does not end the follow
		w.names("", must(w.Followed(w.ctx, as(lan))), nil)
		delete(w.hidden, lan)

		no, yes := false, true
		_, err := w.Edit(w.ctx, as(kim), l, Edit{Public: &no})
		w.ok(err)
		w.names("", must(w.Followed(w.ctx, as(lan))), nil)
		_, err = w.Edit(w.ctx, as(kim), l, Edit{Public: &yes})
		w.ok(err)
		w.names("", must(w.Followed(w.ctx, as(lan))), nil) // the follow does not come back

		w.ok(w.Follow(w.ctx, as(lan), l))
		w.ok(w.Unfollow(w.ctx, as(lan), l))
		w.names("", must(w.Followed(w.ctx, as(lan))), nil)
	})
}

// A person can leave a public list, and the owner cannot add them again.
func TestLeave(t *testing.T) {
	each(t, func(w *world) {
		l := w.list(kim, "Topology", true, lan, minh)
		w.names("Topology", must(w.With(w.ctx, as(lan))), nil)
		w.kind(errs.Denied, w.Remove(w.ctx, as(lan), l, minh))
		w.ok(w.Remove(w.ctx, as(lan), l, lan))
		w.ok(w.Remove(w.ctx, as(lan), l, lan))
		w.names("", must(w.With(w.ctx, as(lan))), nil)
		w.on(kim, l, minh)
		w.kind(errs.Denied, w.Add(w.ctx, as(kim), l, lan))
		w.ok(w.Remove(w.ctx, as(kim), l, lan)) // this does not take the mark away
		w.kind(errs.Denied, w.Add(w.ctx, as(kim), l, lan))
	})
}

func TestBlocks(t *testing.T) {
	each(t, func(w *world) {
		bus := event.NewBus(w.d, nil)
		w.Subscribe(bus)
		l := w.list(kim, "Topology", true, lan, minh)
		other := w.list(lan, "Algebra", true, kim, minh)
		w.ok(w.Follow(w.ctx, as(kim), other))
		w.hidden[minh] = []id.ID{lan}
		w.on(minh, l, minh)
		w.on(kim, l, minh, lan)

		w.blocks = [][2]id.ID{{lan, kim}}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			return event.Append(tx, event.Event{Kind: "account.blocked", Actor: lan, Object: ref.Of(ref.User, kim), Author: kim}, nil)
		}))
		_, err := w.Get(w.ctx, as(lan), l)
		w.kind(errs.NotFound, err)
		w.names("", must(w.Of(w.ctx, as(lan), kim)), nil)
		w.kind(errs.NotFound, w.Follow(w.ctx, as(lan), l))
		w.kind(errs.Denied, w.Add(w.ctx, as(kim), l, lan))
		w.ok(bus.Drain(w.ctx))
		w.on(kim, l, minh)
		w.on(lan, other, minh)
		w.blocks = nil
		w.names("", must(w.Followed(w.ctx, as(kim))), nil)
	})
}

func TestPlaces(t *testing.T) {
	each(t, func(w *world) {
		w.list(kim, "b", false, lan)
		w.list(kim, "A", true)
		w.list(minh, "c", true, lan)
		places, err := w.Places(w.ctx, as(kim), lan)
		w.ok(err)
		if len(places) != 2 || places[0].Name != "A" || places[0].Has || places[1].Name != "b" || !places[1].Has {
			t.Errorf("the places are %+v", places)
		}
		w.names("A", must(w.Of(w.ctx, as(lan), kim)), nil)
		w.names("A,b", must(w.Of(w.ctx, as(kim), kim)), nil)
	})
}

func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		var got []string
		bus := event.NewBus(w.d, nil)
		bus.On("test", nil, func(_ context.Context, e event.Event) error {
			if e.Kind == "list.added" && e.Level != access.Private {
				t.Errorf("everybody hears of %+v", e)
			}
			got = append(got, fmt.Sprintf("%s %d", strings.TrimPrefix(e.Kind, "list."), e.Author))
			return nil
		})
		l, yes := w.list(kim, "Topology", false, lan, kim), true // a private list tells nobody
		_, err := w.Edit(w.ctx, as(kim), l, Edit{Public: &yes})
		w.ok(err)
		w.ok(w.Add(w.ctx, as(kim), l, minh))
		w.ok(w.Add(w.ctx, as(kim), l, minh))
		w.ok(w.Delete(w.ctx, as(kim), l))
		w.ok(bus.Drain(w.ctx))
		if s := strings.Join(got, ","); s != "made 1,added 2,changed 1,added 3,deleted 1" {
			t.Errorf("the events are %s", s)
		}
	})
}

func TestCards(t *testing.T) {
	each(t, func(w *world) {
		open, closed := ref.Of(ref.List, w.list(kim, "Topology", true)), ref.Of(ref.List, w.list(kim, "Secret", false))
		cards, err := w.Resolve(w.ctx, as(lan), []ref.Ref{open, closed, {Kind: ref.List, Key: "nothing"}})
		w.ok(err)
		if c := cards[open]; len(cards) != 1 || c.Title != "Topology" || c.Subtitle != "@kim" || c.URL != "/lists/"+open.Key || c.Author != kim {
			t.Errorf("the cards are %v", cards)
		}
		cards, err = w.Resolve(w.ctx, as(kim), []ref.Ref{open, closed})
		w.ok(err)
		if len(cards) != 2 {
			t.Errorf("the cards of the owner are %v", cards)
		}
	})
}

func TestExportAndErase(t *testing.T) {
	each(t, func(w *world) {
		w.list(lan, "Algebra", false, kim, minh)
		l := w.list(kim, "Topology", true, lan, minh)
		w.ok(w.Follow(w.ctx, as(lan), l))

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, lan, z.Folder("list")))
		w.ok(z.Close("Test"))
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		w.ok(err)
		f, err := zr.Open("list/lists.json")
		w.ok(err)
		out, err := io.ReadAll(f)
		w.ok(err)
		if s := strings.Join(strings.Fields(string(out)), ""); !strings.Contains(s, `"handles":["minh","kim"]`) || !strings.Contains(s, "Topology") {
			t.Errorf("the export is %s", s)
		}

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.names("", must(w.Of(w.ctx, as(lan), lan)), nil)
		w.names("", must(w.With(w.ctx, as(kim))), nil)
		w.names("", must(w.Followed(w.ctx, as(lan))), nil)
		w.on(kim, l, minh)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		n := 0
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err = tx.One[int]("SELECT (SELECT COUNT(*) FROM list_list) + (SELECT COUNT(*) FROM list_member) + (SELECT COUNT(*) FROM list_follow)")
			return err
		}))
		if n != 0 {
			t.Errorf("%d rows stay", n)
		}
	})
}
