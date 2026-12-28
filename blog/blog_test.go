package blog

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

var (
	kim     = access.Viewer{User: 1}
	lan     = access.Viewer{User: 2}
	visitor = access.Viewer{}
	rank    = ref.Ref{Kind: ref.Concept, Key: "math/rank"}
)

type world struct {
	*Service
	t   *testing.T
	ctx context.Context
	d   *db.DB
	now time.Time

	closed  id.ID // the account that is closed
	blocked bool  // kim and lan blocked each other
	stopped error // what MayWrite says
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, x := range ids {
		if x != w.closed {
			out[x] = access.Person{ID: x, Handle: fmt.Sprint("person", int64(x))}
		}
	}
	return out, nil
}

func (w *world) Handles(_ context.Context, handles []string) (map[string]id.ID, error) {
	out := map[string]id.ID{}
	for _, h := range handles {
		var x int64
		if _, err := fmt.Sscanf(h, "person%d", &x); err == nil {
			out[h] = id.ID(x)
		}
	}
	return out, nil
}

func (w *world) Hidden(_ context.Context, viewer id.ID) ([]id.ID, error) {
	if w.blocked {
		return []id.ID{3 - viewer}, nil
	}
	return nil, nil
}

func (w *world) Blocks(context.Context, id.ID, id.ID) (bool, error) { return w.blocked, nil }

func each(t *testing.T, fn func(w *world), changes ...func(*Options)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)}
		opt := Options{
			People:   w,
			Follows:  func(context.Context, id.ID) ([]id.ID, error) { return []id.ID{1}, nil },
			MayWrite: func(context.Context, access.Viewer) error { return w.stopped },
			Cards: func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
				out := map[ref.Ref]ref.Card{}
				for _, r := range refs {
					if r == rank {
						out[r] = ref.Card{Ref: r, Title: "rank", URL: "/math/concept/rank"}
					}
				}
				return out, nil
			},
			Newcomers: &Newcomers{},
			Subject:   "math",
			Now:       func() time.Time { return w.now },
			Pace:      &pace.Limiter{PerMinute: 1e6, Burst: 1e6},
		}
		for _, c := range changes {
			c(&opt)
		}
		var err error
		if w.Service, err = New(d, opt); err != nil {
			t.Fatal(err)
		}
		fn(w)
	}, db.Set{Feature: "blog", FS: files}, event.Migrations)
}

func (w *world) must(a Draft, err error) Draft {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
	w.now = w.now.Add(time.Second)
	return a
}

func (w *world) create(title, text string) Draft {
	w.t.Helper()
	return w.must(w.Create(w.ctx, kim, Change{Title: &title, Text: &text}))
}

func (w *world) publish(a Draft) Draft {
	w.t.Helper()
	return w.must(w.Publish(w.ctx, kim, a.ID, a.Version, ""))
}

func (w *world) save(a Draft, c Change) Draft {
	w.t.Helper()
	c.Version = a.Version
	return w.must(w.Save(w.ctx, kim, a.ID, c))
}

func (w *world) kind(err error, want errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Errorf("the error is %v, want the kind %v", err, want)
	}
}

func field(err error) string {
	if e, ok := errors.AsType[*errs.Error](err); ok {
		return e.Field
	}
	return ""
}

// titles returns the titles of a list in one string.
func (w *world) titles(l List, err error) string {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, a := range l.Articles {
		out = append(out, a.Title)
	}
	return strings.Join(out, ", ")
}

func (w *world) is(what, got, want string) {
	w.t.Helper()
	if got != want {
		w.t.Errorf("%s is %q, want %q", what, got, want)
	}
}

// events returns the kinds of the events with their audience.
func (w *world) events() string {
	w.t.Helper()
	type one struct {
		Kind string
		Aud  int
	}
	var list []one
	if err := w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[one]("SELECT kind, aud FROM event ORDER BY seq")
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		out = append(out, fmt.Sprint(strings.TrimPrefix(e.Kind, "article."), e.Aud))
	}
	return strings.Join(out, " ")
}

