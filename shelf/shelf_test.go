package shelf

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota // looks after the shelf
	lan
	minh
	thu // is not in the group
)

const (
	group id.ID = 100
	notes id.ID = 200 // the shelf
	other id.ID = 201 // another shelf of the group
)

var (
	member = Rights{Read: true, Write: true}
	staff  = Rights{Read: true, Write: true, Delete: true}
	guest  = Rights{Read: true}

	lines  = ref.Of(ref.Note, id.ID(1001)) // a note of lan
	planes = ref.Of(ref.Note, id.ID(1002)) // a note of minh
	essay  = ref.Of(ref.Article, id.ID(1003))
)

type world struct {
	*Service
	t      *testing.T
	ctx    context.Context
	d      *db.DB
	rights map[[2]id.ID]Rights // of a person on a shelf
	owner  map[ref.Ref]id.ID   // of the notes that exist, and zero for an article
	hides  [][2]id.ID
	stop   id.ID // who may not write
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		out[i] = access.Person{ID: i, Handle: []string{"", "kim", "lan", "minh", "thu"}[i]}
	}
	return out, nil
}

func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }

func (w *world) Hidden(_ context.Context, p id.ID) (out []id.ID, err error) {
	for _, h := range w.hides {
		if h[0] == p {
			out = append(out, h[1])
		}
	}
	return out, nil
}

func (w *world) Blocks(context.Context, id.ID, id.ID) (bool, error) { return false, nil }

func (w *world) shelf(p, x id.ID) Shelf {
	return Shelf{ID: x, Name: "Notes", Group: ref.Card{Ref: ref.Of(ref.Group, group), Title: "Topology"}, Rights: w.rights[[2]id.ID{p, x}]}
}

var sets = []db.Set{event.Migrations, {Feature: "shelf", FS: files}}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{
			t: t, ctx: t.Context(), d: d,
			rights: map[[2]id.ID]Rights{
				{kim, notes}: staff, {lan, notes}: member, {minh, notes}: member, {thu, notes}: guest, {0, notes}: guest,
				{kim, other}: staff, {lan, other}: member,
			},
			owner: map[ref.Ref]id.ID{lines: lan, planes: minh, essay: 0},
		}
		ids, err := id.NewSource(1, nil)
		w.ok(err)
		w.Service, err = New(d, Options{
			Shelves: func(_ context.Context, v access.Viewer, x id.ID) (Shelf, error) { return w.shelf(v.User, x), nil },
			Open: func(_ context.Context, v access.Viewer) (out []Shelf, err error) {
				for _, x := range []id.ID{notes, other} {
					if s := w.shelf(v.User, x); s.Rights.Write {
						out = append(out, s)
					}
				}
				return out, nil
			},
			Mine: func(_ context.Context, v access.Viewer, thing ref.Ref) (bool, error) {
				who, ok := w.owner[thing]
				return ok && (who == 0 || who == v.User), nil
			},
			Cards: func(_ context.Context, _ access.Viewer, things []ref.Ref) (map[ref.Ref]ref.Card, error) {
				out := map[ref.Ref]ref.Card{}
				for _, x := range things {
					if _, ok := w.owner[x]; ok {
						out[x] = ref.Card{Ref: x, Title: x.Key, URL: "/there/" + x.Key}
					}
				}
				return out, nil
			},
			Text: func(_ context.Context, _ access.Viewer, _ doc.View, thing ref.Ref) (Text, error) {
				return Text{Author: access.Person{ID: w.owner[thing]}, HTML: "<p>text</p>"}, nil
			},
			Member: func(_ context.Context, p, g id.ID) (bool, error) {
				return g == group && w.rights[[2]id.ID{p, notes}].Write, nil
			},
			People: w,
			MayWrite: func(_ context.Context, v access.Viewer) error {
				if v.User == w.stop {
					return errs.New(errs.Denied, "you are stopped")
				}
				return nil
			},
			IDs: ids,
		})
		w.ok(err)
		w.opt.Pace.PerMinute, w.opt.Pace.Burst = 1e6, 1e6
		fn(w)
	}, sets...)
}

func as(p id.ID) access.Viewer { return access.Viewer{User: p} }

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(want errs.Kind, err error) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Fatalf("got the error %v, want the kind %v", err, want)
	}
}

func (w *world) put(p, x id.ID, thing ref.Ref) Entry {
	w.t.Helper()
	e, err := w.Put(w.ctx, as(p), x, thing)
	w.ok(err)
	return e
}

