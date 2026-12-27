package moderate

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// news runs the filter over the event of a thing.
func (w *world) news(bus *event.Bus, kind string, object ref.Ref, level access.Level) {
	w.t.Helper()
	author := w.things[object].author
	w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
		return event.Append(tx, event.Event{Kind: kind, Actor: author, Object: object, Author: author, Audience: access.Audience{Level: level}, At: w.now}, nil)
	}))
	w.ok(bus.Drain(w.ctx))
}

func (w *world) queue() []Case {
	w.t.Helper()
	cases, _, err := w.Queue(w.ctx, as(minh))
	w.ok(err)
	return cases
}

func (w *world) bus() *event.Bus {
	bus := event.NewBus(w.d, nil)
	w.Subscribe(bus)
	return bus
}

func TestFilterLinks(t *testing.T) {
	each(t, func(w *world) {
		bus := w.bus()
		w.ok(w.AddSite(w.ctx, as(minh), "https://www.Pills.example/buy?x=1"))

		w.news(bus, "post.created", w.post(1, kim, "I read https://notpills.example/ and [this](https://pills.example.org)."), access.Public)
		w.news(bus, "post.created", w.post(2, kim, "For my friends: https://pills.example"), access.Space)
		w.news(bus, "post.created", w.post(3, thu, "Do not open https://pills.example"), access.Public)
		w.news(bus, "post.created", w.post(4, kim, "The site is `https://pills.example`."), access.Public)
		if list := w.queue(); len(list) != 0 {
			t.Fatalf("the queue has %+v", list)
		}

		bad := w.post(5, kim, "Buy [here](https://shop.pills.example/now)")
		w.news(bus, "post.created", bad, access.Public)
		x := w.only()
		f := w.file(minh, x)
		if want := (Said{ID: f.Said[0].ID, Rule: Linked, Reason: Spam, Note: "pills.example"}); f.Object != bad || f.Said[0] != want {
			t.Errorf("the case is about %v with %+v", f.Object, f.Said)
		}

		// A person can report it too, and an edit changes nothing in the open case.
		w.report(lan, bad)
		w.news(bus, "post.edited", bad, access.Public)
		if f := w.file(minh, x); f.Reports != 2 || len(f.Said) != 2 {
			t.Errorf("the case has %d reports: %+v", f.Reports, f.Said)
		}

		// A moderator found nothing wrong, so an edit does not bring this link back. Another site on the list does.
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Keep}))
		w.ok(w.AddSite(w.ctx, as(minh), "casino.example"))
		w.things[bad].text += "!"
		w.news(bus, "post.edited", bad, access.Public)
		if list := w.queue(); len(list) != 0 {
			t.Errorf("the queue has %+v", list)
		}
		w.things[bad].text += " https://casino.example"
		w.news(bus, "post.edited", bad, access.Public)
		if f := w.file(minh, w.only()); f.Said[0].Note != "casino.example" {
			t.Errorf("the reports are %+v", f.Said)
		}
		list, err := w.Totals(w.ctx)
		w.ok(err)
		if list[0].Filter != 2 || list[0].Reports[Spam] != 1 {
			t.Errorf("the totals are %+v", list[0])
		}
	})
}

func TestFilterRepeated(t *testing.T) {
	each(t, func(w *world) {
		bus := w.bus()
		const text = "Learn mathematics in seven days with my new course"
		n := 0
		say := func(author id.ID, text string) {
			n++
			w.news(bus, "post.created", w.post(n, author, text), access.Public)
		}
		waiting := func(want int) {
			t.Helper()
			if list := w.queue(); len(list) != want {
				t.Fatalf("after %d posts the queue has %d cases, want %d", n, len(list), want)
			}
		}
		for range 5 {
			say(kim, "Thank you!")
		}
		say(kim, text)
		say(lan, "LEARN mathematics\nin seven  days with my new\u200b course")
		w.news(bus, "post.edited", ref.Of(ref.Post, id.ID(n)), access.Public) // the same thing again is not one more
		waiting(0)
		say(kim, text)
		waiting(1)
		if f := w.file(minh, w.only()); f.Said[0].Rule != Repeated || f.Said[0].Note != "3" {
			t.Errorf("the reports are %+v", f.Said)
		}
		say(kim, text) // one open case about a person and a text is sufficient
		waiting(1)
		say(lan, text)
		waiting(2)

		// The text is fine, so more of it is fine too.
		for _, c := range w.queue() {
			w.ok(w.Act(w.ctx, as(minh), c.ID, Order{Kind: Keep}))
		}
		say(kim, text)
		waiting(0)

		// A short text with a link counts too. The memory of the filter is one day long.
		say(kim, "Look: https://a.example")
		say(kim, "Look: https://a.example")
		w.now = w.now.Add(25 * time.Hour)
		w.ok(w.clean(w.ctx))
		var left int
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
			left, err = tx.One[int]("SELECT COUNT(*) FROM moderate_text")
			return err
		}))
		if left != 0 {
			t.Errorf("the filter remembers %d texts", left)
		}
		say(kim, "Look: https://a.example")
		say(kim, "Look: https://a.example")
		waiting(0)
		say(kim, "Look: https://a.example")
		waiting(1)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
	})
}

func TestSites(t *testing.T) {
	each(t, func(w *world) {
		w.kind(errs.Denied, w.AddSite(w.ctx, as(lan), "a.example"))
		w.kind(errs.Denied, w.RemoveSite(w.ctx, as(lan), "a.example"))
		_, err := w.Sites(w.ctx, as(lan))
		w.kind(errs.Denied, err)
		for _, s := range []string{"", "example", "a b.example", "https://", "http:///"} {
			w.kind(errs.Invalid, w.AddSite(w.ctx, as(minh), s))
		}
		w.ok(w.AddSite(w.ctx, as(minh), " b.example\n"))
		w.ok(w.AddSite(w.ctx, as(minh), "bücher.example"))
		w.kind(errs.Invalid, w.AddSite(w.ctx, as(minh), "b.example"))
		w.kind(errs.Invalid, w.AddSite(w.ctx, as(minh), "shop.b.example")) // b.example has it
		list, err := w.Sites(w.ctx, as(thu))
		w.ok(err)
		if len(list) != 2 || list[0] != (Site{"b.example", minh, w.now}) || list[1].Host != "xn--bcher-kva.example" {
			t.Errorf("the list is %+v", list)
		}
		w.ok(w.RemoveSite(w.ctx, as(thu), "b.example"))
		if list, err := w.Sites(w.ctx, as(thu)); err != nil || len(list) != 1 {
			t.Errorf("the list is %+v, %v", list, err)
		}
	})
}

// A browser opens the same site with all of these.
func TestHost(t *testing.T) {
	for _, s := range []string{
		"https://a.example", "HTTP://A.Example:8080/x?y#z", "https://a.example.?q", "https://kim:secret@a.example/", `https:\\a.example\x`, "https:///a.example", "https:a.example",
		"https://%61.example", "https://a。example/", "mailto:kim@a.example?subject=x", "a.example/page", "a.example:443",
	} {
		if got := host(s); got != "a.example" {
			t.Errorf("the site of %s is %q", strconv.Quote(s), got)
		}
	}
	if got := domains("a.b.example"); !slices.Equal(got, []string{"a.b.example", "b.example", "example"}) {
		t.Errorf("the names are %q", got)
	}
	if got := same("A  \u200bb\n" + strings.Repeat("c", 3)); got != "abccc" {
		t.Errorf("the text is %q", got)
	}
}
