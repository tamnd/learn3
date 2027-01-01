package post

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

// crowd is a small set of people for the tests. Kim is 1, Lan is 2, Minh is 3 and Thu is 4.
type crowd struct {
	gone    []id.ID
	many    bool // everybody else is a person too
	muted   map[id.ID][]id.ID
	blocked map[id.ID][]id.ID
	follows map[id.ID][]id.ID
}

const (
	kim id.ID = 1 + iota
	lan
	minh
	thu
)

var names = map[string]id.ID{"kim": kim, "lan": lan, "minh": minh, "thu": thu}

func (c *crowd) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for h, i := range names {
		if slices.Contains(ids, i) && !slices.Contains(c.gone, i) {
			out[i] = access.Person{ID: i, Handle: h, Name: strings.ToUpper(h[:1]) + h[1:]}
		}
	}
	for _, i := range ids {
		if c.many && i > thu {
			out[i] = access.Person{ID: i, Handle: i.String()}
		}
	}
	return out, nil
}

func (c *crowd) Handles(_ context.Context, handles []string) (map[string]id.ID, error) {
	out := map[string]id.ID{}
	for _, h := range handles {
		if i, ok := names[h]; ok {
			out[h] = i
		}
	}
	return out, nil
}

func (c *crowd) Hidden(_ context.Context, v id.ID) ([]id.ID, error) {
	list := slices.Concat(c.muted[v], c.blocked[v])
	for by, people := range c.blocked {
		if slices.Contains(people, v) {
			list = append(list, by)
		}
	}
	return list, nil
}

func (c *crowd) Blocks(_ context.Context, a, b id.ID) (bool, error) {
	return slices.Contains(c.blocked[a], b) || slices.Contains(c.blocked[b], a), nil
}

type world struct {
	*Service
	*crowd
	t   *testing.T
	ctx context.Context
	d   *db.DB
	now time.Time
	new Newcomers // no limits, until a test sets them

	pictures *blob.Pictures
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)}
		w.crowd = &crowd{muted: map[id.ID][]id.ID{}, blocked: map[id.ID][]id.ID{}, follows: map[id.ID][]id.ID{}}
		clock := func() time.Time { return w.now }
		ids, err := id.NewSource(1, clock)
		if err != nil {
			t.Fatal(err)
		}
		files, err := blob.NewFolder(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { files.Close() })
		if w.pictures, err = blob.NewPictures(d, blob.Options{Store: files, IDs: ids, Now: clock}); err != nil {
			t.Fatal(err)
		}
		s, err := New(d, Options{
			Pictures: w.pictures,
			IDs:      ids,
			People:   w.crowd,
			Follows:  func(_ context.Context, p id.ID) ([]id.ID, error) { return w.follows[p], nil },
			Cards: func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
				out, err := w.Resolve(ctx, access.From(ctx), refs)
				for _, r := range refs {
					if r.Kind == ref.Section {
						out[r] = ref.Card{Ref: r, Title: "Rank", URL: "/library/" + r.Key}
					}
				}
				return out, err
			},
			Subject:   "math",
			Now:       clock,
			Newcomers: &w.new,
			Pace:      &pace.Limiter{PerMinute: 1e6, Burst: 1e6},
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "blob", FS: (*blob.Pictures)(nil).Migrations()}, db.Set{Feature: "post", FS: files})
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

// as returns a viewer who reads their own circle and those of the people whom they follow.
func (w *world) as(p id.ID) access.Viewer {
	if p == 0 {
		return access.Viewer{}
	}
	return access.Viewer{User: p, Spaces: append([]id.ID{p}, w.follows[p]...), Lang: "en"}
}

func (w *world) add(p id.ID, n Draft) Post {
	w.t.Helper()
	w.now = w.now.Add(time.Second)
	out, err := w.Create(w.ctx, w.as(p), n)
	w.ok(err)
	return out
}

func texts(list []Post) string {
	var out []string
	for _, p := range list {
		if p.Removed {
			out = append(out, "-")
		} else {
			out = append(out, p.Text)
		}
	}
	return strings.Join(out, ",")
}

