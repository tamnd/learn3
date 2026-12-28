package tag

import (
	"context"
	"fmt"
	"log/slog"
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
	kim id.ID = 1 + iota
	lan
	minh
)

type world struct {
	*Service
	t      *testing.T
	ctx    context.Context
	d      *db.DB
	bus    *event.Bus
	now    time.Time
	hidden map[id.ID][]id.ID
	gone   id.ID
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if i != w.gone {
			out[i] = access.Person{ID: i}
		}
	}
	return out, nil
}
func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }
func (w *world) Hidden(_ context.Context, p id.ID) ([]id.ID, error)          { return w.hidden[p], nil }
func (w *world) Blocks(context.Context, id.ID, id.ID) (bool, error)          { return false, nil }

// cards knows two concepts. The second one has an old name and a term in another language.
func (w *world) cards(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	for _, r := range refs {
		switch r.Key {
		case "math/line":
			out[r] = ref.Card{Ref: r, Title: "line", URL: "/line"}
		case "math/rank", "math/old-rank", "math/hạng":
			out[r] = ref.Card{Ref: ref.Ref{Kind: ref.Concept, Key: "math/rank"}, Title: "rank " + access.From(ctx).Lang, URL: "/rank"}
		}
	}
	return out, nil
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), bus: event.NewBus(d, slog.New(slog.DiscardHandler)), now: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), hidden: map[id.ID][]id.ID{}}
		s, err := New(d, Options{People: w, Things: []ref.Kind{ref.Post, ref.Note, ref.Article, ref.Thread}, Cards: w.cards, Now: func() time.Time { return w.now }})
		if err != nil {
			t.Fatal(err)
		}
		s.Subscribe(w.bus)
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "tag", FS: files})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// says writes an event about a thing that was made some days ago, with references as "tag:knots stmt:math/thm:rank". It returns the id.
func (w *world) says(kind string, thing ref.Kind, days, n int, author id.ID, aud access.Audience, about string) id.ID {
	w.t.Helper()
	return w.sends(kind, thing, days, n, author, aud, about, nil)
}

// sends is says with the data of the event.
func (w *world) sends(kind string, thing ref.Kind, days, n int, author id.ID, aud access.Audience, about string, details any) id.ID {
	w.t.Helper()
	x := id.At(w.now.AddDate(0, 0, -days)) + id.ID(n)
	e := event.Event{Kind: string(thing) + "." + kind, Actor: author, Author: author, Object: ref.Of(thing, x), Audience: aud}
	for s := range strings.FieldsSeq(about) {
		r, err := ref.Parse(s)
		w.ok(err)
		e.About = append(e.About, r)
	}
	w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return event.Append(tx, e, details) }))
	w.ok(w.bus.Drain(w.ctx))
	return x
}

func (w *world) has(v access.Viewer, about string, thing ref.Kind, want ...id.ID) {
	w.t.Helper()
	var refs []ref.Ref
	for s := range strings.FieldsSeq(about) {
		r, err := ref.Parse(s)
		w.ok(err)
		refs = append(refs, r)
	}
	got, next, err := w.Objects(w.ctx, v, refs, thing, 0)
	w.ok(err)
	if !slices.Equal(got, want) || next != 0 {
		w.t.Fatalf("%s has %v and next %v, want %v", about, got, next, want)
	}
}

func TestObjects(t *testing.T) {
	each(t, func(w *world) {
		all := access.Everybody
		a := w.says("created", ref.Post, 3, 1, kim, all, "tag:knots stmt:math/thm:rank user:@lan tag:knots")
		b := w.says("created", ref.Post, 2, 1, lan, access.In(lan), "tag:knots")
		c := w.says("created", ref.Note, 1, 1, kim, access.Audience{}, "tag:knots")
		var visitor access.Viewer
		w.has(visitor, "tag:knots", ref.Post, a)
		w.has(visitor, "stmt:math/thm:rank", ref.Post, a)
		w.has(visitor, "tag:none stmt:math/thm:rank tag:knots", ref.Post, a)
		w.has(visitor, "", ref.Post)
		w.has(visitor, "user:@lan", ref.Post)
		w.has(visitor, "tag:knots", ref.Note)
		w.has(access.Viewer{User: kim}, "tag:knots", ref.Note, c)
		w.has(access.Viewer{User: minh, Spaces: []id.ID{lan}}, "tag:knots", ref.Post, b, a)
		w.hidden[minh] = []id.ID{kim}
		w.has(access.Viewer{User: minh, Spaces: []id.ID{lan}}, "tag:knots", ref.Post, b)

		w.says("edited", ref.Post, 3, 1, kim, all, "tag:algebra")
		w.has(visitor, "tag:knots", ref.Post)
		w.has(visitor, "tag:algebra", ref.Post, a)
		w.says("deleted", ref.Post, 3, 1, kim, all, "")
		w.has(visitor, "tag:algebra", ref.Post)

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.has(access.Viewer{User: lan}, "tag:knots", ref.Post)
		w.has(access.Viewer{User: kim}, "tag:knots", ref.Note, c)
	})
}

