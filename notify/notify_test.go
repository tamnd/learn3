package notify

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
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
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/webpush/pushtest"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
	an
	binh
)

var names = []string{"nobody", "kim", "lan", "minh", "an", "binh"}

type world struct {
	*Service
	t       *testing.T
	ctx     context.Context
	d       *db.DB
	now     time.Time
	box     mailtest.Box
	phones  pushtest.Box
	signed  map[id.ID]string    // the sessions that are open, with their browsers
	hidden  map[id.ID][]id.ID   // whom a person muted or blocked
	left    []id.ID             // people who left the site
	closed  map[ref.Ref][]id.ID // who cannot read a thing
	lang    map[id.ID]string
	noMail  []id.ID
	lesson  Lesson // what is next for everybody
	work    Work   // what everybody did
	broken  error  // of the two before
	offered []News // the questions that the site can offer, the best one first
	seq     int64
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if i > 0 && !slices.Contains(w.left, i) {
			out[i] = access.Person{ID: i, Handle: names[i]}
		}
	}
	return out, nil
}

func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }

func (w *world) Hidden(_ context.Context, p id.ID) ([]id.ID, error) { return w.hidden[p], nil }

func (w *world) Blocks(context.Context, id.ID, id.ID) (bool, error) { return false, nil }

func (w *world) cards(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	for _, r := range refs {
		if !slices.Contains(w.closed[r], access.From(ctx).User) {
			out[r] = ref.Card{Ref: r, Title: "The " + r.String(), URL: "/" + r.Key}
		}
	}
	return out, nil
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		// This is a Saturday, 10 in the morning.
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC), hidden: map[id.ID][]id.ID{}, closed: map[ref.Ref][]id.ID{}, lang: map[id.ID]string{}, signed: map[id.ID]string{}}
		s, err := New(d, Options{
			News:   func(context.Context, event.Event) ([]News, error) { return nil, nil },
			Cards:  w.cards,
			People: w,
			Viewer: func(_ context.Context, p id.ID) (access.Viewer, error) {
				if slices.Contains(w.left, p) {
					return access.Viewer{}, errs.New(errs.NotFound, "gone")
				}
				return access.Viewer{User: p, Lang: w.lang[p]}, nil
			},
			Offer: func(ctx context.Context, v access.Viewer, had []ref.Ref) (News, error) {
				if access.From(ctx).User != v.User {
					return News{}, errors.New("the context has another viewer")
				}
				for _, n := range w.offered {
					if !slices.Contains(had, n.Object) {
						return n, nil
					}
				}
				return News{}, nil
			},
			Next: func(ctx context.Context, v access.Viewer) (Lesson, error) { return w.lesson, w.broken },
			Week: func(ctx context.Context, v access.Viewer) (Work, error) { return w.work, w.broken },
			Mail: &w.box,
			Push: &w.phones,
			Sessions: func(context.Context, id.ID) (map[id.ID]string, error) {
				if w.signed == nil {
					return nil, errors.New("no sessions now")
				}
				return maps.Clone(w.signed), nil
			},
			Address: func(_ context.Context, p id.ID) (string, error) {
				if slices.Contains(w.noMail, p) {
					return "", nil
				}
				return names[p] + "@example.org", nil
			},
			URL: "https://learn.example/", Site: "Study room",
			Now: func() time.Time { return w.now },
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "notify", FS: (*Service)(nil).Migrations()})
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

var question = ref.Of(ref.Thread, id.ID(100))

// tells stores one piece of news for Kim, with a new comment for each call.
func (w *world) tells(what What, actor id.ID, about ref.Ref) ref.Ref {
	w.t.Helper()
	w.seq++
	object := ref.Of(ref.Comment, id.ID(1000+w.seq))
	w.ok(w.tell(w.ctx, News{Person: kim, What: what, Actor: actor, About: about, Object: object}, w.now))
	return object
}

