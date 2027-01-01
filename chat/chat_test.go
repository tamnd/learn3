package chat

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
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
	thu
)

// The spaces of the tests. Both belong to the group with the id 100.
const (
	talk  id.ID = 200
	other id.ID = 201
)

var handles = []string{"", "kim", "lan", "minh", "thu"}

var all = Rights{Read: true, History: true, Write: true, Start: true}

var exercise = ref.Ref{Kind: ref.Exercise, Key: "math/exr:rank"}

// Two sections of a book.
var (
	lines1 = ref.Ref{Kind: ref.Section, Key: "math/1.1"}
	lines2 = ref.Ref{Kind: ref.Section, Key: "math/1.2"}
)

// world has a program around the service: people, and what each of them may do in a space.
type world struct {
	*Service
	t   *testing.T
	ctx context.Context
	d   *db.DB
	bus *event.Bus

	mu     sync.Mutex
	now    time.Time
	hides  map[id.ID][]id.ID
	gone   map[id.ID]bool
	places map[[2]id.ID]Place // by space and person
	stop   id.ID
	read   map[id.ID][]ref.Ref // the sections that a person read
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if i > 0 && int(i) < len(handles) && !w.gone[i] {
			out[i] = access.Person{ID: i, Handle: handles[i]}
		}
	}
	return out, nil
}

func (w *world) Handles(_ context.Context, list []string) (map[string]id.ID, error) {
	out := map[string]id.ID{}
	for _, h := range list {
		if i := slices.Index(handles, h); i > 0 {
			out[h] = id.ID(i)
		}
	}
	return out, nil
}

func (w *world) Hidden(_ context.Context, p id.ID) ([]id.ID, error) { return w.hides[p], nil }

func (w *world) Blocks(_ context.Context, a, b id.ID) (bool, error) {
	return slices.Contains(w.hides[a], b) || slices.Contains(w.hides[b], a), nil
}

func (w *world) place(_ context.Context, v access.Viewer, space id.ID) (Place, error) {
	p, ok := w.places[[2]id.ID{space, v.User}]
	if !ok {
		return p, errPlace
	}
	return p, nil
}

func (w *world) cards(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	for _, r := range refs {
		switch r {
		case exercise:
			out[r] = ref.Card{Ref: r, Title: "The rank", URL: "/rank"}
		case lines1, lines2:
			out[r] = ref.Card{Ref: r, Title: strings.TrimPrefix(r.Key, "math/"), URL: "/" + r.Key}
		}
	}
	return out, nil
}

func (w *world) known(_ context.Context, v access.Viewer, sections []ref.Ref) (map[ref.Ref]bool, error) {
	out := map[ref.Ref]bool{}
	for _, r := range sections {
		out[r] = slices.Contains(w.read[v.User], r)
	}
	return out, nil
}

// in gives a person rights in both spaces. The person is there since now.
func (w *world) in(p id.ID, r Rights) {
	for _, space := range []id.ID{talk, other} {
		w.places[[2]id.ID{space, p}] = Place{ID: space, Name: "Talk", Audience: access.In(100), Rights: r, Since: w.opt.IDs.Next()}
	}
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) { fn(start(t, d)) }, sets...)
}

var sets = []db.Set{event.Migrations, access.Migrations, {Feature: "chat", FS: (*Service)(nil).Migrations()}}

