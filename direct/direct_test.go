package direct

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
	thu
	crowd // the first of many people
)

var handles = []string{"", "kim", "lan", "minh", "thu", "crowd"}

type world struct {
	*Service
	t       *testing.T
	ctx     context.Context
	d       *db.DB
	now     time.Time
	blocks  [][2]id.ID
	mutes   [][2]id.ID
	follows [][2]id.ID
	group   []id.ID // the people who are in one group
	stop    id.ID   // who may not write
	texts   map[id.ID]Text
	gone    []id.ID
	answers []id.ID // the people who accepted or refused a request
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if i > 0 && i < 1000 {
			out[i] = access.Person{ID: i, Handle: handles[min(i, crowd)]}
		}
	}
	return out, nil
}

func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }

func (w *world) Hidden(_ context.Context, p id.ID) (out []id.ID, err error) {
	for _, b := range w.blocks {
		if b[0] == p {
			out = append(out, b[1])
		} else if b[1] == p {
			out = append(out, b[0])
		}
	}
	for _, m := range w.mutes {
		if m[0] == p {
			out = append(out, m[1])
		}
	}
	return out, nil
}

func (w *world) Blocks(_ context.Context, a, b id.ID) (bool, error) {
	return slices.Contains(w.blocks, [2]id.ID{a, b}) || slices.Contains(w.blocks, [2]id.ID{b, a}), nil
}

var sets = []db.Set{{Feature: "direct", FS: (*Service)(nil).Migrations()}}

func start(t *testing.T, d *db.DB) *world {
	w := &world{t: t, d: d, ctx: t.Context(), now: time.Now(), texts: map[id.ID]Text{}}
	ids, err := id.NewSource(1, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(d, Options{
		People: w,
		Follows: func(_ context.Context, p id.ID) (out []id.ID, err error) {
			for _, f := range w.follows {
				if f[0] == p {
					out = append(out, f[1])
				}
			}
			return out, nil
		},
		Together: func(_ context.Context, a, b id.ID) (bool, error) {
			return slices.Contains(w.group, a) && slices.Contains(w.group, b), nil
		},
		Texts: func(_ context.Context, _ access.Viewer, n int, list []id.ID) (map[id.ID]Text, error) {
			out := map[id.ID]Text{}
			for _, x := range list {
				if t, ok := w.texts[x]; ok {
					t.Text = t.Text[:min(n, len(t.Text))]
					out[x] = t
				}
			}
			return out, nil
		},
		Answered: func(_ *db.Tx, person, _ id.ID) error {
			w.answers = append(w.answers, person)
			return nil
		},
		Gone: func(_ *db.Tx, space id.ID) error {
			w.gone = append(w.gone, space)
			return nil
		},
		MayWrite: func(_ context.Context, v access.Viewer) error {
			if v.User == w.stop {
				return errs.New(errs.Denied, "you are stopped")
			}
			return nil
		},
		IDs: ids,
		Now: func() time.Time { return w.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.opt.Pace.PerMinute, s.opt.Pace.Burst = 1e6, 1e6
	w.Service = s
	return w
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) { fn(start(t, d)) }, sets...)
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

// opens starts a conversation.
func (w *world) opens(p id.ID, others ...id.ID) id.ID {
	w.t.Helper()
	c, err := w.Start(w.ctx, as(p), others)
	w.ok(err)
	return c.ID
}

// says writes a message and returns its id.
func (w *world) says(p, space id.ID, text string) id.ID {
	w.t.Helper()
	m := w.opt.IDs.Next()
	w.ok(w.sent(p, space, m))
	w.texts[m] = Text{Author: access.Person{ID: p, Handle: handles[min(p, crowd)]}, Text: text}
	return m
}

func (w *world) sent(p, space, message id.ID) error {
	return w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Sent(tx, space, p, message) })
}

func (w *world) change(fn func(tx *db.Tx) error) {
	w.t.Helper()
	w.ok(w.d.Write(w.ctx, fn))
}

// line is a conversation in short: the others (a ? for one who did not accept), the newest text, and its marks.
func line(c Conversation) string {
	var names []string
	for _, p := range c.People {
		name := p.Handle
		if p.Gone {
			name = "gone"
		}
		if !p.In {
			name += "?"
		}
		names = append(names, name)
	}
	out := strings.Join(names, "+")
	if c.Last != nil {
		out += " " + c.Last.Author.Handle + ": " + c.Last.Text
	}
	for _, x := range []struct {
		is   bool
		word string
	}{{c.New, "new"}, {c.Waiting, "waiting"}, {!c.Write && !c.Waiting && !c.Request, "closed"}} {
		if x.is {
			out += " (" + x.word + ")"
		}
	}
	return out
}

func (w *world) lists(p id.ID, want string) {
	w.t.Helper()
	page, err := w.List(w.ctx, as(p), 0)
	w.ok(err)
	w.same(p, page, want)
}

func (w *world) asks(p id.ID, want string) {
	w.t.Helper()
	page, err := w.Requests(w.ctx, as(p), 0)
	w.ok(err)
	w.same(p, page, want)
}

func (w *world) same(p id.ID, page Page, want string) {
	w.t.Helper()
	var got []string
	for _, c := range page.Conversations {
		got = append(got, line(c))
	}
	if g := strings.Join(got, ", "); g != want {
		w.t.Errorf("%s sees %q, want %q", handles[p], g, want)
	}
}

func (w *world) counts(p id.ID, news, requests int) {
	w.t.Helper()
	c, err := w.Count(w.ctx, as(p))
	w.ok(err)
	if c != (Counts{news, requests}) {
		w.t.Errorf("%s has the counts %+v, want %d and %d", handles[p], c, news, requests)
	}
}

// rows is the number of rows in all tables.
func (w *world) rows(want int) {
	w.t.Helper()
	w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM direct_space) + (SELECT COUNT(*) FROM direct_member) + (SELECT COUNT(*) FROM direct_rule)")
		if n != want {
			w.t.Errorf("the tables have %d rows, want %d", n, want)
		}
		return err
	}))
}