// reads checks the list of a person. A new line has a star.
func (w *world) reads(p id.ID, want ...string) Page {
	w.t.Helper()
	page, err := w.List(w.ctx, as(p), 0)
	w.ok(err)
	var got []string
	for _, i := range page.Items {
		var who []string
		for _, x := range i.People {
			who = append(who, x.Handle)
		}
		s := fmt.Sprintf("%s %s", i.What, strings.Join(who, ","))
		if i.Others > 0 {
			s += fmt.Sprintf("+%d", i.Others)
		}
		if i.Count > 1 {
			s += fmt.Sprintf(" x%d", i.Count)
		}
		if i.New {
			s += " *"
		}
		got = append(got, s)
	}
	if !slices.Equal(got, want) {
		w.t.Fatalf("the list is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	return page
}

func (w *world) counts(p id.ID, want int) {
	w.t.Helper()
	if n, err := w.Count(w.ctx, as(p)); err != nil || n != want {
		w.t.Fatalf("%d new things, %v, want %d", n, err, want)
	}
}

func TestList(t *testing.T) {
	each(t, func(w *world) {
		other := ref.Of(ref.Thread, id.ID(101))
		w.tells(Answered, lan, question)
		w.tells(Answered, minh, question)
		w.tells(Answered, lan, other)
		w.reads(kim, "answered lan *", "answered minh,lan x2 *")
		w.counts(kim, 3)
		w.reads(lan)
		w.tells(Answered, lan, question)
		w.reads(kim, "answered lan,minh x3 *", "answered lan *")
		w.tells(Answered, an, question)
		w.reads(kim, "answered an,lan,minh x4 *", "answered lan *")
		w.tells(Answered, binh, question)
		page := w.reads(kim, "answered binh,an+2 x5 *", "answered lan *")

		// What a person saw stays in the list, and a new thing about it is a line of its own.
		w.ok(w.Seen(w.ctx, as(kim), page.Until))
		w.counts(kim, 0)
		w.tells(Answered, lan, question)
		w.reads(kim, "answered lan *", "answered binh,an+2 x5", "answered lan")

		_, err := w.List(w.ctx, access.Viewer{}, 0)
		w.kind(errs.SignIn, err)
		w.kind(errs.SignIn, w.Seen(w.ctx, access.Viewer{}, page.Until))
		if n, err := w.Count(w.ctx, access.Viewer{}); n != 0 || err != nil {
			t.Fatal(n, err)
		}
	})
}

func TestDaysAndKinds(t *testing.T) {
	each(t, func(w *world) {
		follows := func(p id.ID) {
			w.ok(w.tell(w.ctx, News{Person: kim, What: Followed, Actor: p, Object: ref.Of(ref.User, p), Once: "follow:" + p.String()}, w.now))
		}
		follows(lan)
		follows(minh)
		follows(minh) // who left and came back
		w.now = w.now.AddDate(0, 0, 1)
		follows(an)
		w.reads(kim, "followed an *", "followed minh,lan x2 *")

		// A tag shows no names, and a verdict has nobody.
		for i := range 3 {
			w.ok(w.tell(w.ctx, News{Person: kim, What: Tagged, Actor: lan, About: ref.Ref{Kind: ref.Tag, Key: "topology"}, Object: ref.Of(ref.Post, id.ID(50+i))}, w.now))
		}
		w.ok(w.tell(w.ctx, News{Person: kim, What: Decided, More: "gap", Object: question, Once: "a"}, w.now))
		w.ok(w.tell(w.ctx, News{Person: kim, What: Decided, More: "correct", Object: question, Once: "b"}, w.now))
		w.reads(kim, "decided  *", "decided  *", "tagged  x3 *", "followed an *", "followed minh,lan x2 *")
	})
}

func TestWhoGetsNews(t *testing.T) {
	each(t, func(w *world) {
		// Nobody gets news about their own work, and a thing is news one time.
		w.tells(Replied, kim, question)
		n := News{Person: kim, What: Replied, Actor: lan, Object: question}
		w.ok(w.tell(w.ctx, n, w.now))
		n.What = Named
		w.ok(w.tell(w.ctx, n, w.now))
		w.reads(kim, "replied lan *")

		w.hidden[kim] = []id.ID{minh}
		w.tells(Replied, minh, question)
		secret := ref.Of(ref.Thread, id.ID(102))
		w.closed[secret] = []id.ID{kim}
		w.tells(Replied, lan, secret)
		w.left = []id.ID{binh}
		w.ok(w.tell(w.ctx, News{Person: binh, What: Replied, Actor: lan, Object: question}, w.now))
		w.ok(w.tell(w.ctx, News{What: Replied, Actor: lan, Object: question}, w.now))
		w.reads(kim, "replied lan *")
		w.left = nil
		w.reads(binh)

		// What was open at that time can be closed now.
		w.tells(Named, an, question)
		w.reads(kim, "named an *", "replied lan *")
		w.hidden[kim] = []id.ID{an}
		w.reads(kim, "replied lan *")
		w.left = []id.ID{lan}
		w.reads(kim)
		w.left, w.hidden[kim] = nil, nil
		w.closed[question] = []id.ID{kim}
		w.reads(kim)

		// An event from last week has a line, and the line is not new.
		w.ok(w.tell(w.ctx, News{Person: lan, What: Replied, Actor: an, Object: question}, w.now.AddDate(0, 0, -7)))
		w.reads(lan, "replied an")
		if err := w.tell(w.ctx, News{Person: lan, What: "other"}, w.now); err == nil {
			t.Fatal("there is news of an unknown kind")
		}
	})
}

func TestPages(t *testing.T) {
	each(t, func(w *world) {
		for i := range pageRows + 5 {
			w.tells(Answered, lan, ref.Of(ref.Thread, id.ID(200+i)))
		}
		first, err := w.List(w.ctx, as(kim), 0)
		w.ok(err)
		if len(first.Items) != pageRows || first.Next == 0 {
			t.Fatalf("%d lines, and then %v", len(first.Items), first.Next)
		}
		second, err := w.List(w.ctx, as(kim), first.Next)
		w.ok(err)
		if len(second.Items) != 5 || second.Next != 0 || second.Items[0].ID >= first.Items[pageRows-1].ID {
			t.Fatalf("%d lines, and then %v", len(second.Items), second.Next)
		}
	})
}

func TestVisit(t *testing.T) {
	each(t, func(w *world) {
		other := ref.Of(ref.Thread, id.ID(101))
		w.tells(Answered, lan, question)
		w.tells(Answered, lan, other)
		c := w.tells(Named, lan, other)
		visit := func(want int, keys ...string) {
			t.Helper()
			if n, err := w.Visit(w.ctx, as(kim), keys...); err != nil || n != want {
				t.Fatalf("%d new things, %v, want %d", n, err, want)
			}
		}
		visit(3, "threads", "0", "nothing")
		visit(2, "comments", c.Key)
		visit(1, "threads", question.Key)
		visit(1)
		w.reads(kim, "named lan", "answered lan *", "answered lan")
		visit(0, other.Key)
		visit(0, other.Key)
	})
}

func TestSettings(t *testing.T) {
	each(t, func(w *world) {
		x, err := w.Settings(w.ctx, as(kim))
		w.ok(err)
		if x.Letters != EachDay || x.QuietFrom != 22 || x.QuietTo != 7 || len(x.Topics) != len(Topics()) || x.Topics[Thanks] != (Channel{true, NoMail, false}) || x.Topics[Questions] != (Channel{false, NoMail, false}) {
			t.Fatalf("%+v", x)
		}
		x, err = w.Set(w.ctx, as(kim), Change{Topics: map[Topic]Channel{Replies: {false, NoMail, false}, Thanks: {false, Soon, false}}, QuietFrom: new(0), Zone: new("Asia/Ho_Chi_Minh"), Lang: new("vi")})
		w.ok(err)
		y, err := w.Settings(w.ctx, as(kim))
		w.ok(err)
		if y.QuietFrom != 0 || y.QuietTo != 7 || y.Zone != "Asia/Ho_Chi_Minh" || y.Letters != EachDay || y.Topics[Replies] != (Channel{false, NoMail, false}) || y.Topics[Checks] != (Channel{true, Digest, true}) || fmt.Sprint(x) != fmt.Sprint(y) {
			t.Fatalf("%+v, and then %+v", x, y)
		}
		w.tells(Replied, lan, question)
		w.reads(kim)
		w.tells(Helped, lan, question) // only by mail
		w.reads(kim)
		w.counts(kim, 0)

		// A program can send all settings back as it got them.
		x.Topics[Tags] = Channel{true, Soon, false}
		x, err = w.Set(w.ctx, as(kim), Change{Topics: x.Topics})
		w.ok(err)
		if x.Topics[Tags] != (Channel{true, Soon, false}) || x.Topics[Moderation] != (Channel{true, Soon, true}) {
			t.Fatalf("%+v", x)
		}
		for _, c := range []Change{
			{Topics: map[Topic]Channel{"other": {true, Digest, false}}},
			{Topics: map[Topic]Channel{Moderation: {false, NoMail, false}}},
			{Topics: map[Topic]Channel{Replies: {true, "often", false}}},
			{Letters: new(Letters("hour"))},
			{QuietFrom: new(24)}, {QuietTo: new(-1)},
			{Zone: new("Local")}, {Zone: new("Mars/Base")},
			{Lang: new(strings.Repeat("v", 201))},
		} {
			_, err := w.Set(w.ctx, as(kim), c)
			w.kind(errs.Invalid, err)
		}
		_, err = w.Set(w.ctx, access.Viewer{}, Change{})
		w.kind(errs.SignIn, err)
		_, err = w.Settings(w.ctx, access.Viewer{})
		w.kind(errs.SignIn, err)
	})
}

func TestQuietHours(t *testing.T) {
	at := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	night := Settings{QuietFrom: 22, QuietTo: 7}
	for _, c := range []struct {
		x      Settings
		now    string
		quiet  bool
		digest string
	}{
		{night, "2027-01-02T21:59:00Z", false, "2027-01-02T07:00:00Z"},
		{night, "2027-01-02T22:00:00Z", true, "2027-01-02T07:00:00Z"},
		{night, "2027-01-02T06:59:00Z", true, "2027-01-01T07:00:00Z"},
		{night, "2027-01-02T07:00:00Z", false, "2027-01-02T07:00:00Z"},
		{Settings{QuietFrom: 9, QuietTo: 17}, "2027-01-02T12:00:00Z", true, "2027-01-01T17:00:00Z"},
		{Settings{QuietFrom: 7, QuietTo: 7}, "2027-01-02T07:30:00Z", false, "2027-01-02T07:00:00Z"},
		{Settings{QuietFrom: 22, QuietTo: 7, Zone: "Asia/Ho_Chi_Minh"}, "2027-01-02T00:30:00Z", false, "2027-01-02T00:00:00Z"},
		{Settings{QuietFrom: 22, QuietTo: 7, Zone: "Asia/Ho_Chi_Minh"}, "2027-01-02T16:00:00Z", true, "2027-01-02T00:00:00Z"},
		// 2027-01-04 is a Monday.
		{Settings{QuietFrom: 22, QuietTo: 7, Letters: Weekly}, "2027-01-04T06:00:00Z", true, "2026-12-28T07:00:00Z"},
		{Settings{QuietFrom: 22, QuietTo: 7, Letters: Weekly}, "2027-01-08T12:00:00Z", false, "2027-01-04T07:00:00Z"},
	} {
		if q, d := c.x.quiet(at(c.now)), c.x.digest(at(c.now)); q != c.quiet || !d.Equal(at(c.digest)) {
			t.Errorf("%+v at %s: quiet is %v and the digest is from %v, want %v and %s", c.x, c.now, q, d.UTC(), c.quiet, c.digest)
		}
	}
}

func TestLetters(t *testing.T) {
	each(t, func(w *world) {
		letters := func(want int) string {
			t.Helper()
			w.ok(w.post(w.ctx))
			list := w.box.Take()
			if len(list) != want {
				t.Fatalf("%d letters, want %d: %+v", len(list), want, list)
			}
			if want == 0 {
				return ""
			}
			if list[0].To != "kim@example.org" || !strings.HasPrefix(list[0].Stop, "https://learn.example/notifications/stop/") {
				t.Fatalf("%+v", list[0])
			}
			return list[0].Subject + "\n" + list[0].Text
		}
		has := func(text string, want ...string) {
			t.Helper()
			for _, s := range want {
				if !strings.Contains(text, s) {
					t.Fatalf("there is no %q in\n%s", s, text)
				}
			}
		}

		// The digest goes out at 7 in the morning, one time.
		w.tells(Answered, lan, question)
		w.tells(Answered, minh, question)
		post := ref.Of(ref.Post, id.ID(60))
		w.tells(Replied, lan, post)
		letters(0)
		w.now = w.now.Add(20 * time.Hour) // 6 in the morning
		letters(0)
		w.now = w.now.Add(time.Hour)
		text := letters(1)
		has(text, "Study room: 2 new notifications\n", "Hello @kim,", "- @lan replied to you\n", "- @minh and @lan answered your question: The "+question.String()+"\n", "https://learn.example/notifications\n", "https://learn.example/notifications/settings\n")
		if strings.Contains(text, post.Key) {
			t.Fatalf("the letter has the text of a post:\n%s", text)
		}
		letters(0)

		// What a person saw on the site is in no letter.
		w.tells(Answered, lan, question)
		page, err := w.List(w.ctx, as(kim), 0)
		w.ok(err)
		w.ok(w.Seen(w.ctx, as(kim), page.Until))
		w.now = w.now.AddDate(0, 0, 1)
		letters(0)

		// A letter soon waits for the end of the quiet hours.
		_, err = w.Set(w.ctx, as(kim), Change{Topics: map[Topic]Channel{Replies: {true, Soon, false}}, Lang: new("vi-VN,vi;q=0.9")})
		w.ok(err)
		w.tells(Answered, lan, question)
		has(letters(1), "@lan đã trả lời câu hỏi của bạn: The "+question.String()+"\nChào @kim,")
		w.now = w.now.Add(16 * time.Hour) // 11 in the evening
		w.tells(Answered, lan, question)
		letters(0)
		w.now = w.now.Add(8 * time.Hour)
		w.lang[kim] = "en"
		has(letters(1), "@lan answered your question")

		// Without an address nothing waits.
		w.noMail = []id.ID{kim}
		w.tells(Answered, lan, question)
		letters(0)
		w.noMail = nil
		letters(0)

		// The code of a letter ends all letters.
		w.tells(Answered, lan, question)
		w.ok(w.post(w.ctx))
		stop := w.box.Take()[0].Stop
		w.tells(Answered, minh, question)
		w.kind(errs.NotFound, w.Stop(w.ctx, "", StopNews))
		w.kind(errs.NotFound, w.Stop(w.ctx, "other", StopNews))
		w.ok(w.Stop(w.ctx, strings.TrimPrefix(stop, "https://learn.example/notifications/stop/"), StopNews))
		letters(0)
		w.tells(Answered, an, question)
		letters(0)
		if x, err := w.Settings(w.ctx, as(kim)); err != nil || x.Letters != Never {
			t.Fatal(x, err)
		}
		w.counts(kim, 6)
	})
}

// TestSentences writes a line for each kind of news in each language.
func TestSentences(t *testing.T) {
	for lang, tmpl := range letters {
		for w := range topics {
			for _, more := range []string{"", "correct", "gap", "wrong", "disputed", "accepted", "fixed", "declined", "open"} {
				var b strings.Builder
				if err := tmpl.ExecuteTemplate(&b, "says", line{Who: []string{"@lan", "@minh"}, Others: 2, What: w, More: more, Title: "Lines"}); err != nil {
					t.Fatal(err)
				}
				s := b.String()
				if strings.Contains(s, "Something new") || strings.Contains(s, "Có điều mới") || strings.Contains(s, "\n") || strings.Contains(s, "  ") || !strings.HasSuffix(s, " Lines") {
					t.Errorf("%s: the line for %s is %q", lang, w, s)
				}
			}
		}
	}
	for _, c := range []struct {
		who    []string
		others int
		want   string
	}{{[]string{"a"}, 0, "a"}, {[]string{"a", "b"}, 0, "a and b"}, {[]string{"a", "b", "c"}, 0, "a, b and c"}, {[]string{"a", "b"}, 2, "a, b and 2 others"}} {
		var b strings.Builder
		if err := letters[letterLangs[0]].ExecuteTemplate(&b, "who", line{Who: c.who, Others: c.others}); err != nil || b.String() != c.want {
			t.Errorf("%q, %v, want %q", b.String(), err, c.want)
		}
	}
}

func TestClean(t *testing.T) {
	each(t, func(w *world) {
		w.tells(Answered, lan, question)
		w.now = w.now.Add(waitTime + time.Hour)
		w.tells(Answered, minh, question)
		w.ok(w.clean(w.ctx))
		waits := func(want int) {
			t.Helper()
			var n int
			w.ok(w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
				n, err = tx.One[int]("SELECT COUNT(*) FROM notify_item WHERE mail > 0")
				return err
			}))
			if n != want {
				t.Fatalf("%d lines wait for a letter, want %d", n, want)
			}
		}
		waits(1)
		w.reads(kim, "answered minh,lan x2 *")
		w.now = w.now.Add(keepRows - time.Hour)
		w.ok(w.clean(w.ctx))
		w.reads(kim, "answered minh *")
		for range mostRows {
			w.tells(Answered, lan, question)
		}
		w.ok(w.clean(w.ctx))
		w.counts(kim, mostRows)
	})
}