// has checks the things on a shelf as a person sees them.
func (w *world) has(p, x id.ID, want ...ref.Ref) {
	w.t.Helper()
	page, err := w.List(w.ctx, as(p), x, 0)
	w.ok(err)
	var got []ref.Ref
	for _, e := range page.Entries {
		got = append(got, e.Thing)
	}
	if !slices.Equal(got, want) {
		w.t.Fatalf("the shelf has %v, want %v", got, want)
	}
}

func (w *world) event(kind string, object ref.Ref, person id.ID) {
	w.t.Helper()
	bus := event.NewBus(w.d, nil)
	w.Subscribe(bus)
	w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
		return event.Append(tx, event.Event{Kind: kind, Object: object, Actor: person, Author: person}, nil)
	}))
	w.ok(bus.Drain(w.ctx))
}

func TestShelf(t *testing.T) {
	each(t, func(w *world) {
		w.has(kim, notes)
		first := w.put(lan, notes, lines)
		if first.By.Handle != "lan" || !first.Take || first.URL != URL(first.ID) || first.At.IsZero() {
			t.Fatalf("the entry is %+v", first)
		}
		w.put(lan, notes, essay)
		w.has(kim, notes, essay, lines)
		w.has(thu, notes, essay, lines)
		w.has(0, notes, essay, lines)
		w.has(kim, other)

		_, err := w.Put(w.ctx, as(minh), notes, essay)
		w.kind(errs.Conflict, err)
		_, err = w.Put(w.ctx, as(minh), notes, lines)
		w.kind(errs.Denied, err)
		_, err = w.Put(w.ctx, as(thu), notes, essay)
		w.kind(errs.Denied, err)
		_, err = w.Put(w.ctx, as(thu), other, essay)
		w.kind(errs.NotFound, err)
		_, err = w.Put(w.ctx, as(0), notes, essay)
		w.kind(errs.SignIn, err)
		w.stop = lan
		_, err = w.Put(w.ctx, as(lan), other, lines)
		w.kind(errs.Denied, err)
		w.has(kim, other)
		_, err = w.List(w.ctx, as(minh), other, 0)
		w.kind(errs.NotFound, err)
	})
}

func TestRead(t *testing.T) {
	each(t, func(w *world) {
		note, article := w.put(lan, notes, lines), w.put(lan, notes, essay)
		if article.URL != "/there/"+essay.Key {
			t.Fatalf("the address of the article is %s", article.URL)
		}
		e, x, text, err := w.Read(w.ctx, as(thu), doc.View{}, note.ID)
		w.ok(err)
		if e.Thing != lines || e.Take || x.ID != notes || text.Author.ID != lan || text.HTML == "" {
			t.Fatalf("got %+v on %+v with %+v", e, x, text)
		}
		_, _, _, err = w.Read(w.ctx, as(thu), doc.View{}, article.ID)
		w.kind(errs.NotFound, err)

		// A closed channel takes its things with it.
		delete(w.rights, [2]id.ID{thu, notes})
		_, _, err = w.Get(w.ctx, as(thu), note.ID)
		w.kind(errs.NotFound, err)
		_, _, _, err = w.Read(w.ctx, as(thu), doc.View{}, note.ID)
		w.kind(errs.NotFound, err)
		cards, err := w.Resolve(w.ctx, as(thu), []ref.Ref{ref.Of(ref.Entry, note.ID)})
		w.ok(err)
		if len(cards) != 0 {
			t.Fatalf("got the cards %v", cards)
		}
		cards, err = w.Resolve(w.ctx, as(minh), []ref.Ref{ref.Of(ref.Entry, note.ID)})
		w.ok(err)
		if c := cards[ref.Of(ref.Entry, note.ID)]; c.Author != lan || c.Subtitle != "Topology" || c.URL != note.URL {
			t.Fatalf("got the card %+v", c)
		}

		// A thing that is not there any more is left out.
		delete(w.owner, lines)
		w.has(kim, notes, essay)
		_, _, err = w.Get(w.ctx, as(kim), note.ID)
		w.kind(errs.NotFound, err)
	})
}