// TestRequest writes to a stranger, who first refuses nothing and then answers.
func TestRequest(t *testing.T) {
	each(t, func(w *world) {
		c := w.opens(kim, lan)
		w.lists(kim, "")
		w.asks(lan, "")
		w.counts(lan, 0, 0)
		if again := w.opens(kim, lan, kim, lan); again != c {
			t.Error("the same people have two conversations")
		}
		w.says(kim, c, "Hello")
		w.lists(kim, "lan? kim: Hello (waiting)")
		w.lists(lan, "")
		w.asks(lan, "kim kim: Hello")
		w.counts(lan, 0, 1)
		w.counts(kim, 0, 0)
		w.kind(errs.Denied, w.sent(kim, c, w.opt.IDs.Next()))
		w.kind(errs.NotFound, w.sent(lan, c, w.opt.IDs.Next()))
		w.kind(errs.NotFound, w.sent(minh, c, w.opt.IDs.Next()))
		_, err := w.Get(w.ctx, as(minh), c)
		w.kind(errs.NotFound, err)

		// The message goes away, so Kim can write another one.
		w.change(func(tx *db.Tx) error { return w.Deleted(tx, c, 0) })
		w.asks(lan, "")
		w.lists(kim, "")
		m := w.says(kim, c, "Hello again")
		w.asks(lan, "kim kim: Hello again")
		if got, err := w.Find(w.ctx, as(lan), []id.ID{kim}); err != nil || got.ID != c || !got.Request {
			t.Errorf("Lan finds %+v, %v", got, err)
		}

		w.ok(w.Accept(w.ctx, as(lan), c))
		w.ok(w.Accept(w.ctx, as(lan), c))
		w.kind(errs.Conflict, w.Refuse(w.ctx, as(lan), c))
		w.asks(lan, "")
		w.lists(lan, "kim kim: Hello again (new)")
		w.lists(kim, "lan kim: Hello again")
		w.counts(lan, 1, 0)
		w.change(func(tx *db.Tx) error { return w.Read(tx, lan, c, m) })
		w.counts(lan, 0, 0)
		w.says(lan, c, "Hi")
		w.says(kim, c, "How are you?")
		w.counts(lan, 1, 0)
		w.counts(kim, 0, 0)
	})
}