func (w *world) same(got, want string) {
	w.t.Helper()
	if got != want {
		w.t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCreate(t *testing.T) {
	each(t, func(w *world) {
		_, err := w.Create(w.ctx, access.Viewer{}, Draft{Text: "x"})
		w.kind(errs.SignIn, err)
		for _, n := range []Draft{
			{Text: " \n "},
			{Text: strings.Repeat("ế", MaxText+1)},
			{Text: "x", Audience: "friends"},
			{Text: "x", Lang: "a very long word"},
			{Text: "x", About: ref.Of(ref.Post, 99)},
		} {
			_, err := w.Create(w.ctx, w.as(kim), n)
			w.kind(errs.Invalid, err)
		}
		p := w.add(kim, Draft{Text: " Hello **you**\r\nand you ", About: ref.Ref{Kind: ref.Section, Key: "math/A1.2"}})
		w.same(p.Text, "Hello **you**\nand you")
		if p.Author.Handle != "kim" || p.Audience != Everybody || p.Lang != "en" || p.Version != 1 || !p.At.Equal(w.now) || !strings.Contains(p.HTML, "<strong>you</strong>") {
			w.t.Fatalf("the post is %+v", p)
		}
		w.ok(w.Finish(access.With(w.ctx, w.as(kim)), doc.View{}, &p))
		if p.Card == nil || p.Card.Title != "Rank" {
			w.t.Fatalf("the card is %+v", p.Card)
		}
		w.add(kim, Draft{Text: strings.Repeat("ế", MaxText)})
		got, err := w.Get(w.ctx, access.Viewer{}, p.ID)
		w.ok(err)
		w.same(got.Text, p.Text)
		_, err = w.Get(w.ctx, access.Viewer{}, 77)
		w.kind(errs.NotFound, err)
	})
}

func TestAudience(t *testing.T) {
	each(t, func(w *world) {
		w.follows[lan] = []id.ID{kim}
		p := w.add(kim, Draft{Text: "for friends", Audience: Followers})
		for who, sees := range map[id.ID]bool{0: false, kim: true, lan: true, minh: false} {
			_, err := w.Get(w.ctx, w.as(who), p.ID)
			if sees {
				w.ok(err)
			} else {
				w.kind(errs.NotFound, err)
			}
			page, err := w.Of(w.ctx, w.as(who), kim, 0)
			w.ok(err)
			if (len(page.Posts) == 1) != sees {
				w.t.Errorf("person %d sees %d posts on the page of Kim", who, len(page.Posts))
			}
			_, err = w.Talk(w.ctx, w.as(who), p.ID, 0)
			if (err == nil) != sees {
				w.t.Errorf("person %d opens the talk: %v", who, err)
			}
			cards, err := w.Resolve(w.ctx, w.as(who), []ref.Ref{ref.Of(ref.Post, p.ID)})
			w.ok(err)
			if (len(cards) == 1) != sees {
				w.t.Errorf("person %d gets %d cards", who, len(cards))
			}
		}
		_, err := w.Create(w.ctx, w.as(minh), Draft{Text: "me too", ReplyTo: p.ID})
		w.kind(errs.NotFound, err)

		// A reply stays in the circle of Kim, even when its author asks for more.
		r := w.add(lan, Draft{Text: "thanks", ReplyTo: p.ID, Audience: Everybody})
		if r.Audience != Followers {
			w.t.Fatalf("the reply is for %s", r.Audience)
		}
		talk, err := w.Talk(w.ctx, w.as(kim), p.ID, 0)
		w.ok(err)
		w.same(texts(talk.Replies), "thanks")
		_, err = w.Get(w.ctx, w.as(minh), r.ID)
		w.kind(errs.NotFound, err)

		// A quote shows nothing to a person who cannot read the post in it.
		q := w.add(lan, Draft{Quote: p.ID})
		got, err := w.Get(w.ctx, w.as(minh), q.ID)
		w.ok(err)
		if !got.Quote.Hidden || got.Quote.Text != "" || !got.Quote.ID.IsZero() || got.Quote.Pictures != nil {
			w.t.Fatalf("Minh sees the quote %+v", got.Quote)
		}
		got, err = w.Get(w.ctx, w.as(kim), q.ID)
		w.ok(err)
		w.same(got.Quote.Text, "for friends")
	})
}

func TestTalk(t *testing.T) {
	each(t, func(w *world) {
		root := w.add(kim, Draft{Text: "root"})
		a := w.add(lan, Draft{Text: "a", ReplyTo: root.ID})
		b := w.add(minh, Draft{Text: "b", ReplyTo: a.ID})
		c := w.add(kim, Draft{Text: "c", ReplyTo: b.ID})
		if b.Root != root.ID || b.Answers.Handle != "lan" {
			w.t.Fatalf("the reply is %+v", b)
		}
		count := func(want ...int) {
			w.t.Helper()
			talk, err := w.Talk(w.ctx, w.as(thu), root.ID, 0)
			w.ok(err)
			got := []int{talk.Post.Replies}
			for _, r := range talk.Replies {
				got = append(got, r.Replies)
			}
			if !slices.Equal(got, want) {
				w.t.Fatalf("the numbers of replies are %v, want %v", got, want)
			}
		}
		count(3, 1, 1, 0)

		talk, err := w.Talk(w.ctx, w.as(thu), b.ID, 0)
		w.ok(err)
		w.same(talk.Post.Text+":"+texts(talk.Replies), "root:a,b,c")
		talk, err = w.Talk(w.ctx, w.as(thu), root.ID, b.ID)
		w.ok(err)
		w.same(texts(talk.Replies), "b,c")
		if !talk.Earlier {
			w.t.Fatal("the talk does not say that there are earlier replies")
		}

		w.kind(errs.Denied, w.Delete(w.ctx, w.as(kim), b.ID))
		w.ok(w.Delete(w.ctx, w.as(minh), b.ID))
		count(2, 0, 1, 0)
		talk, err = w.Talk(w.ctx, w.as(thu), root.ID, 0)
		w.ok(err)
		w.same(texts(talk.Replies), "a,-,c")
		if p := talk.Replies[1]; p.Author.ID != 0 || p.HTML != "" {
			w.t.Fatalf("the empty place still has %+v", p)
		}
		_, err = w.Create(w.ctx, w.as(lan), Draft{Text: "x", ReplyTo: b.ID})
		w.kind(errs.NotFound, err)
		_, err = w.Get(w.ctx, w.as(lan), b.ID)
		w.kind(errs.NotFound, err)

		w.ok(w.Delete(w.ctx, w.as(kim), c.ID))
		talk, err = w.Talk(w.ctx, w.as(thu), root.ID, 0)
		w.ok(err)
		w.same(texts(talk.Replies), "a,-")

		// The talk goes on without its first post.
		w.ok(w.Delete(w.ctx, w.as(kim), root.ID))
		talk, err = w.Talk(w.ctx, w.as(thu), root.ID, 0)
		w.ok(err)
		if !talk.Post.Removed {
			w.t.Fatal("the first post is still there")
		}
		w.add(minh, Draft{Text: "d", ReplyTo: a.ID})

		alone := w.add(kim, Draft{Text: "alone"})
		w.ok(w.Delete(w.ctx, w.as(kim), alone.ID))
		_, err = w.Talk(w.ctx, w.as(kim), alone.ID, 0)
		w.kind(errs.NotFound, err)
	})
}

func TestLongTalk(t *testing.T) {
	each(t, func(w *world) {
		root := w.add(kim, Draft{Text: "root"})
		for range pageSize + 1 {
			w.add(lan, Draft{Text: "r", ReplyTo: root.ID})
		}
		talk, err := w.Talk(w.ctx, w.as(kim), root.ID, 0)
		w.ok(err)
		if len(talk.Replies) != pageSize || talk.Next == 0 || talk.Earlier {
			w.t.Fatalf("the first part has %d replies, next %v", len(talk.Replies), talk.Next)
		}
		talk, err = w.Talk(w.ctx, w.as(kim), root.ID, talk.Next)
		w.ok(err)
		if len(talk.Replies) != 1 || talk.Next != 0 || !talk.Earlier {
			w.t.Fatalf("the second part has %d replies, next %v", len(talk.Replies), talk.Next)
		}
	})
}

func TestEditAndQuote(t *testing.T) {
	each(t, func(w *world) {
		p := w.add(kim, Draft{Text: "one"})
		q := w.add(lan, Draft{Text: "look", Quote: p.ID})
		w.now = w.now.Add(time.Hour)
		_, err := w.Edit(w.ctx, w.as(lan), p.ID, Edit{Text: "mine", Version: 1})
		w.kind(errs.Denied, err)
		_, err = w.Edit(w.ctx, access.Viewer{}, p.ID, Edit{Text: "mine", Version: 1})
		w.kind(errs.Denied, err)
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "", Version: 1})
		w.kind(errs.Invalid, err)
		e, err := w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "two", Version: 1})
		w.ok(err)
		if e.Version != 2 || !e.Edited.Equal(w.now) || e.Text != "two" {
			w.t.Fatalf("the post is %+v", e)
		}
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "three", Version: 1})
		w.kind(errs.Conflict, err)
		e, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "two", Version: 2})
		w.ok(err)
		if e.Version != 2 {
			w.t.Fatal("the same text makes a new version")
		}
		q, err = w.Get(w.ctx, w.as(minh), q.ID)
		w.ok(err)
		if q.Quote.Text != "one" || !q.Quote.Changed || q.Quote.Author.Handle != "kim" {
			w.t.Fatalf("the quote is %+v", q.Quote)
		}
		w.now = w.now.Add(time.Hour)
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "three", Version: 2})
		w.ok(err)
		list, err := w.Versions(w.ctx, w.as(minh), p.ID)
		w.ok(err)
		if len(list) != 3 || list[0].Text != "one" || !list[0].At.Equal(p.At) || list[1].Text != "two" || !list[1].At.Equal(e.Edited) || list[2].Text != "three" || !list[2].At.Equal(w.now) {
			w.t.Fatalf("the history is %+v", list)
		}
		w.ok(w.Delete(w.ctx, w.as(kim), p.ID))
		_, err = w.Versions(w.ctx, w.as(kim), p.ID)
		w.kind(errs.NotFound, err)
		q, err = w.Get(w.ctx, w.as(minh), q.ID)
		w.ok(err)
		if !q.Quote.Hidden {
			w.t.Fatal("the quote shows a deleted post")
		}
	})
}