func TestPages(t *testing.T) {
	each(t, func(w *world) {
		for i := range PageSize + 1 {
			w.says("created", ref.Post, 1, i, kim, access.Everybody, "tag:knots")
		}
		r := []ref.Ref{{Kind: ref.Tag, Key: "knots"}}
		first, next, err := w.Objects(w.ctx, access.Viewer{}, r, ref.Post, 0)
		w.ok(err)
		if len(first) != PageSize || next != first[PageSize-1] {
			w.t.Fatalf("the first page has %d things and next %v", len(first), next)
		}
		last, next, err := w.Objects(w.ctx, access.Viewer{}, r, ref.Post, next)
		w.ok(err)
		if len(last) != 1 || next != 0 || last[0] >= first[PageSize-1] {
			w.t.Fatalf("the last page is %v and next %v", last, next)
		}
	})
}

func TestRecent(t *testing.T) {
	each(t, func(w *world) {
		all := access.Everybody
		w.says("created", ref.Post, 40, 1, kim, all, "tag:old")
		w.says("created", ref.Post, 5, 1, kim, all, "tag:knots tag:algebra")
		w.says("created", ref.Post, 4, 1, lan, all, "tag:knots concept:math/rank")
		w.says("created", ref.Post, 3, 1, lan, all, "tag:knots")
		x := w.says("created", ref.Post, 2, 1, minh, all, "tag:rings")
		w.says("created", ref.Post, 1, 1, lan, access.In(lan), "tag:secret")
		check := func(p id.ID, want string) []Tag {
			w.t.Helper()
			list, err := w.Recent(w.ctx, access.Viewer{User: p})
			w.ok(err)
			var got []string
			for _, g := range list {
				got = append(got, g.Name+strings.Repeat("*", g.People))
			}
			if s := strings.Join(got, " "); s != want {
				w.t.Fatalf("the tags are %q, want %q", s, want)
			}
			return list
		}
		if list := check(0, "rings* knots** algebra*"); !list[0].Last.Equal(x.Time()) {
			w.t.Errorf("the last use is %v", list[0].Last)
		}
		check(lan, "rings* knots** algebra*")
		w.hidden[kim] = []id.ID{lan}
		check(kim, "rings* algebra* knots*") // one post has both, so the names decide
		w.gone = minh
		check(0, "knots** algebra*")
	})
}

func TestConcepts(t *testing.T) {
	each(t, func(w *world) {
		all := access.Everybody
		w.says("created", ref.Post, 40, 1, kim, all, "concept:math/line")
		w.says("created", ref.Post, 9, 1, kim, all, "concept:math/rank tag:knots")
		w.says("created", ref.Thread, 8, 1, lan, all, "concept:math/hạng")
		w.says("created", ref.Post, 7, 1, kim, all, "concept:math/old-rank concept:math/none")
		w.says("created", ref.Post, 1, 1, lan, access.In(lan), "concept:math/line")
		is := func(v access.Viewer, want string) {
			w.t.Helper()
			list, err := w.Concepts(w.ctx, v)
			w.ok(err)
			got := []string{}
			for _, c := range list {
				got = append(got, fmt.Sprintf("%s %s %s %d %s", c.Ref, c.Title, c.URL, c.People, c.Last.Format("01-02")))
			}
			if s := strings.Join(got, ", "); s != want {
				w.t.Errorf("the concepts are %q, want %q", s, want)
			}
		}
		is(access.Viewer{Lang: "vi"}, "concept:math/rank rank vi /rank 2 12-26")
		w.says("created", ref.Article, 2, 1, minh, all, "concept:math/line")
		is(access.Viewer{Lang: "en"}, "concept:math/line line /line 1 12-31, concept:math/rank rank en /rank 2 12-26")
		w.hidden[minh] = []id.ID{kim}
		is(access.Viewer{User: minh, Lang: "en"}, "concept:math/line line /line 1 12-31, concept:math/rank rank en /rank 1 12-25")
		w.opt.Linked = []ref.Kind{ref.Article}
		is(access.Viewer{Lang: "en"}, "concept:math/rank rank en /rank 2 12-26")

		tags, err := w.Recent(w.ctx, access.Viewer{})
		if err != nil || len(tags) != 1 || tags[0].Name != "knots" {
			w.t.Errorf("the free tags are %v %v", tags, err)
		}
	})
}