func TestPublish(t *testing.T) {
	each(t, func(w *world) {
		a := w.create("  The rank\nof $A$ ", "The rank is [[rank]]. #algebra")
		w.is("the state", string(a.State), "draft")
		w.is("the title", a.Title, "The rank of $A$")
		w.is("the language", a.Lang, "en")
		_, err := w.Read(w.ctx, kim, a.ID)
		w.kind(err, errs.NotFound)
		w.is("the list", w.titles(w.All(w.ctx, visitor, 0)), "")

		a = w.publish(a)
		w.is("the state", string(a.State), "published")
		w.is("the address", a.URL, "/@person1/the-rank-of-a")
		r, err := w.Named(w.ctx, visitor, "person1", "the-rank-of-a")
		if err != nil {
			t.Fatal(err)
		}
		if r.ID != a.ID || !r.Edited.IsZero() || r.Published.IsZero() {
			t.Errorf("the article is %+v", r)
		}
		if err := w.Finish(w.ctx, visitor, doc.View{}, &r); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.HTML, `href="/math/concept/rank"`) {
			t.Errorf("the link is not in %s", r.HTML)
		}

		// A save is for the author only, until the next publishing.
		a = w.save(a, Change{Text: new("Another text."), Title: new("Rank")})
		if !a.Changed {
			t.Error("the draft does not say that it changed")
		}
		r, _ = w.Read(w.ctx, visitor, a.ID)
		w.is("the public title", r.Title, "The rank of $A$")
		a = w.publish(a)
		r, _ = w.Read(w.ctx, visitor, a.ID)
		w.is("the public title", r.Title, "Rank")
		w.is("the address", r.URL, "/@person1/the-rank-of-a")
		if r.Edited.IsZero() || a.Changed {
			t.Error("the article does not have the time of the change")
		}
		// To publish again with no change does nothing.
		w.publish(a)
		w.is("the events", w.events(), "created2 edited2")
	})
}

func TestVersions(t *testing.T) {
	each(t, func(w *world) {
		a := w.create("Rank", "One.")
		b := w.save(a, Change{Text: new("Two.")})
		_, err := w.Save(w.ctx, kim, a.ID, Change{Version: a.Version, Text: new("Three.")})
		w.kind(err, errs.Conflict)
		// The answer of a save can be lost, and then it comes again.
		c, err := w.Save(w.ctx, kim, a.ID, Change{Version: a.Version, Text: new("Two.")})
		if err != nil || c.Version != b.Version {
			t.Errorf("the same save gives %v and version %d", err, c.Version)
		}
		_, err = w.Publish(w.ctx, kim, a.ID, a.Version, "")
		w.kind(err, errs.Conflict)
	})
}

func TestAddress(t *testing.T) {
	each(t, func(w *world) {
		a := w.publish(w.create("Rank", "One."))
		b := w.publish(w.create("Rank", "Two."))
		w.is("the second address", b.URL, "/@person1/rank-2")

		b = w.save(b, Change{Slug: new("rank")})
		_, err := w.Publish(w.ctx, kim, b.ID, b.Version, "")
		w.kind(err, errs.Invalid)
		w.is("the field", field(err), "slug")
		b = w.publish(w.save(b, Change{Slug: new("Hạng của ma trận")}))
		w.is("the address", b.Slug, "hạng-của-ma-trận")
		r, err := w.Named(w.ctx, visitor, "person1", "rank-2")
		if err != nil || r.Slug != b.Slug {
			t.Errorf("the old address gives %q and %v", r.Slug, err)
		}
		_, err = w.Save(w.ctx, kim, b.ID, Change{Version: b.Version, Slug: new("?!")})
		w.kind(err, errs.Invalid)
		// An empty name keeps the address.
		b = w.publish(w.save(b, Change{Slug: new("")}))
		w.is("the address", b.Slug, "hạng-của-ma-trận")

		// A deleted article gives its address back.
		if err := w.Delete(w.ctx, kim, a.ID); err != nil {
			t.Fatal(err)
		}
		_, err = w.Named(w.ctx, visitor, "person1", "rank")
		w.kind(err, errs.NotFound)
		c := w.publish(w.create("Rank", "Three."))
		w.is("the address", c.Slug, "rank")
	})
}