func TestTimelines(t *testing.T) {
	each(t, func(w *world) {
		w.follows[lan] = []id.ID{kim, minh}
		w.add(kim, Draft{Text: "k1"})
		m := w.add(minh, Draft{Text: "m1", Audience: Followers})
		w.add(thu, Draft{Text: "t1"})
		w.add(lan, Draft{Text: "l1", Audience: Followers})
		w.add(lan, Draft{Text: "a reply is only in its talk", ReplyTo: m.ID})
		show := func(p Page, err error) string {
			w.t.Helper()
			w.ok(err)
			return texts(p.Posts)
		}
		w.same(show(w.Following(w.ctx, w.as(lan), 0)), "l1,m1,k1")
		w.same(show(w.Following(w.ctx, w.as(kim), 0)), "k1")
		w.same(show(w.Public(w.ctx, access.Viewer{}, 0)), "t1,k1")
		w.same(show(w.Public(w.ctx, w.as(lan), 0)), "t1,k1")
		w.same(show(w.Following(w.ctx, w.as(lan), m.ID)), "k1")
		_, err := w.Following(w.ctx, access.Viewer{}, 0)
		w.kind(errs.SignIn, err)

		people := []id.ID{thu, minh, kim}
		w.same(show(w.By(w.ctx, access.Viewer{}, people, 0)), "t1,k1") // Minh writes for followers
		w.same(show(w.By(w.ctx, w.as(lan), people, 0)), "t1,m1,k1")
		w.same(show(w.By(w.ctx, w.as(lan), people, m.ID)), "k1")
		w.same(show(w.By(w.ctx, w.as(lan), nil, 0)), "")

		w.muted[lan] = []id.ID{kim}
		w.same(show(w.Following(w.ctx, w.as(lan), 0)), "l1,m1")
		w.same(show(w.By(w.ctx, w.as(lan), people, 0)), "t1,m1")
		if people[2] != kim {
			t.Error("By changed the people of the caller")
		}
		w.same(show(w.Of(w.ctx, w.as(lan), kim, 0)), "k1")
		w.muted[lan] = nil
		w.blocked[thu] = []id.ID{lan}
		w.same(show(w.Public(w.ctx, w.as(lan), 0)), "k1")
		w.same(show(w.Public(w.ctx, w.as(thu), 0)), "t1,k1")
		w.same(show(w.Of(w.ctx, w.as(lan), thu, 0)), "")
		w.gone = []id.ID{kim}
		w.same(show(w.Public(w.ctx, access.Viewer{}, 0)), "t1")

		for range pageSize {
			w.add(minh, Draft{Text: "x"})
		}
		p, err := w.Public(w.ctx, w.as(minh), 0)
		w.ok(err)
		if len(p.Posts) != pageSize || p.Next == 0 {
			w.t.Fatalf("the page has %d posts, next %v", len(p.Posts), p.Next)
		}
		p, err = w.Public(w.ctx, w.as(minh), p.Next)
		w.same(show(p, err), "t1")
		if p.Next != 0 {
			w.t.Fatal("the last page says that there is more")
		}
	})
}