// TestAsks asks if a message is a request. The program needs it for a report to the moderators.
func TestAsks(t *testing.T) {
	each(t, func(w *world) {
		space := w.opens(kim, lan)
		m := w.says(kim, space, "Hello")
		if c, err := w.Get(w.ctx, as(lan), space); err != nil || c.Message() != m {
			t.Errorf("the newest message is %v, %v, want %v", c.Message(), err, m)
		}
		asks := func(p, message id.ID, want bool) {
			t.Helper()
			if got, err := w.Asks(w.ctx, as(p), message); err != nil || got != want {
				t.Errorf("a request for %d is %t, %v, want %t", p, got, err, want)
			}
		}
		asks(lan, m, true)
		asks(lan, 0, false)
		asks(0, m, false)
		asks(kim, m, false)
		asks(minh, m, false)
		w.ok(w.Accept(w.ctx, as(lan), space))
		asks(lan, m, false)
	})
}

// TestRefuse checks that a refusal is silent, and that it stays.
func TestRefuse(t *testing.T) {
	each(t, func(w *world) {
		c := w.opens(kim, lan)
		w.says(kim, c, "Buy this")
		w.ok(w.Refuse(w.ctx, as(lan), c))
		w.asks(lan, "")
		w.counts(lan, 0, 0)
		w.lists(kim, "lan? kim: Buy this (waiting)")
		w.kind(errs.Denied, w.sent(kim, c, w.opt.IDs.Next()))
		w.kind(errs.NotFound, w.Accept(w.ctx, as(lan), c))
		_, err := w.Find(w.ctx, as(lan), []id.ID{kim})
		w.kind(errs.NotFound, err)

		// Kim deletes the conversation and tries it with a new one, alone and with Minh.
		w.ok(w.Leave(w.ctx, as(kim), c))
		if len(w.gone) != 1 || w.gone[0] != c {
			t.Errorf("the conversations %v are gone", w.gone)
		}
		c = w.opens(kim, lan)
		w.says(kim, c, "Buy this now")
		w.says(kim, w.opens(kim, lan, minh), "Buy this together")
		w.asks(lan, "")
		w.asks(minh, "kim+lan? kim: Buy this together")

		// Lan can still write to Kim, and this accepts the conversation.
		if got := w.opens(lan, kim); got != c {
			t.Error("Lan got another conversation")
		}
		w.lists(lan, "kim kim: Buy this now (new)")
		w.says(kim, c, "You are back")
	})
}

// TestRule checks who can write without a request.
func TestRule(t *testing.T) {
	each(t, func(w *world) {
		is := func(want Who) {
			t.Helper()
			if got, err := w.Rule(w.ctx, as(lan)); err != nil || got != want {
				t.Errorf("the rule is %v, %v, want %v", got, err, want)
			}
		}
		// talks reports whether a message of a person comes without a request.
		talks := func(p id.ID, want bool) {
			t.Helper()
			c, err := w.Get(w.ctx, as(p), w.opens(p, lan))
			w.ok(err)
			if c.People[0].In != want {
				t.Errorf("%s is in: %t", handles[p], c.People[0].In)
			}
		}
		is(Followed)
		w.follows = [][2]id.ID{{lan, kim}, {minh, lan}}
		w.group = []id.ID{lan, minh}
		talks(kim, true)
		talks(minh, false)
		w.ok(w.SetRule(w.ctx, as(lan), Together))
		is(Together)
		talks(minh, true) // nobody wrote until now, so the new rule counts
		talks(thu, false)
		w.ok(w.SetRule(w.ctx, as(lan), Anybody))
		is(Anybody)
		talks(thu, true)
		w.kind(errs.Invalid, w.SetRule(w.ctx, as(lan), "nobody"))
		w.opt.Together = nil
		w.kind(errs.Invalid, w.SetRule(w.ctx, as(lan), Together))
		w.kind(errs.SignIn, w.SetRule(w.ctx, access.Viewer{}, Anybody))
	})
}