func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		w.opt.Kinds = []string{"comment.created"}
		w.opt.Gone = []string{"comment.deleted", "thread.deleted"}
		w.opt.News = func(_ context.Context, e event.Event) ([]News, error) {
			return []News{{Person: e.Author, What: Answered, Actor: e.Actor, About: question, Object: e.Object}}, nil
		}
		bus := event.NewBus(w.d, nil)
		w.Subscribe(bus)
		send := func(kind string, actor, author id.ID, object ref.Ref) {
			t.Helper()
			w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
				return event.Append(tx, event.Event{Kind: kind, Actor: actor, Author: author, Object: object, At: w.now}, nil)
			}))
			w.ok(bus.Drain(w.ctx))
		}
		a, b := ref.Of(ref.Comment, id.ID(1)), ref.Of(ref.Comment, id.ID(2))
		send("comment.created", lan, kim, a)
		send("comment.created", minh, kim, b)
		w.reads(kim, "answered minh,lan x2 *")
		send("comment.deleted", lan, lan, a)
		w.reads(kim, "answered minh *")
		send("account.blocked", kim, 0, ref.Of(ref.User, minh))
		w.reads(kim)
		send("comment.created", lan, kim, ref.Of(ref.Comment, id.ID(3)))
		send("thread.deleted", kim, kim, question)
		w.reads(kim)
	})
}