func TestBlock(t *testing.T) {
	each(t, func(w *world) {
		p := w.add(kim, Draft{Text: "root"})
		r := w.add(minh, Draft{Text: "a", ReplyTo: p.ID})
		w.add(lan, Draft{Text: "b", ReplyTo: p.ID})
		q := w.add(minh, Draft{Text: "see", Quote: p.ID})
		w.blocked[kim] = []id.ID{lan}
		_, err := w.Get(w.ctx, w.as(lan), p.ID)
		w.kind(errs.NotFound, err)
		_, err = w.Talk(w.ctx, w.as(lan), p.ID, 0)
		w.kind(errs.NotFound, err)
		for _, n := range []Draft{{Text: "x", ReplyTo: p.ID}, {Text: "x", Quote: p.ID}, {Text: "x", ReplyTo: r.ID}} {
			_, err := w.Create(w.ctx, w.as(lan), n)
			w.kind(errs.NotFound, err)
		}
		q, err = w.Get(w.ctx, w.as(lan), q.ID)
		w.ok(err)
		if !q.Quote.Hidden {
			w.t.Fatal("the quote shows a person who blocked the reader")
		}
		talk, err := w.Talk(w.ctx, w.as(kim), p.ID, 0)
		w.ok(err)
		w.same(texts(talk.Replies), "a")
		talk, err = w.Talk(w.ctx, w.as(thu), p.ID, 0)
		w.ok(err)
		w.same(texts(talk.Replies), "a,b")
	})
}

