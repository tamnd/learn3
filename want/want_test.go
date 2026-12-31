package want

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"io"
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
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

var (
	kim = access.Viewer{User: 1}
	lan = access.Viewer{User: 2}

	lines  = ref.Ref{Kind: ref.Volume, Key: "math/L1"}
	planes = ref.Ref{Kind: ref.Volume, Key: "math/L2"}
	two    = ref.Ref{Kind: ref.Section, Key: "math/L1/01/02"}
	old    = ref.Ref{Kind: ref.Concept, Key: "math/det"}
	det    = ref.Ref{Kind: ref.Concept, Key: "math/determinant"}
	post   = ref.Ref{Kind: ref.Post, Key: "1"}
)

type world struct {
	*Service
	t       *testing.T
	ctx     context.Context
	d       *db.DB
	now     time.Time
	renamed bool // the concept has its new name
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 3, 12, 0, 0, 0, time.UTC)}
		s, err := New(d, Options{
			Kinds: []ref.Kind{ref.Volume, ref.Section, ref.Concept}, Events: []string{"progress.read"}, Now: func() time.Time { return w.now },
			Pace: &pace.Limiter{PerMinute: 10000, Burst: 10000},
			Cards: func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
				out := map[ref.Ref]ref.Card{}
				for _, x := range refs {
					if x == lines || x == planes || x == two || x == det || x == old && !w.renamed {
						out[x] = ref.Card{Ref: x, Title: x.Key, URL: "/" + x.Key}
					}
				}
				return out, nil
			},
			Names: func(_ context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				out := map[ref.Ref]ref.Ref{}
				for _, x := range things {
					if out[x] = x; x == old && w.renamed {
						out[x] = det
					}
				}
				return out, nil
			},
			Ends: func(_ context.Context, e event.Event) ([]ref.Ref, error) { return []ref.Ref{e.Object, lines}, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "want", FS: (*Service)(nil).Migrations()})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) fails(err error, kind errs.Kind) {
	w.t.Helper()
	if errs.KindOf(err) != kind || err == nil {
		w.t.Errorf("the error is %v, want %v", err, kind)
	}
}

func (w *world) add(v access.Viewer, d Draft) Item {
	w.t.Helper()
	i, err := w.Add(w.ctx, v, d)
	w.ok(err)
	return i
}

// has compares the list of a person with the keys and the titles in want.
func (w *world) has(v access.Viewer, want ...string) {
	w.t.Helper()
	list, err := w.List(w.ctx, v)
	w.ok(err)
	var got []string
	for _, i := range list {
		got = append(got, i.Object.Key+i.Title)
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		w.t.Errorf("the list is %q, want %q", got, want)
	}
}

func (w *world) of(v access.Viewer, x ref.Ref) Standing {
	w.t.Helper()
	s, err := w.Of(w.ctx, v, x)
	w.ok(err)
	return s
}

func TestList(t *testing.T) {
	each(t, func(w *world) {
		a, b := w.add(kim, Draft{Object: lines}), w.add(kim, Draft{Object: two})
		c := w.add(kim, Draft{Title: " Category \n theory ", Address: "https://example.org/a"})
		if c.Title != "Category theory" {
			t.Errorf("the title is %q", c.Title)
		}
		if again := w.add(kim, Draft{Object: lines}); again.ID != a.ID {
			t.Error("the same book is on the list twice")
		}
		w.has(kim, lines.Key, two.Key, "Category theory")
		w.has(lan)
		w.ok(w.Move(w.ctx, kim, c.ID, true))
		w.ok(w.Move(w.ctx, kim, a.ID, false))
		w.has(kim, "Category theory", two.Key, lines.Key)
		w.fails(w.Move(w.ctx, lan, a.ID, true), errs.NotFound)
		w.fails(w.Remove(w.ctx, lan, a.ID), errs.NotFound)
		w.ok(w.Remove(w.ctx, kim, b.ID))
		w.has(kim, "Category theory", lines.Key)
		if w.of(kim, lines).Item != a.ID || w.of(lan, lines).Item != 0 || w.of(access.Viewer{}, lines).Item != 0 {
			t.Error("the standing of the book is wrong")
		}
		for _, d := range []Draft{
			{}, {Title: " "}, {Title: strings.Repeat("a", MaxTitle+1)}, {Object: post}, {Object: ref.Ref{Kind: ref.Volume, Key: "math/none"}},
			{Object: lines, Title: "x"}, {Title: "x", Address: "javascript:alert(1)"}, {Title: "x", Address: "example.org"}, {Title: "x", Address: "https://a.org/" + strings.Repeat("a", MaxAddress)},
		} {
			_, err := w.Add(w.ctx, kim, d)
			w.fails(err, errs.Invalid)
		}
		nobody := access.Viewer{}
		_, err := w.List(w.ctx, nobody)
		w.fails(err, errs.SignIn)
		_, err = w.Learned(w.ctx, nobody)
		w.fails(err, errs.SignIn)
		_, err = w.Add(w.ctx, nobody, Draft{Title: "x"})
		w.fails(err, errs.SignIn)
		w.fails(w.Remove(w.ctx, nobody, a.ID), errs.SignIn)
		w.fails(w.Learn(w.ctx, nobody, lines), errs.SignIn)
		w.fails(w.Again(w.ctx, nobody, lines), errs.SignIn)
	})
}