func TestReady(t *testing.T) {
	each(t, func(w *world) {
		a := w.must(w.Create(w.ctx, kim, Change{}))
		_, err := w.Publish(w.ctx, kim, a.ID, a.Version, "")
		w.kind(err, errs.Invalid)
		a = w.save(a, Change{Title: new("Rank")})
		_, err = w.Publish(w.ctx, kim, a.ID, a.Version, "")
		w.kind(err, errs.Invalid)
		a = w.save(a, Change{Text: new("One.")})
		w.stopped = errs.New(errs.Denied, "stop")
		_, err = w.Publish(w.ctx, kim, a.ID, a.Version, "")
		w.kind(err, errs.Denied)

		for name, c := range map[string]Change{
			"title":     {Title: new(strings.Repeat("a", MaxTitle+1))},
			"summary":   {Summary: new(strings.Repeat("a", MaxSummary+1))},
			"text":      {Text: new(strings.Repeat("a", MaxText+1))},
			"lang":      {Lang: new("English")},
			"licence":   {Licence: new(Licence("GPL"))},
			"canonical": {Canonical: new("javascript:alert(1)")},
			"about":     {About: &[]ref.Ref{{Kind: ref.Concept, Key: "math/nothing"}}},
		} {
			c.Version = a.Version
			_, err := w.Save(w.ctx, kim, a.ID, c)
			w.kind(err, errs.Invalid)
			w.is("the field", field(err), name)
		}
		_, err = w.Create(w.ctx, visitor, Change{})
		w.kind(err, errs.SignIn)
		_, err = w.Get(w.ctx, lan, a.ID)
		w.kind(err, errs.NotFound)
		_, err = w.Save(w.ctx, lan, a.ID, Change{Version: a.Version, Title: new("Mine")})
		w.kind(err, errs.NotFound)
		w.kind(w.Delete(w.ctx, lan, a.ID), errs.NotFound)
	})
}

func TestSchedule(t *testing.T) {
	each(t, func(w *world) {
		a := w.create("Rank", "One.")
		_, err := w.Schedule(w.ctx, kim, a.ID, a.Version, w.now)
		w.kind(err, errs.Invalid)
		_, err = w.Schedule(w.ctx, kim, a.ID, a.Version, w.now.AddDate(2, 0, 0))
		w.kind(err, errs.Invalid)
		a = w.must(w.Schedule(w.ctx, kim, a.ID, a.Version, w.now.Add(time.Hour)))
		w.is("the state", string(a.State), "scheduled")
		a = w.save(a, Change{Text: new("Two.")}) // it stays scheduled
		due := func() {
			t.Helper()
			if err := w.Due(w.ctx); err != nil {
				t.Fatal(err)
			}
		}
		due()
		w.is("the list", w.titles(w.All(w.ctx, visitor, 0)), "")
		w.now = w.now.Add(time.Hour)
		due()
		r, err := w.Named(w.ctx, visitor, "person1", "rank")
		if err != nil || r.Text != "Two." {
			t.Errorf("the text is %q, and the error is %v", r.Text, err)
		}
		_, err = w.Schedule(w.ctx, kim, a.ID, a.Version, w.now.Add(time.Hour))
		w.kind(err, errs.Conflict)

		// The author can stop it, and so can a moderator.
		b := w.create("Kernel", "One.")
		b = w.must(w.Schedule(w.ctx, kim, b.ID, b.Version, w.now.Add(time.Hour)))
		b = w.must(w.Unpublish(w.ctx, kim, b.ID))
		w.is("the state", string(b.State), "draft")
		b = w.must(w.Schedule(w.ctx, kim, b.ID, b.Version, w.now.Add(time.Hour)))
		w.stopped = errs.New(errs.Denied, "stop")
		w.now = w.now.Add(2 * time.Hour)
		due()
		b, _ = w.Get(w.ctx, kim, b.ID)
		w.is("the state", string(b.State), "draft")
		w.is("the list", w.titles(w.All(w.ctx, visitor, 0)), "Rank")
	})
}