func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		w.blocked[thu] = []id.ID{kim}
		p := w.add(lan, Draft{Text: "root"})
		r := w.add(kim, Draft{Text: "@lan @minh @thu @kim @nobody see [[rank]] #algebra", ReplyTo: p.ID, Quote: p.ID})
		_, err := w.Edit(w.ctx, w.as(kim), r.ID, Edit{Text: "@minh", Version: 1})
		w.ok(err)
		w.ok(w.Delete(w.ctx, w.as(kim), r.ID))
		var got []event.Event
		bus := event.NewBus(w.d, nil)
		bus.On("test", nil, func(_ context.Context, e event.Event) error { got = append(got, e); return nil })
		w.ok(bus.Drain(w.ctx))
		var kinds []string
		for _, e := range got {
			kinds = append(kinds, e.Kind)
		}
		w.same(strings.Join(kinds, ","), "post.created,post.created,post.edited,post.deleted")
		d, err := got[1].Decode[Details]()
		w.ok(err)
		if !slices.Equal(d.Mentions, []id.ID{lan, minh}) || d.ReplyAuthor != lan || d.QuoteAuthor != lan || d.Root != p.ID {
			w.t.Fatalf("the details are %+v", d)
		}
		if !slices.Contains(got[1].About, ref.Ref{Kind: ref.Tag, Key: "algebra"}) || !slices.Contains(got[1].About, ref.Ref{Kind: ref.Concept, Key: "math/rank"}) {
			w.t.Fatalf("the event is about %v", got[1].About)
		}
	})
}