func TestFull(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			for i := range MaxItems - 1 {
				if _, err := tx.Exec("INSERT INTO want_item (id, person, place, object, title, address, at) VALUES (?, 1, ?, '', 'x', '', 0)", i+1, i); err != nil {
					return err
				}
			}
			return nil
		}))
		w.add(kim, Draft{Object: lines})
		_, err := w.Add(w.ctx, kim, Draft{Object: two})
		w.fails(err, errs.Conflict)
		w.add(kim, Draft{Object: lines})
		w.add(lan, Draft{Object: two})
	})
}

func TestLearned(t *testing.T) {
	each(t, func(w *world) {
		w.add(kim, Draft{Object: lines})
		w.add(kim, Draft{Object: planes})
		w.fails(w.Learn(w.ctx, kim, two), errs.Invalid)
		w.fails(w.Again(w.ctx, kim, lines), errs.NotFound)
		w.ok(w.Learn(w.ctx, kim, lines))
		w.has(kim, planes.Key)
		first := w.now
		w.now = w.now.AddDate(0, 1, 0)
		w.ok(w.Again(w.ctx, kim, lines))
		if s := w.of(kim, lines); !s.Learned.Equal(first) || !s.Again {
			t.Errorf("the book is %+v", s)
		}
		w.ok(w.Learn(w.ctx, kim, lines))
		w.ok(w.Learn(w.ctx, kim, planes))
		list, err := w.Learned(w.ctx, kim)
		w.ok(err)
		if len(list) != 2 || list[0].Object != planes || list[1].Object != lines || !list[1].At.Equal(first) || list[1].Again {
			t.Errorf("the learned books are %+v", list)
		}
		w.fails(w.Forget(w.ctx, lan, lines), errs.NotFound)
		w.ok(w.Forget(w.ctx, kim, lines))
		if s := w.of(kim, lines); !s.Learned.IsZero() {
			t.Error("the book is still learned")
		}
	})
}

// A new edition can give a thing another name, and the row with the old name stays the same thing.
func TestNewName(t *testing.T) {
	each(t, func(w *world) {
		a := w.add(kim, Draft{Object: old})
		w.renamed = true
		w.has(kim, det.Key)
		for _, x := range []ref.Ref{old, det} {
			if w.of(kim, x).Item != a.ID {
				t.Errorf("%s is not on the list", x)
			}
			if i := w.add(kim, Draft{Object: x}); i.ID != a.ID || i.Object != det {
				t.Errorf("%s is on the list twice", x)
			}
		}
		w.now = w.now.Add(time.Hour)
		w.ok(w.hear(w.ctx, event.Event{Kind: "progress.read", Author: 1, Object: det, At: w.now}))
		w.has(kim)
	})
}

func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		w.add(kim, Draft{Object: lines})
		w.add(kim, Draft{Object: two})
		w.add(kim, Draft{Object: planes})
		w.add(lan, Draft{Object: two})
		e := event.Event{Kind: "progress.read", Author: 1, Object: two, At: w.now.Add(time.Minute)}
		w.ok(w.hear(w.ctx, e))
		w.has(kim, planes.Key)
		w.has(lan, two.Key)

		// The person wants to read it again. The old event comes once more.
		w.now = w.now.Add(time.Hour)
		w.add(kim, Draft{Object: two})
		w.ok(w.hear(w.ctx, e))
		w.has(kim, planes.Key, two.Key)

		w.ok(w.Learn(w.ctx, kim, planes))
		var b bytes.Buffer
		a := archive.New(&b)
		w.ok(w.Export(w.ctx, 1, a.Folder("want")))
		w.ok(a.Close("test"))
		z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		w.ok(err)
		f, err := z.Open("want/want.json")
		w.ok(err)
		text, err := io.ReadAll(f)
		w.ok(err)
		if !strings.Contains(string(text), two.String()) || !strings.Contains(string(text), planes.String()) {
			t.Errorf("the export is %s", text)
		}
		w.ok(w.hear(w.ctx, event.Event{Kind: "account.erased", Author: id.ID(1)}))
		w.has(kim)
		if s := w.of(kim, planes); !s.Learned.IsZero() {
			t.Error("the learned book is still there")
		}
		w.has(lan, two.Key)
	})
}

// A person chooses who sees the shelf, and only the person sees it before that.
func TestShelf(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Learn(w.ctx, kim, lines))
		friend, visitor := access.Viewer{User: 3, Spaces: []id.ID{3, kim.User}}, access.Viewer{}
		for _, c := range []struct {
			to                   Readers
			lan, friend, visitor bool
		}{{"", false, false, false}, {Followers, false, true, false}, {Everybody, true, true, true}, {Me, false, false, false}} {
			if c.to != "" {
				w.ok(w.Show(w.ctx, kim, c.to))
			}
			for v, want := range map[*access.Viewer]bool{&kim: true, &lan: c.lan, &friend: c.friend, &visitor: c.visitor} {
				list, open, err := w.Shelf(w.ctx, *v, kim.User)
				w.ok(err)
				if open != want || len(list) == 1 != want {
					t.Errorf("with %q, person %v sees %v, %v", c.to, v.User, open, list)
				}
			}
			if got, err := w.Readers(w.ctx, kim); err != nil || got != cmp.Or(c.to, Me) {
				t.Errorf("the choice is %q, %v", got, err)
			}
		}
		w.fails(w.Show(w.ctx, kim, "friends"), errs.Invalid)
		w.fails(w.Show(w.ctx, visitor, Everybody), errs.SignIn)
		_, err := w.Readers(w.ctx, visitor)
		w.fails(err, errs.SignIn)
	})
}