// TestStart tries the people with whom nobody can start a conversation.
func TestStart(t *testing.T) {
	each(t, func(w *world) {
		fails := func(kind errs.Kind, v access.Viewer, people ...id.ID) {
			t.Helper()
			_, err := w.Start(w.ctx, v, people)
			w.kind(kind, err)
		}
		fails(errs.SignIn, access.Viewer{}, lan)
		fails(errs.Invalid, as(kim))
		fails(errs.Invalid, as(kim), kim)
		fails(errs.NotFound, as(kim), 5000)
		var many []id.ID
		for i := range id.ID(MaxPeople) {
			many = append(many, crowd+i)
		}
		fails(errs.Invalid, as(kim), many...)
		w.blocks = [][2]id.ID{{lan, kim}}
		fails(errs.Denied, as(kim), lan)
		fails(errs.Denied, as(lan), kim, minh)
		w.stop = minh
		fails(errs.Denied, as(minh), thu)

		// 20 people in a day get a request.
		w.opens(kim, many[:9]...)
		for i := range id.ID(11) {
			w.opens(kim, 100+i)
		}
		fails(errs.TooMany, as(kim), 200)
		w.follows = [][2]id.ID{{200, kim}}
		w.opens(kim, 200)
		w.now = w.now.Add(25 * time.Hour)
		w.opens(kim, 201)
	})
}

// TestBlock has two people who talk, and then one blocks the other.
func TestBlock(t *testing.T) {
	each(t, func(w *world) {
		w.follows = [][2]id.ID{{kim, lan}, {lan, kim}, {minh, kim}}
		c := w.opens(kim, lan)
		w.says(lan, c, "Hello")
		w.blocks = [][2]id.ID{{kim, lan}}
		for _, p := range []id.ID{kim, lan} {
			w.lists(p, "")
			w.counts(p, 0, 0)
			got, err := w.Get(w.ctx, as(p), c)
			w.ok(err)
			if got.Write || got.Waiting {
				t.Errorf("%s can write", handles[p])
			}
		}
		w.blocks = nil
		w.lists(kim, "lan lan: Hello (new)")

		// A request of somebody whom Lan muted is not there, also when more people are in it.
		w.says(minh, w.opens(minh, lan, kim), "All of you")
		w.asks(lan, "kim?+minh minh: All of you")
		w.mutes = [][2]id.ID{{lan, minh}}
		w.asks(lan, "")
		w.counts(lan, 0, 0)
	})
}