func TestExportAndErase(t *testing.T) {
	each(t, func(w *world) {
		w.tells(Answered, lan, question)
		_, err := w.Set(w.ctx, as(kim), Change{Letters: new(Weekly), Reminder: new("19:30"), Week: new(true), Topics: map[Topic]Channel{Tags: {false, NoMail, false}}})
		w.ok(err)
		w.ok(w.tell(w.ctx, News{Person: lan, What: Answered, Actor: kim, Object: question}, w.now))
		var b bytes.Buffer
		z := archive.New(&b)
		w.ok(w.Export(w.ctx, kim, z.Folder("notify")))
		w.ok(z.Close("Test"))
		r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		w.ok(err)
		f, err := r.Open("notify/notifications.json")
		w.ok(err)
		text, err := io.ReadAll(f)
		w.ok(err)
		for _, s := range []string{`"letters": "week"`, `"reminder": "19:30"`, `"week": true`, `"answered"`, question.String()} {
			if !strings.Contains(string(text), s) {
				t.Fatalf("there is no %s in\n%s", s, text)
			}
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		w.reads(kim)
		w.reads(lan)
		if x, err := w.Settings(w.ctx, as(kim)); err != nil || x.Letters != EachDay || !x.Topics[Tags].Page || x.Week || x.Reminder != "" {
			t.Fatal(x, err)
		}
	})
}

// An open page hears of each change of its number, and of nothing else.
func TestSignals(t *testing.T) {
	each(t, func(w *world) {
		if w.d.Dialect().Name() != "sqlite" {
			return // the tests on Postgres hear the signals of each other
		}
		ctx, stop := context.WithCancel(w.ctx)
		ready, end := make(chan bool), make(chan error, 1)
		var got []string
		go func() {
			end <- w.d.Hear(ctx, "live", func() { close(ready) }, func(text string) { got = append(got, text) })
		}()
		<-ready
		signal := func(what string, want int, fn func()) {
			w.t.Helper()
			got = nil // the signals of SQLite come before the write returns
			fn()
			if len(got) != want || want > 0 && got[0] != `{"person":"`+kim.String()+`","frame":{"kind":"notify"}}` {
				w.t.Errorf("%s gives the signals %v, want %d", what, got, want)
			}
		}
		signal("an answer", 1, func() { w.tells(Replied, lan, question) })
		signal("an old answer", 0, func() {
			w.ok(w.tell(w.ctx, News{Person: kim, What: Replied, Actor: lan, About: question, Object: ref.Of(ref.Comment, id.ID(9))}, w.now.Add(-2*oldNews)))
		})
		visit := func(p id.ID, key string) func() {
			return func() {
				_, err := w.Visit(w.ctx, as(p), key)
				w.ok(err)
			}
		}
		signal("another page", 0, visit(kim, "feed"))
		signal("the page of somebody else", 0, visit(lan, question.Key))
		signal("the page of the question", 1, visit(kim, question.Key))
		signal("a second visit", 0, visit(kim, question.Key))
		w.tells(Replied, lan, question)
		until := w.reads(kim, "replied lan *", "replied lan x2").Until
		signal("the list", 1, func() { w.ok(w.Seen(w.ctx, as(kim), until)) })
		signal("the list again", 0, func() { w.ok(w.Seen(w.ctx, as(kim), until)) })
		stop()
		if err := <-end; !errors.Is(err, context.Canceled) {
			w.t.Error(err)
		}
	})
}

// TestPassed is about the news of a chat: what a person read there is not new.
func TestPassed(t *testing.T) {
	each(t, func(w *world) {
		topic, other := ref.Of(ref.Topic, id.ID(200)), ref.Of(ref.Topic, id.ID(201))
		says := func(p id.ID, about ref.Ref, m id.ID, seen bool) {
			t.Helper()
			w.ok(w.tell(w.ctx, News{Person: p, What: Replied, Actor: minh, About: about, Object: ref.Of(ref.Message, m), Wait: true, Seen: seen}, w.now))
		}
		passed := func(p id.ID, upto map[ref.Ref]id.ID) {
			t.Helper()
			w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Passed(tx, p, upto) }))
		}
		says(kim, topic, 11, false)
		says(kim, topic, 12, false)
		says(kim, other, 13, false)
		says(lan, topic, 11, false)
		w.tells(Answered, lan, question)
		w.counts(kim, 4)
		passed(kim, map[ref.Ref]id.ID{topic: 11})
		w.counts(kim, 3)
		passed(kim, map[ref.Ref]id.ID{topic: 10})
		w.counts(kim, 3)
		passed(kim, nil)
		passed(kim, map[ref.Ref]id.ID{topic: 12, other: 20})
		w.counts(kim, 1)
		// A line without a part is about the whole thing.
		w.ok(w.tell(w.ctx, News{Person: kim, What: Requested, Actor: minh, About: topic}, w.now))
		w.counts(kim, 2)
		passed(kim, map[ref.Ref]id.ID{topic: 0})
		w.counts(kim, 1)
		w.counts(lan, 1)

		// A person who has the page open read the message already.
		says(kim, topic, 14, true)
		w.counts(kim, 1)
		w.reads(kim, "replied minh x3", "requested minh", "answered lan *", "replied minh")

		// Only what is new goes into the letter.
		w.now = w.now.Add(24 * time.Hour)
		w.ok(w.post(w.ctx))
		for _, m := range w.box.Take() {
			if strings.Contains(m.Text, "replied to you") != (m.To == "lan@example.org") {
				t.Errorf("the letter to %s is %q", m.To, m.Text)
			}
		}
	})
}

// TestWithout leaves out a topic that the site has no news for.
func TestWithout(t *testing.T) {
	each(t, func(w *world) {
		w.opt.Without = []Topic{Groups}
		x, err := w.Settings(w.ctx, as(kim))
		w.ok(err)
		if _, ok := x.Topics[Groups]; ok || slices.Contains(w.Topics(), Groups) || len(x.Topics) != len(Topics())-1 {
			t.Errorf("the topics are %v and %v", x.Topics, w.Topics())
		}
		_, err = w.Set(w.ctx, as(kim), Change{Topics: map[Topic]Channel{Groups: {}}})
		w.kind(errs.Invalid, err)
	})
}