func TestVisit(t *testing.T) {
	each(t, func(w *world) {
		step := func(after time.Duration, newest, want id.ID) {
			w.t.Helper()
			w.now = w.now.Add(after)
			was, err := w.Visit(w.ctx, kim, newest)
			w.ok(err)
			if was != want {
				w.t.Fatalf("the line is at %d, want %d", was, want)
			}
		}
		step(0, 10, 0)
		step(time.Minute, 11, 0)
		step(time.Hour, 20, 11)
		step(time.Minute, 20, 11) // the page again
		step(20*time.Minute, 21, 11)
		step(20*time.Minute, 0, 11)
		step(time.Hour, 21, 21)
	})
}

func TestExportAndErase(t *testing.T) {
	each(t, func(w *world) {
		root := w.add(kim, Draft{Text: "root"})
		a := w.add(lan, Draft{Text: "a", ReplyTo: root.ID})
		w.add(kim, Draft{Text: "b", ReplyTo: a.ID})
		c := w.add(kim, Draft{Text: "c", ReplyTo: a.ID})
		w.add(lan, Draft{Text: "d", ReplyTo: c.ID})
		w.add(kim, Draft{Text: "alone"})
		_, err := w.Edit(w.ctx, w.as(kim), root.ID, Edit{Text: "root 2", Version: 1})
		w.ok(err)
		_, err = w.Visit(w.ctx, kim, root.ID)
		w.ok(err)
		mine := w.add(kim, Draft{Text: "Which one?", Poll: &Ask{[]string{"the first", "the second"}, 1}})
		other := w.add(thu, Draft{Text: "And here?", Poll: &Ask{[]string{"left", "right"}, 1}})
		for person, p := range map[id.ID]Post{thu: mine, kim: other, lan: other} {
			_, err = w.Vote(w.ctx, w.as(person), p.ID, 2)
			w.ok(err)
		}

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, kim, z.Folder("post")))
		w.ok(z.Close("Test"))
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		w.ok(err)
		f, err := zr.Open("post/posts.json")
		w.ok(err)
		out, err := io.ReadAll(f)
		w.ok(err)
		for _, want := range []string{`"root"`, `"root 2"`, `"alone"`, `"everybody"`, `"the second"`} {
			if !strings.Contains(string(out), want) {
				w.t.Errorf("the export has no %s: %s", want, out)
			}
		}
		if strings.Contains(string(out), `"a"`) {
			w.t.Error("the export has a post of another person")
		}

		f, err = zr.Open("post/votes.json")
		w.ok(err)
		out, err = io.ReadAll(f)
		w.ok(err)
		if !strings.Contains(string(out), `"right"`) || strings.Contains(string(out), "second") {
			w.t.Errorf("the votes are %s", out)
		}

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		got, err := w.Get(w.ctx, w.as(thu), other.ID)
		w.ok(err)
		w.same(votes(got), "1: 0 1")
		talk, err := w.Talk(w.ctx, w.as(thu), root.ID, 0)
		w.ok(err)
		w.same(texts(append([]Post{talk.Post}, talk.Replies...)), "-,a,-,d")
		if talk.Post.Replies != 2 || talk.Replies[0].Replies != 0 || talk.Replies[1].Replies != 1 {
			w.t.Fatalf("the numbers of replies are wrong: %+v", talk)
		}
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM post_post WHERE author = ? OR body LIKE 'root%') + (SELECT COUNT(*) FROM post_version) + (SELECT COUNT(*) FROM post_seen) + (SELECT COUNT(*) FROM post_vote WHERE person = ?) + (SELECT COUNT(*) FROM post_poll) + (SELECT COUNT(*) FROM post_choice) - 3", kim, kim)
			if n != 0 {
				w.t.Errorf("%d rows of the person are left", n)
			}
			return err
		}))
	})
}