func start(t *testing.T, d *db.DB) *world {
	w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), hides: map[id.ID][]id.ID{}, gone: map[id.ID]bool{}, places: map[[2]id.ID]Place{}, read: map[id.ID][]ref.Ref{}}
	s, err := New(d, Options{
		People: w,
		Place:  w.place,
		Cards:  w.cards,
		Known:  w.known,
		MayWrite: func(_ context.Context, v access.Viewer) error {
			if v.User == w.stop {
				return errs.New(errs.Denied, "you are stopped")
			}
			return nil
		},
		Now: func() time.Time {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.now = w.now.Add(time.Millisecond)
			return w.now
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.opt.Pace.PerMinute, s.opt.Pace.Burst = 1e6, 1e6
	w.Service = s
	w.bus = event.NewBus(d, slog.New(slog.DiscardHandler))
	s.Subscribe(w.bus)
	for _, p := range []id.ID{kim, lan, minh} {
		w.in(p, all)
	}
	return w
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

func (w *world) send(p id.ID, d Draft) Message {
	w.t.Helper()
	m, err := w.Send(w.ctx, as(p), talk, d)
	w.ok(err)
	return m
}

// say writes in the topic with a name.
func (w *world) say(p id.ID, topic, text string) Message {
	w.t.Helper()
	return w.send(p, Draft{Name: topic, Text: text})
}

func (w *world) fails(want errs.Kind, p id.ID, d Draft) {
	w.t.Helper()
	_, err := w.Send(w.ctx, as(p), talk, d)
	w.kind(want, err)
}

// topics checks the list of topics, as "Rank 2 1 kim: Hello": name, messages, unread ones, and the last message.
func (w *world) topics(p id.ID, want ...string) {
	w.t.Helper()
	page, err := w.Topics(w.ctx, as(p), talk, 0)
	w.ok(err)
	var got []string
	for _, t := range page.Topics {
		got = append(got, fmt.Sprintf("%s%s%s %d %d %s", t.Name, t.About.Key, t.Day, t.Messages, t.Unread, short(t.Last)))
	}
	if !slices.Equal(got, want) {
		w.t.Fatalf("%s sees the topics %q, want %q", handles[p], got, want)
	}
}

func short(s *Short) string {
	if s == nil {
		return "nothing"
	}
	if s.Hidden {
		return "hidden" + s.Text + s.Author.Handle
	}
	return s.Author.Handle + ": " + s.Text
}

// lines returns messages as "kim: Hello".
func lines(list []Message) string {
	var out []string
	for _, m := range list {
		switch {
		case m.Removed:
			out = append(out, "removed"+m.Text+m.HTML+m.Author.Handle)
		case m.Hidden:
			out = append(out, "hidden"+m.Text+m.HTML+m.Author.Handle)
		default:
			out = append(out, m.Author.Handle+": "+m.Text)
		}
	}
	return strings.Join(out, ", ")
}

func (w *world) reads(p, topic id.ID, want string) Talk {
	w.t.Helper()
	l, err := w.Messages(w.ctx, as(p), topic, Range{})
	w.ok(err)
	if got := lines(l.Messages); got != want {
		w.t.Fatalf("%s reads %q, want %q", handles[p], got, want)
	}
	return l
}

func (w *world) unread(p id.ID, want int) {
	w.t.Helper()
	n, err := w.Unread(w.ctx, as(p), talk, other, 999)
	w.ok(err)
	if n[talk] != want || n[other] != 0 {
		w.t.Fatalf("%s has the unread messages %v, want %d", handles[p], n, want)
	}
}

func TestSend(t *testing.T) {
	each(t, func(w *world) {
		a := w.say(kim, "Rank", "Hello  \r\n$x$")
		if a.Text != "Hello  \n$x$" || a.Author.Handle != "kim" || a.Channel != talk || a.Version != 1 || !strings.Contains(a.HTML, "Hello") || a.At.IsZero() {
			t.Errorf("the message is %+v", a)
		}
		b := w.say(lan, "  rank ", "Me too")
		c := w.send(lan, Draft{Topic: a.Topic, Text: "And one more", Reply: a.ID})
		if a.Topic != b.Topic || c.Topic != b.Topic {
			t.Errorf("one name gives the topics %v, %v and %v", a.Topic, b.Topic, c.Topic)
		}
		if short(c.Reply) != "kim: Hello x" || c.Reply.ID != a.ID {
			t.Errorf("the answer is to %+v", c.Reply)
		}
		about := w.send(kim, Draft{About: exercise, Text: "Step 2?"})
		if again := w.send(lan, Draft{About: exercise, Text: "Yes"}); again.Topic != about.Topic {
			t.Error("an exercise has two topics")
		}
		day := w.send(kim, Draft{Text: "Good morning"})
		if again := w.send(lan, Draft{Text: "Good morning"}); again.Topic != day.Topic {
			t.Error("a day has two topics")
		}
		w.now = w.now.Add(24 * time.Hour)
		w.send(minh, Draft{Text: "A new day"})
		w.topics(minh, "2027-01-03 1 0 minh: A new day", "2027-01-02 2 2 lan: Good morning", "math/exr:rank 2 2 lan: Yes", "Rank 3 3 lan: And one more")
		if x, err := w.Topic(w.ctx, as(lan), about.Topic); err != nil || x.Card == nil || x.Card.Title != "The rank" {
			t.Errorf("the topic of the exercise is %+v, %v", x, err)
		}
		w.reads(kim, a.Topic, "kim: Hello  \n$x$, lan: Me too, lan: And one more")

		far, err := w.Send(w.ctx, as(kim), other, Draft{Name: "Rank", Text: "Elsewhere"})
		w.ok(err)
		if far.Topic == a.Topic {
			t.Error("two channels share a topic")
		}

		w.fails(errs.Invalid, kim, Draft{Text: " \n"})
		w.fails(errs.Invalid, kim, Draft{Text: strings.Repeat("ă", MaxText+1)})
		w.fails(errs.Invalid, kim, Draft{Text: "x", Name: strings.Repeat("ă", MaxName+1)})
		w.fails(errs.Invalid, kim, Draft{Text: "x", Name: "a\u202eb"})
		w.fails(errs.Invalid, kim, Draft{Text: "x", Name: "Rank", Topic: a.Topic})
		w.fails(errs.Invalid, kim, Draft{Text: "x", About: ref.Of(ref.User, lan)})
		w.fails(errs.Invalid, kim, Draft{Text: "x", About: ref.Ref{Kind: ref.Exercise, Key: "math/exr:none"}})
		w.fails(errs.Invalid, kim, Draft{Text: "x", Nonce: strings.Repeat("n", MaxNonce+1)})
		w.fails(errs.Invalid, kim, Draft{Text: "x", Nonce: "a\x00"})
		w.fails(errs.Invalid, kim, Draft{Text: "x", Topic: a.Topic, Reply: day.ID}) // from another topic
		w.fails(errs.NotFound, kim, Draft{Text: "x", Topic: far.Topic})
		w.fails(errs.NotFound, kim, Draft{Text: "x", Topic: 999})
		w.fails(errs.SignIn, 0, Draft{Text: "x"})
		w.stop = minh
		w.fails(errs.Denied, minh, Draft{Text: "x"})
		w.topics(kim, "2027-01-03 1 1 minh: A new day", "2027-01-02 2 1 lan: Good morning", "math/exr:rank 2 1 lan: Yes", "Rank 3 2 lan: And one more")
	})
}

// TestNonce sends one message again, as a client does after a lost answer.
func TestNonce(t *testing.T) {
	each(t, func(w *world) {
		d := Draft{Name: "Rank", Text: "Hello", Nonce: "one"}
		a := w.send(kim, d)
		if b := w.send(kim, d); b.ID != a.ID || b.Text != "Hello" {
			t.Errorf("the second message is %+v", b)
		}
		if b := w.send(lan, d); b.ID == a.ID {
			t.Error("two people share a nonce")
		}
		w.fails(errs.Conflict, kim, Draft{Name: "Rank", Text: "Other", Nonce: "one"})
		_, err := w.Send(w.ctx, as(kim), other, d)
		w.kind(errs.Conflict, err)

		var wg sync.WaitGroup
		got := make([]Message, 8)
		for i := range got {
			wg.Go(func() {
				var err error
				if got[i], err = w.Send(w.ctx, as(minh), talk, Draft{Text: "At once", Nonce: "two"}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		for _, m := range got {
			if m.ID != got[0].ID {
				t.Errorf("one message has the ids %v and %v", m.ID, got[0].ID)
			}
		}
	})
}

// TestLateID holds the writer of the database while a person sends a message. The message must get its id after the wait, or an open page can look past it.
func TestLateID(t *testing.T) {
	w := start(t, dbtest.SQLite(t, sets...))
	var before id.ID
	sent := make(chan Message, 1)
	w.ok(w.d.Write(w.ctx, func(*db.Tx) error {
		go func() {
			m, err := w.Send(w.ctx, as(kim), talk, Draft{Name: "Rank", Text: "late"})
			if err != nil {
				t.Error(err)
			}
			sent <- m
		}()
		time.Sleep(200 * time.Millisecond)
		before = w.opt.IDs.Next()
		return nil
	}))
	if m := <-sent; m.ID < before {
		t.Errorf("the id %v is older than %v", m.ID, before)
	}
}

// TestTogether lets people write in a new topic at the same moment.
func TestTogether(t *testing.T) {
	each(t, func(w *world) {
		var wg sync.WaitGroup
		for _, p := range []id.ID{kim, lan, minh} {
			wg.Go(func() {
				for i := range 5 {
					if _, err := w.Send(w.ctx, as(p), talk, Draft{Name: "Rank", Text: fmt.Sprint(i)}); err != nil {
						t.Error(err)
					}
				}
			})
		}
		wg.Wait()
		page, err := w.Topics(w.ctx, as(kim), talk, 0)
		w.ok(err)
		if len(page.Topics) != 1 || page.Topics[0].Messages != 15 || page.Topics[0].Unread != 10 {
			t.Fatalf("the topics are %+v", page.Topics)
		}
		l, err := w.All(w.ctx, as(kim), talk, Range{})
		w.ok(err)
		if len(l.Messages) != 15 || l.Messages[14].ID != page.Topics[0].Last.ID {
			t.Errorf("there are %d messages", len(l.Messages))
		}
	})
}

// TestRights checks each right, and a person who is not in the channel.
func TestRights(t *testing.T) {
	each(t, func(w *world) {
		old := w.say(kim, "Rank", "Before")
		gone := w.say(kim, "Old", "Long ago")
		first, err := w.Topics(w.ctx, as(kim), talk, 0)
		w.ok(err)
		if len(first.Topics) != 2 {
			t.Fatalf("the topics are %+v", first.Topics)
		}

		w.in(thu, Rights{Read: true, Write: true})
		w.topics(thu)
		_, err = w.Messages(w.ctx, as(thu), old.Topic, Range{})
		w.kind(errs.NotFound, err)
		_, err = w.Get(w.ctx, as(thu), old.ID)
		w.kind(errs.NotFound, err)
		w.fails(errs.NotFound, thu, Draft{Topic: gone.Topic, Text: "x"})
		w.fails(errs.Denied, thu, Draft{Name: "Mine", Text: "x"})
		w.fails(errs.Denied, thu, Draft{About: exercise, Text: "x"})
		w.send(thu, Draft{Text: "I am new"}) // the topic of the day is for everybody who writes

		w.send(kim, Draft{Topic: old.Topic, Text: "After", Reply: old.ID})
		l := w.reads(thu, old.Topic, "kim: After")
		if r := l.Messages[0].Reply; r == nil || !r.Hidden || r.Text != "" {
			t.Errorf("the answered message is %+v", r)
		}
		w.fails(errs.Invalid, thu, Draft{Topic: old.Topic, Text: "x", Reply: old.ID})
		if l, err := w.All(w.ctx, as(thu), talk, Range{}); err != nil || lines(l.Messages) != "thu: I am new, kim: After" {
			t.Errorf("everything is %q, %v", lines(l.Messages), err)
		}

		w.in(thu, Rights{Read: true, History: true})
		w.fails(errs.Denied, thu, Draft{Text: "x"})
		w.in(thu, Rights{History: true, Write: true, Start: true})
		w.fails(errs.NotFound, thu, Draft{Text: "x"})
		_, err = w.Topics(w.ctx, as(thu), talk, 0)
		w.kind(errs.NotFound, err)

		// A visitor of an open channel reads, and has no unread messages.
		w.places[[2]id.ID{talk, 0}] = Place{ID: talk, Name: "Talk", Audience: access.In(100), Rights: Rights{Read: true, History: true}}
		w.topics(0, "Rank 2 0 kim: After", "2027-01-02 1 0 thu: I am new", "Old 1 0 kim: Long ago")
		w.unread(0, 0)
		w.ok(w.Read(w.ctx, as(0), old.Topic, old.ID))
		w.ok(w.ReadAll(w.ctx, as(0), talk))
	})
}

// TestHidden checks what a person sees of somebody whom they blocked.
func TestHidden(t *testing.T) {
	each(t, func(w *world) {
		a := w.say(lan, "Rank", "Secret")
		b := w.send(minh, Draft{Topic: a.Topic, Text: "Yes", Reply: a.ID})
		w.hides[kim] = []id.ID{lan}
		l := w.reads(kim, a.Topic, "hidden, minh: Yes")
		if r := l.Messages[1].Reply; r == nil || !r.Hidden || r.Text != "" || r.Author.Handle != "" {
			t.Errorf("the answered message is %+v", r)
		}
		w.unread(kim, 1)
		w.say(lan, "Rank", "More")
		w.topics(kim, "Rank 3 1 hidden")
		refs := []ref.Ref{ref.Of(ref.Message, a.ID), ref.Of(ref.Message, b.ID)}
		cards, err := w.Resolve(w.ctx, as(kim), refs)
		w.ok(err)
		if _, ok := cards[refs[0]]; ok || cards[refs[1]].Title != "Yes" {
			t.Errorf("the cards are %v", cards)
		}
	})
}

func TestUnread(t *testing.T) {
	each(t, func(w *world) {
		w.unread(lan, 0)
		a := w.say(kim, "Rank", "1")
		b := w.say(kim, "Rank", "2")
		c := w.say(minh, "Trace", "3")
		w.unread(lan, 3)
		w.unread(kim, 1)
		first := func(p, topic, want id.ID) {
			t.Helper()
			if got, err := w.FirstUnread(w.ctx, as(p), topic); err != nil || got != want {
				t.Errorf("the first unread message is %v, %v, want %v", got, err, want)
			}
		}
		first(lan, a.Topic, a.ID)
		first(kim, a.Topic, 0)
		w.ok(w.Read(w.ctx, as(lan), a.Topic, a.ID))
		first(lan, a.Topic, b.ID)
		w.unread(lan, 2)
		w.topics(lan, "Trace 1 1 minh: 3", "Rank 2 1 kim: 2")
		w.ok(w.Read(w.ctx, as(lan), a.Topic, math.MaxInt64)) // not further than the newest one
		w.ok(w.Read(w.ctx, as(lan), a.Topic, a.ID))          // and not back
		first(lan, a.Topic, 0)
		w.unread(lan, 1)
		w.say(kim, "Rank", "4")
		w.unread(lan, 2)
		w.ok(w.ReadAll(w.ctx, as(lan), talk))
		w.unread(lan, 0)
		w.unread(minh, 3)
		w.kind(errs.NotFound, w.Read(w.ctx, as(thu), a.Topic, a.ID))
		w.kind(errs.NotFound, w.ReadAll(w.ctx, as(thu), talk))

		// What was there before a person came is not unread.
		w.in(thu, all)
		w.unread(thu, 0)
		w.say(kim, "Trace", "5")
		w.unread(thu, 1)
		first(thu, c.Topic, w.reads(thu, c.Topic, "minh: 3, kim: 5").Messages[1].ID)

		for range MaxUnread + 5 {
			w.say(kim, "Many", "x")
		}
		w.unread(thu, MaxUnread+1)
		page, err := w.Topics(w.ctx, as(thu), talk, 0)
		w.ok(err)
		if n := page.Topics[0].Unread; n != MaxUnread+1 {
			t.Errorf("the topic has %d unread messages", n)
		}
	})
}

// The page of a group shows the topics with the newest messages of all its channels that the person can see.
func TestLatest(t *testing.T) {
	each(t, func(w *world) {
		sees := func(p id.ID, n int, want ...string) {
			t.Helper()
			list, err := w.Latest(w.ctx, as(p), n, talk, other)
			w.ok(err)
			got := []string{}
			for _, x := range list {
				got = append(got, fmt.Sprintf("%s %d %s", x.Name, x.Unread, short(x.Last)))
			}
			if !slices.Equal(got, want) {
				t.Fatalf("%s sees %q, want %q", handles[p], got, want)
			}
		}
		sees(kim, 3)
		w.say(lan, "Rank", "one")
		_, err := w.Send(w.ctx, as(lan), other, Draft{Name: "Books", Text: "two"})
		w.ok(err)
		w.say(lan, "Trace", "three")
		sees(kim, 3, "Trace 1 lan: three", "Books 1 lan: two", "Rank 1 lan: one")
		w.say(lan, "Rank", "four")
		sees(kim, 2, "Rank 2 lan: four", "Trace 1 lan: three")

		// A closed channel is not in the list, and a person who reads from the day of joining does not see what was before.
		delete(w.places, [2]id.ID{talk, minh})
		sees(minh, 3, "Books 1 lan: two")
		p := w.places[[2]id.ID{talk, kim}]
		p.Rights.History, p.Since = false, w.opt.IDs.Next()
		w.places[[2]id.ID{talk, kim}] = p
		sees(kim, 3, "Books 1 lan: two")
		w.say(lan, "Trace", "five")
		sees(kim, 3, "Trace 1 lan: five", "Books 1 lan: two")
	})
}

// TestPages walks through a long topic in both directions.
func TestPages(t *testing.T) {
	each(t, func(w *world) {
		var ids []id.ID
		for i := range 2*pageSize + 10 {
			ids = append(ids, w.say(kim, "Rank", fmt.Sprint(i)).ID)
		}
		topic := w.say(kim, "Rank", "last").Topic
		ids = append(ids, 0)
		page := func(r Range, from, to int, older, newer bool) Talk {
			t.Helper()
			l, err := w.Messages(w.ctx, as(lan), topic, r)
			w.ok(err)
			n := len(l.Messages)
			if n != to-from || l.Messages[0].Text != fmt.Sprint(from) || l.Messages[n-1].Text != fmt.Sprint(to-1) && l.Messages[n-1].Text != "last" {
				t.Fatalf("%+v gives %d messages from %q to %q, want %d to %d", r, n, l.Messages[0].Text, l.Messages[n-1].Text, from, to-1)
			}
			if (l.Older == l.Messages[0].ID) != older || (l.Newer == l.Messages[n-1].ID) != newer || !older && l.Older != 0 || !newer && l.Newer != 0 {
				t.Fatalf("%+v has older %v and newer %v", r, l.Older, l.Newer)
			}
			return l
		}
		l := page(Range{}, 61, 111, true, false)
		l = page(Range{Before: l.Older}, 11, 61, true, true)
		page(Range{Before: l.Older}, 0, 11, false, true)
		l = page(Range{After: ids[10]}, 11, 61, true, true)
		page(Range{After: l.Newer}, 61, 111, true, false)
		page(Range{At: ids[50]}, 25, 75, true, true)
		page(Range{At: ids[3]}, 0, 28, false, true)
		page(Range{At: ids[109]}, 84, 111, true, false)
		if l, err := w.Messages(w.ctx, as(lan), topic, Range{After: math.MaxInt64}); err != nil || len(l.Messages) != 0 || l.Newer != 0 {
			t.Errorf("after the end there is %+v, %v", l, err)
		}

		for i := range topicSize {
			w.say(kim, fmt.Sprint("Topic ", i), "x")
		}
		p, err := w.Topics(w.ctx, as(lan), talk, 0)
		w.ok(err)
		if len(p.Topics) != topicSize || p.Next == 0 {
			t.Fatalf("the first page has %d topics", len(p.Topics))
		}
		if p, err = w.Topics(w.ctx, as(lan), talk, p.Next); err != nil || len(p.Topics) != 1 || p.Topics[0].Name != "Rank" || p.Next != 0 {
			t.Errorf("the last page is %+v, %v", p, err)
		}
	})
}

func (w *world) shift(to access.Audience) {
	w.t.Helper()
	w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Shift(tx, talk, to) }))
}

// count returns the number of rows in all tables of a space.
func (w *world) count(space id.ID) (n int) {
	w.t.Helper()
	w.ok(w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
		n, err = tx.One[int]("SELECT (SELECT COUNT(*) FROM chat_message WHERE space = ?) + (SELECT COUNT(*) FROM chat_topic WHERE space = ?) + (SELECT COUNT(*) FROM chat_read r JOIN chat_topic t ON t.id = r.topic WHERE t.space = ?)", space, space, space)
		return err
	}))
	return n
}

// TestShift closes a channel, and then deletes it.
func TestShift(t *testing.T) {
	each(t, func(w *world) {
		m := w.say(kim, "Rank", "Hello")
		w.ok(w.Read(w.ctx, as(lan), m.Topic, m.ID))
		_, err := w.Send(w.ctx, as(kim), other, Draft{Text: "Elsewhere"})
		w.ok(err)

		w.shift(access.In(talk))
		w.fails(errs.Conflict, kim, Draft{Text: "x"}) // the program still gives the old audience
		for _, p := range []id.ID{kim, lan} {
			x := w.places[[2]id.ID{talk, p}]
			x.Audience = access.In(talk)
			w.places[[2]id.ID{talk, p}] = x
		}
		w.say(lan, "Rank", "Closed")
		w.reads(kim, m.Topic, "kim: Hello, lan: Closed")

		w.shift(access.Audience{})
		w.fails(errs.Conflict, kim, Draft{Text: "x"})
		if n := w.count(talk); n != 4 {
			t.Errorf("there are %d rows before the event", n)
		}
		w.ok(w.bus.Drain(w.ctx))
		if n := w.count(talk); n != 0 {
			t.Errorf("%d rows are left", n)
		}
		if n := w.count(other); n != 2 {
			t.Errorf("the other channel has %d rows", n)
		}
	})
}

// TestEvent checks what other features hear about a message.
func TestEvent(t *testing.T) {
	each(t, func(w *world) {
		var got []event.Event
		w.bus.On("test", []string{"message.created"}, func(_ context.Context, e event.Event) error {
			got = append(got, e)
			return nil
		})
		w.hides[minh] = []id.ID{kim}
		a := w.say(lan, "Rank", "Hello")
		b := w.send(kim, Draft{About: exercise, Text: "@lan and @minh and @kim and @nobody, see #rank"})
		c := w.send(kim, Draft{Topic: a.Topic, Reply: a.ID, Text: "Yes"})
		w.ok(w.bus.Drain(w.ctx))
		if len(got) != 3 {
			t.Fatalf("there are %d events", len(got))
		}
		e := got[1]
		d, err := e.Decode[Details]()
		w.ok(err)
		if e.Object != ref.Of(ref.Message, b.ID) || e.Actor != kim || e.Author != kim || e.Audience != access.In(100) || !slices.Contains(e.About, exercise) || !slices.Contains(e.About, ref.Ref{Kind: ref.Tag, Key: "rank"}) {
			t.Errorf("the event is %+v", e)
		}
		if !slices.Equal(d.Mentions, []id.ID{lan}) || d.Space != talk || d.Topic != b.Topic || d.ReplyAuthor != 0 {
			t.Errorf("the details are %+v", d)
		}
		if d, err = got[2].Decode[Details](); err != nil || d.Reply != a.ID || d.ReplyAuthor != lan || got[2].Object != ref.Of(ref.Message, c.ID) {
			t.Errorf("the details of the answer are %+v, %v", d, err)
		}
	})
}

func TestResolve(t *testing.T) {
	each(t, func(w *world) {
		long := w.say(kim, "Rank", strings.Repeat("word ", 40))
		about := w.send(kim, Draft{About: exercise, Text: "**Bold**"})
		day := w.send(kim, Draft{Text: "Hi"})
		var refs []ref.Ref
		for _, m := range []Message{long, about, day} {
			refs = append(refs, ref.Of(ref.Topic, m.Topic), ref.Of(ref.Message, m.ID))
		}
		refs = append(refs, ref.Of(ref.Message, 999))
		cards, err := w.Resolve(w.ctx, as(lan), refs)
		w.ok(err)
		want := []string{"Rank", strings.TrimSpace(strings.Repeat("word ", 16)) + "…", "The rank", "Bold", "Talk, 2027-01-02", "Hi"}
		for i, title := range want {
			if c := cards[refs[i]]; c.Title != title || c.URL == "" || c.Author != kim {
				t.Errorf("the card of %v is %+v, want the title %q", refs[i], c, title)
			}
		}
		if len(cards) != len(want) {
			t.Errorf("there are %d cards", len(cards))
		}
		if cards, err = w.Resolve(w.ctx, as(thu), refs); err != nil || len(cards) != 0 {
			t.Errorf("a stranger sees %v, %v", cards, err)
		}
		w.in(thu, Rights{Read: true})
		if cards, err = w.Resolve(w.ctx, as(thu), refs); err != nil || len(cards) != 0 {
			t.Errorf("a new person without the history sees %v, %v", cards, err)
		}

		// A topic whose messages all moved has the card of the new one, also when somebody asks for both.
		w.may(minh, staff)
		w.move(minh, long, Move{Topic: about.Topic, What: Whole})
		old, now := ref.Of(ref.Topic, long.Topic), ref.Of(ref.Topic, about.Topic)
		for _, refs := range [][]ref.Ref{{old}, {old, now}} {
			cards, err := w.Resolve(w.ctx, as(lan), refs)
			w.ok(err)
			if c := cards[old]; len(cards) != len(refs) || c.Ref != old || c.Title != "The rank" || c.URL != TopicURL(about.Topic) {
				t.Errorf("the cards of %v are %+v", refs, cards)
			}
		}
	})
}

// TestErase deletes an account. Only the place of an answered message stays.
func TestErase(t *testing.T) {
	each(t, func(w *world) {
		a := w.say(kim, "Rank", "Question")
		w.send(lan, Draft{Topic: a.Topic, Text: "Answer", Reply: a.ID})
		w.say(kim, "Rank", "Thanks")
		own := w.say(kim, "Mine", "Note")
		w.send(kim, Draft{Topic: own.Topic, Text: "To me", Reply: own.ID})
		w.say(lan, "Trace", "Hello")
		w.ok(w.ReadAll(w.ctx, as(kim), talk))

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, kim, z.Folder("chat")))
		w.ok(z.Close("Test"))
		text := unzip(t, buf.Bytes(), "chat/messages.json")
		for _, s := range []string{"Question", "Thanks", "Note", "To me", "Rank"} {
			if !strings.Contains(text, s) {
				t.Errorf("%q is not in the export", s)
			}
		}
		if strings.Contains(text, "Answer") {
			t.Error("the export has the text of another person")
		}

		w.gone[kim] = true
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		w.reads(lan, a.Topic, "removed, lan: Answer")
		w.topics(lan, "Trace 1 0 lan: Hello", "Rank 1 0 lan: Answer")
		_, err := w.Get(w.ctx, as(lan), a.ID)
		w.kind(errs.NotFound, err)
		if m := w.say(lan, "Mine", "Again"); m.Topic == own.Topic {
			t.Error("a topic with no message of others is still there")
		}
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM chat_message WHERE author = ?) + (SELECT COUNT(*) FROM chat_topic WHERE author = ?) + (SELECT COUNT(*) FROM chat_read WHERE person = ?)", kim, kim, kim)
			if n != 0 {
				t.Errorf("%d rows of the person are left", n)
			}
			return err
		}))
	})
}