func TestUnpublish(t *testing.T) {
	each(t, func(w *world) {
		a := w.publish(w.create("Rank", "One."))
		first := a.Published
		a = w.must(w.Unpublish(w.ctx, kim, a.ID))
		_, err := w.Read(w.ctx, kim, a.ID)
		w.kind(err, errs.NotFound)
		w.is("the list", w.titles(w.By(w.ctx, visitor, 1, 0)), "")
		a = w.publish(a)
		w.is("the address", a.URL, "/@person1/rank")
		if !a.Published.Equal(first) {
			t.Errorf("the time is %v, want %v", a.Published, first)
		}
		w.is("the events", w.events(), "created2 deleted0 edited2")
	})
}

func TestLists(t *testing.T) {
	each(t, func(w *world) {
		a := w.create("Old", "About #algebra.")
		w.create("Private", "About #algebra.")
		b := w.create("Rank", "This text explains it.")
		b = w.publish(w.save(b, Change{About: &[]ref.Ref{rank, rank}}))
		if len(b.About) != 1 {
			t.Errorf("the concepts are %v", b.About)
		}
		w.publish(a) // it was written first, and it is public last
		c := w.must(w.Create(w.ctx, lan, Change{Title: new("Kernel"), Text: new("See [[rank]].")}))
		w.must(w.Publish(w.ctx, lan, c.ID, c.Version, ""))

		w.is("all", w.titles(w.All(w.ctx, visitor, 0)), "Kernel, Old, Rank")
		w.is("by kim", w.titles(w.By(w.ctx, visitor, 1, 0)), "Old, Rank")
		w.is("followed", w.titles(w.Followed(w.ctx, lan, 0)), "Kernel, Old, Rank")
		w.is("the tag", w.titles(w.About(w.ctx, visitor, ref.Ref{Kind: ref.Tag, Key: "Algebra"}, 0)), "Old")
		w.is("the concept", w.titles(w.About(w.ctx, visitor, rank, 0)), "Rank")
		_, err := w.Followed(w.ctx, visitor, 0)
		w.kind(err, errs.SignIn)
		l, err := w.Mine(w.ctx, kim, 0)
		if err != nil || len(l.Drafts) != 3 || l.Drafts[0].Title != "Rank" || l.Drafts[0].Text != "" {
			t.Errorf("the articles of kim are %+v, %v", l, err)
		}

		draft := w.create("Not ready", "One.")
		if some, err := w.Some(w.ctx, kim, []id.ID{draft.ID, a.ID}); err != nil || len(some) != 1 || some[0].ID != a.ID {
			t.Errorf("some articles are %+v, %v", some, err)
		}

		w.blocked = true
		w.is("all for lan", w.titles(w.All(w.ctx, lan, 0)), "Kernel")
		_, err = w.Read(w.ctx, lan, a.ID)
		w.kind(err, errs.NotFound)
		w.blocked, w.closed = false, 1
		w.is("all", w.titles(w.All(w.ctx, visitor, 0)), "Kernel")
		_, err = w.Read(w.ctx, visitor, a.ID)
		w.kind(err, errs.NotFound)
	})
}

// A concept can get a new name in a later edition.
func TestOldNames(t *testing.T) {
	newer := ref.Ref{Kind: ref.Concept, Key: "math/newer"}
	each(t, func(w *world) {
		a := w.create("Rank", "It has a link to [[rank]] and to [[nothing]].")
		offer, err := w.Offer(w.ctx, kim, a)
		if err != nil || len(offer) != 1 || offer[0].Ref != rank {
			t.Errorf("the concepts to choose from are %+v, %v", offer, err)
		}
		w.publish(w.save(a, Change{About: &[]ref.Ref{rank}}))
		w.is("the new name", w.titles(w.About(w.ctx, visitor, newer, 0)), "Rank")
		w.is("another concept", w.titles(w.About(w.ctx, visitor, ref.Ref{Kind: ref.Concept, Key: "math/kernel"}, 0)), "")

		p, err := w.Writer(w.ctx, "person1")
		if err != nil || p.ID != 1 {
			t.Errorf("the writer is %+v, %v", p, err)
		}
		_, err = w.Writer(w.ctx, "nobody")
		w.kind(err, errs.NotFound)
	}, func(o *Options) {
		o.Names = func(_ context.Context, r ref.Ref) ([]ref.Ref, error) {
			if r == newer {
				return []ref.Ref{newer, rank}, nil
			}
			return []ref.Ref{r}, nil
		}
	})
}