func TestCardTitle(t *testing.T) {
	each(t, func(w *world) {
		long := w.add(kim, Draft{Text: "**Every** linear map between finite dimensional spaces has a matrix, and the rank of the matrix is the rank of the map."})
		cards, err := w.Resolve(w.ctx, access.Viewer{}, []ref.Ref{ref.Of(ref.Post, long.ID), {Kind: ref.Post, Key: "nothing"}})
		w.ok(err)
		c := cards[ref.Of(ref.Post, long.ID)]
		w.same(c.Title, "Every linear map between finite dimensional spaces has a matrix, and the rank…")
		w.same(c.Subtitle, "@kim")
		w.same(c.URL, "/posts/"+long.ID.String())
	})
}

// The page of a person has what they understood and the other posts in two lists.
func TestSentences(t *testing.T) {
	each(t, func(w *world) {
		w.follows[lan] = []id.ID{kim}
		rank := ref.Ref{Kind: ref.Section, Key: "math/L1/rank"}
		w.add(kim, Draft{Text: "s1", Kind: Understood, About: rank})
		second := w.add(kim, Draft{Text: "s2", Kind: Understood, About: rank, Audience: Followers})
		w.add(kim, Draft{Text: "p1"})
		w.add(kim, Draft{Text: "a reply", ReplyTo: second.ID})
		w.add(minh, Draft{Text: "m1", Kind: Understood, About: rank})
		see := func(v access.Viewer, sentences, others string, n int) {
			w.t.Helper()
			p, err := w.Sentences(w.ctx, v, kim, 0)
			w.ok(err)
			w.same(texts(p.Posts), sentences)
			p, err = w.Others(w.ctx, v, kim, 0)
			w.ok(err)
			w.same(texts(p.Posts), others)
			if got, err := w.Count(w.ctx, v, kim); err != nil || got != n {
				w.t.Fatalf("there are %d sentences, want %d, %v", got, n, err)
			}
		}
		see(access.Viewer{}, "s1", "p1", 1)
		see(w.as(lan), "s2,s1", "p1", 2)
		see(w.as(kim), "s2,s1", "p1", 2)
		w.muted[lan] = []id.ID{kim}
		see(w.as(lan), "s2,s1", "p1", 2)
		w.blocked[kim] = []id.ID{thu}
		see(w.as(thu), "", "", 0)
		// The page of a group has the sentences of its people in one list.
		circle := func(v access.Viewer, n int, want string) {
			w.t.Helper()
			p, err := w.Understood(w.ctx, v, []id.ID{kim, minh}, n)
			w.ok(err)
			w.same(texts(p.Posts), want)
		}
		circle(w.as(minh), 3, "m1,s1")
		circle(w.as(kim), 2, "m1,s2")
		circle(w.as(lan), 3, "m1")
		circle(w.as(thu), 3, "m1")

		w.ok(w.Delete(w.ctx, w.as(kim), second.ID))
		see(w.as(lan), "s1", "p1", 1)
		for range pageSize {
			w.add(kim, Draft{Text: "x", Kind: Understood, About: rank})
		}
		p, err := w.Sentences(w.ctx, w.as(minh), kim, 0)
		w.ok(err)
		p, err = w.Sentences(w.ctx, w.as(minh), kim, p.Next)
		w.ok(err)
		w.same(texts(p.Posts), "s1")
	})
}