func TestTake(t *testing.T) {
	each(t, func(w *world) {
		a, b, c := w.put(lan, notes, lines), w.put(minh, notes, planes), w.put(lan, notes, essay)
		w.kind(errs.SignIn, w.Take(w.ctx, as(0), a.ID))
		w.kind(errs.Denied, w.Take(w.ctx, as(minh), a.ID))
		w.kind(errs.NotFound, w.Take(w.ctx, as(kim), 5))
		w.ok(w.Take(w.ctx, as(kim), b.ID))
		w.has(kim, notes, essay, lines)

		// The channel is closed for lan now. Their own things are still theirs.
		delete(w.rights, [2]id.ID{lan, notes})
		w.kind(errs.NotFound, w.Take(w.ctx, as(thu+1), a.ID))
		list, err := w.Of(w.ctx, as(lan), lines)
		w.ok(err)
		if len(list) != 1 || list[0].ID != a.ID || list[0].On.ID != 0 {
			t.Fatalf("got %+v", list)
		}
		w.ok(w.Take(w.ctx, as(lan), a.ID))
		w.kind(errs.NotFound, w.Take(w.ctx, as(lan), a.ID))
		w.has(kim, notes, essay)
		w.ok(w.Take(w.ctx, as(kim), c.ID))
		w.has(kim, notes)
	})
}

func TestHiddenPeople(t *testing.T) {
	each(t, func(w *world) {
		e := w.put(lan, notes, lines)
		w.put(minh, notes, planes)
		w.hides = [][2]id.ID{{minh, lan}, {kim, lan}}
		w.has(minh, notes, planes)
		_, _, err := w.Get(w.ctx, as(minh), e.ID)
		w.kind(errs.NotFound, err)
		w.has(kim, notes, planes, lines) // a person who can take it away has to see it
		_, _, err = w.Get(w.ctx, as(kim), e.ID)
		w.ok(err)
	})
}

func TestPages(t *testing.T) {
	each(t, func(w *world) {
		for i := range pageSize + 3 {
			x := ref.Of(ref.Article, id.ID(5000+i))
			w.owner[x] = 0
			w.put(lan, notes, x)
		}
		one, err := w.List(w.ctx, as(kim), notes, 0)
		w.ok(err)
		two, err := w.List(w.ctx, as(kim), notes, one.Next)
		w.ok(err)
		if len(one.Entries) != pageSize || one.Next == 0 || len(two.Entries) != 3 || two.Next != 0 {
			t.Fatalf("got %d and %d entries", len(one.Entries), len(two.Entries))
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			for i := pageSize + 3; i < MaxEntries; i++ {
				if _, err := tx.Exec("INSERT INTO shelf_entry ("+columns+") VALUES (?, ?, ?, ?, ?)", i, notes, group, ref.Of(ref.Article, id.ID(5000+i)), lan); err != nil {
					return err
				}
			}
			return nil
		}))
		_, err = w.Put(w.ctx, as(lan), notes, essay)
		w.kind(errs.Conflict, err)
		w.put(lan, other, essay)
	})
}

func TestLeave(t *testing.T) {
	each(t, func(w *world) {
		here := ref.Of(ref.Group, group)
		w.put(lan, notes, lines)
		w.put(lan, notes, essay)
		w.put(minh, notes, planes)

		w.event("group.left", here, lan) // lan is back already
		w.has(kim, notes, planes, essay, lines)
		w.event("group.left", ref.Of(ref.Group, group+1), lan)
		w.has(kim, notes, planes, essay, lines)

		delete(w.rights, [2]id.ID{lan, notes})
		w.event("group.left", here, lan)
		w.has(kim, notes, planes, essay)
	})
}

func TestGone(t *testing.T) {
	each(t, func(w *world) {
		w.put(lan, notes, lines)
		w.put(lan, other, lines)
		w.put(lan, notes, essay)
		w.put(lan, other, essay)
		w.put(minh, notes, planes)
		is := func(thing ref.Ref, want bool) {
			t.Helper()
			got, err := w.Has(w.ctx, thing)
			w.ok(err)
			if got != want {
				t.Fatalf("%v is on a shelf: %v", thing, got)
			}
		}
		is(lines, true)
		w.event("note.deleted", lines, lan)
		is(lines, false)
		w.has(kim, notes, planes, essay)

		shift := func(to access.Audience) {
			t.Helper()
			w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Shift(tx, other, to) }))
		}
		shift(access.In(other))
		w.has(kim, other, essay)
		shift(access.Audience{})
		w.has(kim, other)
		w.has(kim, notes, planes, essay)
	})
}

func TestExportAndErase(t *testing.T) {
	each(t, func(w *world) {
		w.put(lan, notes, lines)
		w.put(minh, notes, planes)
		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, lan, z.Folder("shelf")))
		w.ok(z.Close("Test"))
		r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		w.ok(err)
		f, err := r.Open("shelf/shelves.json")
		w.ok(err)
		text, err := io.ReadAll(f)
		w.ok(err)
		if s := string(text); !strings.Contains(s, lines.String()) || strings.Contains(s, planes.String()) {
			t.Fatalf("the file has %s", s)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.has(kim, notes, planes)
	})
}