// TestLeave deletes a conversation for one of two people, and leaves one of more people.
func TestLeave(t *testing.T) {
	each(t, func(w *world) {
		for _, a := range []id.ID{kim, lan, minh} {
			w.ok(w.SetRule(w.ctx, as(a), Anybody))
		}
		c := w.opens(kim, lan)
		w.says(kim, c, "One")
		w.ok(w.Leave(w.ctx, as(kim), c))
		w.lists(kim, "")
		w.lists(lan, "kim kim: One (new)")
		m := w.says(lan, c, "Two")
		w.lists(kim, "lan lan: Two (new)")
		if got, err := w.Get(w.ctx, as(kim), c); err != nil || got.Since >= m || got.Empty() {
			t.Errorf("Kim sees the messages after %v, %v", got.Since, err)
		}
		w.ok(w.Leave(w.ctx, as(kim), c))
		if len(w.gone) > 0 {
			t.Error("the conversation is gone, but Lan still has it")
		}
		w.ok(w.Leave(w.ctx, as(lan), c))
		if len(w.gone) != 1 {
			t.Error("the messages that nobody can see are still there")
		}
		w.rows(3)

		c = w.opens(kim, lan, minh)
		w.says(kim, c, "All")
		w.ok(w.Leave(w.ctx, as(kim), c))
		w.lists(kim, "")
		w.lists(lan, "minh kim: All (new)")
		_, err := w.Get(w.ctx, as(kim), c)
		w.kind(errs.NotFound, err)
		if w.opens(kim, lan, minh) == c {
			t.Error("Kim came back into the conversation")
		}
		w.ok(w.Leave(w.ctx, as(minh), c))
		w.lists(lan, " kim: All (new) (closed)")
		w.kind(errs.Denied, w.sent(lan, c, w.opt.IDs.Next()))
		w.ok(w.Leave(w.ctx, as(lan), c))
		if len(w.gone) != 2 {
			t.Error("the empty conversation is still there")
		}
	})
}

// TestErase exports and erases a person.
func TestErase(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.SetRule(w.ctx, as(lan), Anybody))
		w.says(kim, w.opens(kim, lan), "One")
		w.says(kim, w.opens(kim, lan, minh), "Two")
		w.opens(kim, minh)

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, lan, z.Folder("direct")))
		w.ok(z.Close("Test"))
		r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		w.ok(err)
		var text string
		for _, f := range r.File {
			if strings.HasSuffix(f.Name, "conversations.json") {
				in, err := f.Open()
				w.ok(err)
				all, err := io.ReadAll(in)
				w.ok(err)
				text = strings.Join(strings.Fields(string(all)), "")
			}
		}
		for _, want := range []string{`"who":"anybody"`, `"people":["kim"]`, `"people":["kim","minh"]`, `"state":"in"`} {
			if !strings.Contains(text, want) {
				t.Errorf("the export has no %s: %s", want, text)
			}
		}

		w.change(func(tx *db.Tx) error { return w.Erase(tx, kim) })
		w.lists(lan, "minh? kim: Two (new) (waiting),  kim: One (new) (closed)")
		w.asks(minh, "lan kim: Two")
		w.change(func(tx *db.Tx) error { return w.Erase(tx, lan) })
		w.change(func(tx *db.Tx) error { return w.Erase(tx, minh) })
		w.rows(0)
		if len(w.gone) != 3 {
			t.Errorf("%d conversations are gone, want 3", len(w.gone))
		}
	})
}

// TestPages reads a long list in parts.
func TestPages(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.SetRule(w.ctx, as(lan), Anybody))
		for i := range id.ID(pageSize + 2) {
			w.says(crowd+i, w.opens(crowd+i, lan), fmt.Sprint(int(i)))
		}
		p, err := w.List(w.ctx, as(lan), 0)
		w.ok(err)
		if len(p.Conversations) != pageSize || p.Next == 0 || p.Conversations[0].Last.Text != fmt.Sprint(pageSize+1) {
			t.Fatalf("the page has %d conversations", len(p.Conversations))
		}
		p, err = w.List(w.ctx, as(lan), p.Next)
		w.ok(err)
		if len(p.Conversations) != 2 || p.Next != 0 || p.Conversations[1].Last.Text != "0" {
			t.Errorf("the last page has %d conversations", len(p.Conversations))
		}
	})
}