// The questions came after the first reader of the events. The site finds the ones that were there before.
func TestEarlierQuestions(t *testing.T) {
	each(t, func(w *world) {
		before, err := New(w.d, Options{People: w, Things: []ref.Kind{ref.Post}})
		w.ok(err)
		now := w.bus
		w.bus = event.NewBus(w.d, slog.New(slog.DiscardHandler))
		before.Subscribe(w.bus)
		post := w.says("created", ref.Post, 2, 1, kim, access.Everybody, "tag:knots")
		thread := w.says("created", ref.Thread, 1, 1, kim, access.Everybody, "tag:knots")
		w.has(access.Viewer{}, "tag:knots", ref.Post, post)
		w.has(access.Viewer{}, "tag:knots", ref.Thread)
		w.ok(now.Drain(w.ctx))
		w.has(access.Viewer{}, "tag:knots", ref.Post, post)
		w.has(access.Viewer{}, "tag:knots", ref.Thread, thread)
	})
}

func TestCards(t *testing.T) {
	s := &Service{}
	good, bad := ref.Ref{Kind: ref.Tag, Key: "đại-số"}, ref.Ref{Kind: ref.Tag, Key: "Knots"}
	cards, err := s.Resolve(t.Context(), access.Viewer{}, []ref.Ref{good, bad, {Kind: ref.Tag, Key: "a/b"}})
	if err != nil || len(cards) != 1 || cards[good].Title != "#đại-số" || cards[good].URL != "/tags/%C4%91%E1%BA%A1i-s%E1%BB%91" {
		t.Errorf("the cards are %v, %v", cards, err)
	}
	if _, err := Read("12"); errs.KindOf(err) != errs.NotFound {
		t.Errorf("the error is %v", err)
	}
}

func TestPublic(t *testing.T) {
	each(t, func(w *world) {
		all, about := access.Everybody, []ref.Ref{{Kind: ref.Concept, Key: "math/rank"}, {Kind: ref.Section, Key: "math/A1/rank"}}
		has := func(v access.Viewer, want ...id.ID) []Use {
			w.t.Helper()
			list, next, err := w.Public(w.ctx, v, about, []ref.Kind{ref.Post, ref.Article}, 0)
			w.ok(err)
			var got []id.ID
			for _, u := range list {
				x, _ := u.Thing.ID()
				got = append(got, x)
			}
			if !slices.Equal(got, want) || next != 0 {
				w.t.Fatalf("the list has %v and next %v, want %v", got, next, want)
			}
			return list
		}
		has(access.Viewer{})
		a := w.says("created", ref.Post, 5, 1, kim, all, "concept:math/rank section:math/A1/rank tag:knots")
		b := w.says("created", ref.Post, 4, 1, kim, all, "concept:math/rank")
		c := w.says("created", ref.Post, 3, 1, lan, all, "section:math/A1/rank")
		w.says("created", ref.Post, 2, 1, lan, access.In(lan), "concept:math/rank")
		w.says("created", ref.Post, 2, 2, lan, all, "concept:math/kernel")
		w.says("created", ref.Note, 2, 3, lan, all, "concept:math/rank")
		if list := has(access.Viewer{User: minh}, c, b, a); len(list[2].About) != 2 || list[2].Author != kim {
			w.t.Errorf("the first post is %+v", list[2])
		}
		has(access.Viewer{User: lan, Spaces: []id.ID{lan}}, b, a)

		// The place of an article is the time when it came out. A person has at most two things on a page.
		d := w.sends("created", ref.Article, 9, 1, kim, all, "concept:math/rank", map[string]any{"published": id.At(w.now.AddDate(0, 0, -1))})
		has(access.Viewer{User: minh}, d, c, b)
		w.sends("edited", ref.Article, 9, 1, kim, all, "concept:math/rank", map[string]any{"published": id.At(w.now.AddDate(0, 0, -8))})
		has(access.Viewer{User: minh}, c, b, a)
		w.hidden[minh] = []id.ID{kim}
		has(access.Viewer{User: minh}, c)
	})
}

// The next page has what the first one did not show from other people, and it does not come back to a person whose things it skipped.
func TestPublicPages(t *testing.T) {
	each(t, func(w *world) {
		for i := range publicPage + 5 {
			for n := range 3 {
				w.says("created", ref.Post, i+1, 10-n, id.ID(100+i), access.Everybody, "concept:math/rank")
			}
		}
		about, seen, before := []ref.Ref{{Kind: ref.Concept, Key: "math/rank"}}, map[ref.Ref]bool{}, id.ID(0)
		for page, want := range []int{publicPage, publicPage, 10} {
			list, next, err := w.Public(w.ctx, access.Viewer{}, about, []ref.Kind{ref.Post}, before)
			w.ok(err)
			if len(list) != want || (next == 0) != (page == 2) {
				w.t.Fatalf("page %d has %d things and next %v", page+1, len(list), next)
			}
			for _, u := range list {
				if seen[u.Thing] {
					w.t.Errorf("%s is there two times", u.Thing)
				}
				seen[u.Thing] = true
			}
			before = next
		}
	})
}