func unzip(t *testing.T, b []byte, name string) string {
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
	out, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestSignals checks what the open pages hear.
func TestSignals(t *testing.T) {
	w := start(t, dbtest.SQLite(t, sets...))
	ready, got := make(chan bool), make(chan string, 10)
	go func() {
		_ = w.d.Hear(t.Context(), "live", func() { close(ready) }, func(text string) { got <- text })
	}()
	<-ready
	hears := func(want ...string) {
		t.Helper()
		for _, s := range want {
			select {
			case text := <-got:
				if !strings.Contains(text, s) {
					t.Errorf("the signal is %s, want %s in it", text, s)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("there is no signal with %s", s)
			}
		}
	}
	m := w.say(kim, "Rank", "Hello")
	hears(fmt.Sprintf(`{"channel":"%v","topic":"%v","message":"%v"}`, talk, m.Topic, m.ID))
	w.ok(w.Read(w.ctx, as(lan), m.Topic, m.ID))
	hears(ReadKind)
	w.ok(w.Read(w.ctx, as(lan), m.Topic, m.ID)) // nothing new, so no signal
	w.ok(w.ReadAll(w.ctx, as(lan), talk))
	w.say(kim, "Rank", "Again")
	hears(fmt.Sprintf(`"kind":%q`, SignalKind))
	if _, err := w.Edit(w.ctx, as(kim), m.ID, Edit{Text: "Hello all", Version: 1}); err != nil {
		t.Error(err)
	}
	hears(fmt.Sprintf(`"kind":%q`, ChangeKind))
	if _, err := w.Settle(w.ctx, as(kim), m.Topic, true); err != nil {
		t.Error(err)
	}
	hears(fmt.Sprintf(`{"channel":"%v","topic":"%v"}`, talk, m.Topic))

	// The empty place of a message goes away with its last answer, and the open pages hear of both.
	answer := w.send(lan, Draft{Topic: m.Topic, Text: "Hi", Reply: m.ID})
	w.ok(w.Delete(w.ctx, as(kim), m.ID))
	w.ok(w.Delete(w.ctx, as(lan), answer.ID))
	hears(SignalKind, fmt.Sprintf(`"message":"%v"`, m.ID), fmt.Sprintf(`"message":"%v"`, m.ID), fmt.Sprintf(`"message":"%v"`, answer.ID))
	select {
	case text := <-got:
		t.Errorf("there is one more signal: %s", text)
	default:
	}
}

// TestRead checks what the program hears when somebody reads.
func TestRead(t *testing.T) {
	each(t, func(w *world) {
		var got []Mark
		var fail error
		w.opt.Read = func(_ *db.Tx, p id.ID, marks []Mark) error {
			if p != lan {
				t.Errorf("%v reads", p)
			}
			got = append(got, marks...)
			return fail
		}
		a := w.say(kim, "Rank", "One")
		b := w.say(kim, "Rank", "Two")
		c := w.say(kim, "Trace", "Three")
		hears := func(want ...Mark) {
			t.Helper()
			slices.SortFunc(got, func(a, b Mark) int { return cmp.Compare(a.Message, b.Message) })
			if !slices.Equal(got, want) {
				t.Errorf("the program hears %v, want %v", got, want)
			}
			got = nil
		}
		has := func(m Message, want bool) {
			t.Helper()
			if yes, err := w.HasRead(w.ctx, lan, m.Topic, m.ID); err != nil || yes != want {
				t.Errorf("read is %v, %v, want %v", yes, err, want)
			}
		}
		got = nil // Kim read their own messages
		has(a, false)
		w.ok(w.Read(w.ctx, as(lan), a.Topic, a.ID))
		hears(Mark{talk, a.Topic, a.ID})
		has(a, true)
		has(b, false)
		w.ok(w.Read(w.ctx, as(lan), a.Topic, a.ID))
		hears()

		fail = errors.New("no")
		if err := w.ReadAll(w.ctx, as(lan), talk); !errors.Is(err, fail) {
			t.Errorf("the error is %v", err)
		}
		has(b, false)
		got, fail = nil, nil
		w.ok(w.ReadAll(w.ctx, as(lan), talk))
		hears(Mark{talk, b.Topic, b.ID}, Mark{talk, c.Topic, c.ID})
		has(c, true)
		w.ok(w.ReadAll(w.ctx, as(lan), talk))
		hears()
	})
}

// TestEraseTopics looks at the names of topics, which are texts of the person who started them.
func TestEraseTopics(t *testing.T) {
	each(t, func(w *world) {
		w.may(kim, staff)
		alone := w.say(kim, "Alone", "Hello")
		w.ok(w.ReadAll(w.ctx, as(lan), talk))
		answered := w.say(kim, "Answered", "Hello")
		other := w.send(lan, Draft{Topic: answered.Topic, Text: "Hi", Reply: answered.ID})
		shared := w.say(kim, "Shared", "Hello")
		w.send(lan, Draft{Topic: shared.Topic, Text: "Hi"})
		moved := w.say(kim, "Moved", "Hello")
		w.send(lan, Draft{Topic: moved.Topic, Text: "Hi"})
		w.move(kim, moved, Move{Topic: shared.Topic, What: Later})
		w.ok(w.Delete(w.ctx, as(lan), other.ID))

		w.gone[kim] = true
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		w.reads(lan, moved.Topic, "lan: Hi, lan: Hi")
		for _, m := range []Message{alone, answered} {
			_, err := w.Topic(w.ctx, as(lan), m.Topic)
			w.kind(errs.NotFound, err)
		}
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			names, err := tx.All[string]("SELECT name || ' ' || mark FROM chat_topic WHERE name <> '' UNION ALL SELECT 'read' FROM chat_read WHERE topic NOT IN (SELECT id FROM chat_topic)")
			if len(names) != 1 || names[0] != "Shared name:shared" {
				t.Errorf("%q is left", names)
			}
			return err
		}))
	})
}