// TestSignals checks who hears of a change, and that a refusal says nothing to the sender.
func TestSignals(t *testing.T) {
	w := start(t, dbtest.SQLite(t, sets...))
	ready, got := make(chan bool), make(chan string, 20)
	go func() {
		_ = w.d.Hear(t.Context(), "live", func() { close(ready) }, func(text string) { got <- text })
	}()
	<-ready
	hears := func(people ...id.ID) {
		t.Helper()
		for _, p := range people {
			select {
			case text := <-got:
				if !strings.Contains(text, fmt.Sprintf(`"person":"%v"`, p)) || !strings.Contains(text, `"kind":"direct"`) {
					t.Errorf("the signal is %s, want one for %s", text, handles[p])
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s hears nothing", handles[p])
			}
		}
	}
	c := w.opens(kim, lan)
	m := w.says(kim, c, "Hello")
	hears(kim, lan)
	w.ok(w.Accept(w.ctx, as(lan), c))
	hears(kim, lan)
	w.change(func(tx *db.Tx) error { return w.Read(tx, lan, c, m) })
	w.change(func(tx *db.Tx) error { return w.Read(tx, lan, c, m) })
	w.change(func(tx *db.Tx) error { return w.Read(tx, minh, 77, m) })
	hears(lan)
	w.ok(w.Leave(w.ctx, as(kim), c))
	hears(kim)
	c = w.opens(kim, minh)
	w.says(kim, c, "Hello")
	hears(kim, minh)
	w.ok(w.Refuse(w.ctx, as(minh), c))
	hears(minh)
	select {
	case text := <-got:
		t.Errorf("one more signal: %s", text)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestCards checks who gets the name of a conversation.
func TestCards(t *testing.T) {
	each(t, func(w *world) {
		c := w.opens(kim, lan, minh)
		x := ref.Of(ref.Conversation, c)
		has := func(p id.ID, want string) {
			t.Helper()
			cards, err := w.Resolve(w.ctx, as(p), []ref.Ref{x, ref.Of(ref.Conversation, id.ID(77))})
			w.ok(err)
			if got := cards[x]; got.Title != want || want != "" && got.URL != URL(c) || want == "" && len(cards) > 0 {
				t.Errorf("the card for %d is %+v, want %q", p, got, want)
			}
		}
		has(kim, "lan, minh")
		has(lan, "kim, minh")
		has(thu, "")
		has(0, "")
		w.says(kim, c, "Hello")
		w.ok(w.Refuse(w.ctx, as(lan), c))
		has(lan, "")
		w.ok(w.Accept(w.ctx, as(minh), c))
		w.ok(w.Accept(w.ctx, as(minh), c))
		if !slices.Equal(w.answers, []id.ID{lan, minh}) {
			t.Errorf("the answers are of %v", w.answers)
		}
	})
}

// Two people who write to each other at the same moment get one conversation, and only one of several first messages goes through.
func TestSameMoment(t *testing.T) {
	each(t, func(w *world) {
		w.follows = [][2]id.ID{{kim, lan}, {lan, kim}}
		var wg sync.WaitGroup
		spaces, wrong := make([]id.ID, 8), make([]error, 8)
		for i := range spaces {
			wg.Go(func() {
				me, other := kim, lan
				if i%2 == 1 {
					me, other = lan, kim
				}
				c, err := w.Start(w.ctx, as(me), []id.ID{other})
				spaces[i], wrong[i] = c.ID, err
			})
		}
		wg.Wait()
		w.ok(errors.Join(wrong...))
		if len(slices.Compact(spaces)) != 1 {
			t.Errorf("the conversations are %v, want one", spaces)
		}

		space := w.opens(minh, thu) // a request
		for i := range wrong {
			m := w.opt.IDs.Next()
			wg.Go(func() { wrong[i] = w.sent(minh, space, m) })
		}
		wg.Wait()
		sent := 0
		for _, err := range wrong {
			if err == nil {
				sent++
			} else {
				w.kind(errs.Denied, err)
			}
		}
		if sent != 1 {
			t.Errorf("%d first messages went through, want 1", sent)
		}
	})
}