func TestPages(t *testing.T) {
	each(t, func(w *world) {
		for i := range PageSize + 2 {
			w.publish(w.create(fmt.Sprint("Text ", i), "One."))
		}
		l, err := w.All(w.ctx, visitor, 0)
		if err != nil || len(l.Articles) != PageSize {
			t.Fatalf("%d articles, %v", len(l.Articles), err)
		}
		w.is("the rest", w.titles(w.All(w.ctx, visitor, l.Next)), "Text 1, Text 0")
		m, err := w.Mine(w.ctx, kim, 0)
		if err != nil || len(m.Drafts) != PageSize {
			t.Fatalf("%d drafts, %v", len(m.Drafts), err)
		}
		m, err = w.Mine(w.ctx, kim, m.Next)
		if err != nil || len(m.Drafts) != 2 || m.Next != 0 {
			t.Errorf("the rest has %d drafts, %v", len(m.Drafts), err)
		}
	})
}

func TestNewcomers(t *testing.T) {
	each(t, func(w *world) {
		person := access.Viewer{User: id.At(w.now.Add(-time.Hour))}
		publish := func() error {
			a := w.must(w.Create(w.ctx, person, Change{Title: new("Rank"), Text: new("One.")}))
			_, err := w.Publish(w.ctx, person, a.ID, a.Version, "")
			return err
		}
		if err := publish(); err != nil {
			t.Fatal(err)
		}
		w.kind(publish(), errs.TooMany)

		// A scheduled article waits, and it does not get lost.
		b := w.must(w.Create(w.ctx, person, Change{Title: new("Kernel"), Text: new("One.")}))
		w.must(w.Schedule(w.ctx, person, b.ID, b.Version, w.now.Add(time.Hour)))
		w.now = w.now.Add(2 * time.Hour)
		if err := w.Due(w.ctx); err != nil {
			t.Fatal(err)
		}
		b, _ = w.Get(w.ctx, person, b.ID)
		w.is("the state", string(b.State), "scheduled")
		w.now = w.now.Add(24 * time.Hour)
		if err := w.Due(w.ctx); err != nil {
			t.Fatal(err)
		}
		b, _ = w.Get(w.ctx, person, b.ID)
		w.is("the state", string(b.State), "published")
	}, func(o *Options) { o.Newcomers = &Newcomers{Days: 3, Articles: 1} })
}

func TestModerators(t *testing.T) {
	each(t, func(w *world) {
		a := w.publish(w.create("Rank", "One."))
		object := ref.Of(ref.Article, a.ID)
		card, text, err := w.Copy(w.ctx, object)
		if err != nil || card.URL != a.URL || card.Author != 1 || text != "# Rank\n\nOne." {
			t.Errorf("the copy is %+v %q %v", card, text, err)
		}
		do := func(fn func(tx *db.Tx) error) {
			t.Helper()
			if err := w.d.Write(w.ctx, fn); err != nil {
				t.Fatal(err)
			}
		}
		do(func(tx *db.Tx) error { return w.Hide(tx, object, true) })
		_, err = w.Read(w.ctx, visitor, a.ID)
		w.kind(err, errs.NotFound)
		// The author sees it, and a change does not bring it back.
		if r, err := w.Read(w.ctx, kim, a.ID); err != nil || !r.Hidden {
			t.Errorf("the author gets %+v, %v", r, err)
		}
		w.publish(w.save(a, Change{Text: new("Two.")}))
		w.is("the list", w.titles(w.All(w.ctx, kim, 0)), "")
		if r, err := w.Inspect(w.ctx, "en", a.ID); err != nil || r.Text != "Two." {
			t.Errorf("a moderator gets %+v, %v", r, err)
		}
		do(func(tx *db.Tx) error { return w.Hide(tx, object, false) })
		w.is("the list", w.titles(w.All(w.ctx, visitor, 0)), "Rank")
		do(func(tx *db.Tx) error { return w.Remove(tx, object) })
		_, err = w.Get(w.ctx, kim, a.ID)
		w.kind(err, errs.NotFound)
		w.is("the events", w.events(), "created2 edited0 edited0 edited2 deleted0")

		// Each event has the time when the article came out, so that a list of another feature keeps its order.
		type one struct{ Data string }
		var list []one
		do(func(tx *db.Tx) (err error) {
			list, err = tx.All[one]("SELECT DISTINCT data FROM event")
			return err
		})
		if want := fmt.Sprintf(`{"published":"%v"}`, id.At(a.Published)); len(list) != 1 || list[0].Data != want {
			t.Errorf("the events have %v, want %s", list, want)
		}
	})
}

func TestCards(t *testing.T) {
	each(t, func(w *world) {
		a, b := w.publish(w.create("Rank", "One.")), w.create("Kernel", "One.")
		x, y := ref.Of(ref.Article, a.ID), ref.Of(ref.Article, b.ID)
		cards, err := w.Resolve(w.ctx, kim, []ref.Ref{x, y, rank})
		if err != nil || len(cards) != 1 || cards[x].Title != "Rank" || cards[x].Subtitle != "@person1" {
			t.Errorf("the cards are %+v, %v", cards, err)
		}
	})
}

func TestKeep(t *testing.T) {
	each(t, func(w *world) {
		a := w.publish(w.create("Rank", "One."))
		a = w.save(a, Change{Text: new("One more."), Series: new("Ten days")})
		a = w.must(w.Publish(w.ctx, kim, a.ID, a.Version, "One was not all."))
		w.save(a, Change{Text: new("Two."), Licence: new(BY)})
		b := w.must(w.Create(w.ctx, kim, Change{Title: new("A \"new\" text"), Text: new("Three."), Lang: new("vi"), Origin: &a.ID}))
		other := w.must(w.Create(w.ctx, lan, Change{Title: new("Kernel")}))

		var file bytes.Buffer
		z := archive.New(&file)
		if err := w.Export(w.ctx, 1, z.Folder("blog")); err != nil {
			t.Fatal(err)
		}
		if err := z.Close("learn3"); err != nil {
			t.Fatal(err)
		}
		r, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len()))
		if err != nil {
			t.Fatal(err)
		}
		has := func(name string, words ...string) {
			t.Helper()
			f, err := r.Open(name)
			if err != nil {
				t.Error(err)
				return
			}
			text, err := io.ReadAll(f)
			if err != nil {
				t.Error(err)
			}
			for _, word := range words {
				if !strings.Contains(string(text), word) {
					t.Errorf("%s has no %q:\n%s", name, word, text)
				}
			}
		}
		has("blog/rank.md", "One more.", `slug: "rank"`, `series: "Ten days"`, "published: 2027-03-01T")
		has("blog/drafts/"+a.ID.String()+".md", "Two.", `licence: "CC-BY-4.0"`)
		has("blog/drafts/"+b.ID.String()+".md", "Three.", `title: "A \"new\" text"`, `translation_of: "`+a.ID.String())
		has("blog/revisions.json", "One.", "One was not all.")
		has("blog/series.json", `"Ten days"`, `"ten-days"`, a.ID.String())

		if err := w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, 1) }); err != nil {
			t.Fatal(err)
		}
		if err := w.d.Read(w.ctx, func(tx *db.Tx) error {
			for table, want := range map[string]int{"blog_article": 1, "blog_revision": 0, "blog_name": 0, "blog_about": 0, "blog_series": 0} {
				if n, err := tx.One[int]("SELECT COUNT(*) FROM " + table); err != nil || n != want {
					t.Errorf("%s has %d rows, %v", table, n, err)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Get(w.ctx, lan, other.ID); err != nil {
			t.Error(err)
		}
	})
}
