package moderate

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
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

// Kim and Lan are members. Minh and Thu are moderators.
const (
	kim id.ID = 1 + iota
	lan
	minh
	thu
)

type thing struct {
	author id.ID
	text   string
	hidden bool
}

// town has the people and the things of the tests.
type town struct {
	crew   []id.ID
	shut   map[id.ID]string
	face   map[id.ID]string // the pictures of people
	things map[ref.Ref]*thing
}

func (c *town) Anybody(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, p := range ids {
		out[p] = access.Person{ID: p, Handle: "p" + p.String(), Picture: c.face[p]}
	}
	return out, nil
}

func (c *town) Staff(context.Context) ([]id.ID, error) { return c.crew, nil }

func (c *town) Shut(_ *db.Tx, person id.ID, reason string) error {
	c.shut[person] = reason
	return nil
}

func (c *town) NoPicture(_ *db.Tx, person id.ID) error {
	delete(c.face, person)
	return nil
}

func (c *town) Copy(_ context.Context, object ref.Ref) (ref.Card, string, error) {
	x := c.things[object]
	if x == nil {
		return ref.Card{}, "", errGone
	}
	return ref.Card{Ref: object, Title: "Title of " + x.text, Author: x.author}, x.text, nil
}

func (c *town) Hide(_ *db.Tx, object ref.Ref, hide bool) error {
	if c.things[object] == nil {
		return errGone
	}
	c.things[object].hidden = hide
	return nil
}

func (c *town) Remove(_ *db.Tx, object ref.Ref) error {
	delete(c.things, object)
	return nil
}

// persons is the feature of the things that are persons. It has no Hide and no Remove.
type persons struct{}

func (persons) Copy(_ context.Context, object ref.Ref) (ref.Card, string, error) {
	person, _ := object.ID()
	return ref.Card{Ref: object, Title: "@p" + object.Key, Author: person}, "a bio", nil
}

type world struct {
	*Service
	*town
	t   *testing.T
	ctx context.Context
	d   *db.DB
	now time.Time
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, ctx: t.Context(), d: d, now: time.Date(2027, 3, 30, 9, 0, 0, 0, time.UTC)}
		w.town = &town{crew: []id.ID{minh, thu}, shut: map[id.ID]string{}, things: map[ref.Ref]*thing{}}
		s, err := New(d, Options{
			People: w.town,
			Things: map[ref.Kind]Things{ref.Post: w.town, ref.User: persons{}},
			Cards: func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
				out := map[ref.Ref]ref.Card{}
				for _, r := range refs {
					if x := w.things[r]; r.Kind == ref.User || x != nil && (!x.hidden || x.author == access.From(ctx).User) {
						out[r] = ref.Card{Ref: r, URL: "/" + r.Key}
					}
				}
				return out, nil
			},
			Now: func() time.Time { return w.now },
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "moderate", FS: files})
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

func as(p id.ID) access.Viewer { return access.Viewer{User: p, Staff: p == minh || p == thu} }

func (w *world) post(n int, author id.ID, text string) ref.Ref {
	r := ref.Of(ref.Post, id.ID(n))
	w.things[r] = &thing{author: author, text: text}
	return r
}

// only returns the one case in the queue.
func (w *world) only() id.ID {
	w.t.Helper()
	cases, _, err := w.Queue(w.ctx, as(minh))
	w.ok(err)
	if len(cases) != 1 {
		w.t.Fatalf("the queue has %d cases, want 1", len(cases))
	}
	return cases[0].ID
}

// report puts a thing in the queue and returns the case.
func (w *world) report(by id.ID, object ref.Ref) id.ID {
	w.t.Helper()
	w.ok(w.Report(w.ctx, as(by), Report{Object: object, Reason: Spam}))
	return w.only()
}

func (w *world) file(by, x id.ID) *File {
	w.t.Helper()
	f, err := w.File(w.ctx, as(by), x)
	w.ok(err)
	return f
}

func (w *world) told(p id.ID) []Told {
	w.t.Helper()
	list, err := w.Told(w.ctx, as(p))
	w.ok(err)
	return list
}

func TestReport(t *testing.T) {
	each(t, func(w *world) {
		spam := w.post(1, kim, "Buy now")
		w.kind(errs.SignIn, w.Report(w.ctx, access.Viewer{}, Report{Object: spam, Reason: Spam}))
		w.kind(errs.Denied, w.Report(w.ctx, as(kim), Report{Object: spam, Reason: Spam}))
		w.kind(errs.NotFound, w.Report(w.ctx, as(lan), Report{Object: ref.Of(ref.Post, 9), Reason: Spam}))
		w.kind(errs.NotFound, w.Report(w.ctx, as(lan), Report{Object: ref.Of(ref.Section, 1), Reason: Spam}))
		w.kind(errs.Invalid, w.Report(w.ctx, as(lan), Report{Object: spam, Reason: "boring"}))
		w.kind(errs.Invalid, w.Report(w.ctx, as(lan), Report{Object: spam, Reason: Other, Note: " \n"}))
		w.kind(errs.Invalid, w.Report(w.ctx, as(lan), Report{Object: spam, Reason: Spam, Note: strings.Repeat("ă", maxNote+1)}))

		// The reports of all people about one thing are one case. The second report of a person changes nothing.
		w.ok(w.Report(w.ctx, as(lan), Report{Object: spam, Reason: Spam, Note: " It sells pills. "}))
		w.ok(w.Report(w.ctx, as(lan), Report{Object: spam, Reason: Attack}))
		w.ok(w.Report(w.ctx, as(thu), Report{Object: spam, Reason: Attack}))
		w.things[spam].text = "I changed it"
		x := w.only()
		f := w.file(minh, x)
		if f.Reports != 2 || len(f.Said) != 2 || f.Said[0].Note != "It sells pills." || f.Said[0].Person != lan {
			t.Errorf("the reports are %d %+v", f.Reports, f.Said)
		}
		if f.Body != "Buy now" || f.Now != "I changed it" || f.Author != kim || f.Title != "Title of Buy now" {
			t.Errorf("the case is %+v with the text %q", f.Case, f.Now)
		}

		sent, err := w.Sent(w.ctx, as(lan))
		w.ok(err)
		if len(sent) != 1 || sent[0].Done || sent[0].Acted || sent[0].Object != spam {
			t.Errorf("the reports of Lan are %+v", sent)
		}
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Keep}))
		sent, err = w.Sent(w.ctx, as(lan))
		w.ok(err)
		if !sent[0].Done || sent[0].Acted {
			t.Errorf("after the action, the reports of Lan are %+v", sent)
		}

		// A report after the end of a case opens a new one.
		if again := w.report(lan, spam); again == x {
			t.Error("the closed case got the new report")
		}
		if f := w.file(minh, w.only()); len(f.Earlier) != 1 || f.Earlier[0].ID != x {
			t.Errorf("the earlier cases are %+v", f.Earlier)
		}
	})
}

func TestManyReports(t *testing.T) {
	each(t, func(w *world) {
		for n := range maxReports {
			w.ok(w.Report(w.ctx, as(lan), Report{Object: w.post(n+1, kim, strconv.Itoa(n)), Reason: Spam}))
		}
		last := w.post(99, kim, "one more")
		w.kind(errs.TooMany, w.Report(w.ctx, as(lan), Report{Object: last, Reason: Spam}))
		w.now = w.now.Add(25 * time.Hour)
		w.ok(w.Report(w.ctx, as(lan), Report{Object: last, Reason: Spam}))
	})
}

func TestQueueIsForStaff(t *testing.T) {
	each(t, func(w *world) {
		own := w.post(1, minh, "by a moderator")
		w.ok(w.Report(w.ctx, as(lan), Report{Object: own, Reason: Attack}))
		if cases, _, err := w.Queue(w.ctx, as(minh)); err != nil || len(cases) != 0 {
			t.Errorf("Minh sees %d cases about Minh, %v", len(cases), err)
		}
		cases, _, err := w.Queue(w.ctx, as(thu))
		w.ok(err)
		x := cases[0].ID
		_, err = w.File(w.ctx, as(minh), x)
		w.kind(errs.NotFound, err)
		w.kind(errs.NotFound, w.Act(w.ctx, as(minh), x, Order{Kind: Keep}))

		_, _, err = w.Queue(w.ctx, access.Viewer{})
		w.kind(errs.SignIn, err)
		_, _, err = w.Queue(w.ctx, as(lan))
		w.kind(errs.Denied, err)
		_, _, err = w.Done(w.ctx, as(lan), 0)
		w.kind(errs.Denied, err)
		_, err = w.File(w.ctx, as(lan), x)
		w.kind(errs.Denied, err)
		w.kind(errs.Denied, w.Act(w.ctx, as(lan), x, Order{Kind: Keep}))
		w.kind(errs.Denied, w.Answer(w.ctx, as(lan), 1, true, "yes"))

		// An owner cannot be stopped here, only warned.
		if can := w.file(thu, x).Can(); slices.Contains(can, Mute) || slices.Contains(can, Close) || !slices.Contains(can, Warn) {
			t.Errorf("the actions about a moderator are %v", can)
		}
	})
}

// The right of a moderator to see a thing comes from a report, and the record has a line about it.
func TestLooks(t *testing.T) {
	each(t, func(w *world) {
		p := w.post(1, kim, "for a few people")
		x := w.report(lan, p)
		looks := func(by id.ID) bool {
			yes, err := w.Looks(w.ctx, as(by), p)
			w.ok(err)
			return yes
		}
		if looks(minh) {
			t.Error("Minh did not open the case yet")
		}
		w.file(minh, x)
		w.file(minh, x)
		if !looks(minh) || looks(thu) || looks(kim) {
			t.Error("only Minh opened the case")
		}
		var lines int
		for _, a := range w.file(thu, x).Actions {
			if a.Kind == Look && a.Moderator == minh {
				lines++
			}
		}
		if lines != 1 {
			t.Errorf("the record has %d lines about the look of Minh, want 1", lines)
		}
	})
}

func TestActions(t *testing.T) {
	each(t, func(w *world) {
		p := w.post(1, kim, "bad words")
		x := w.report(lan, p)
		act := func(o Order) error { return w.Act(w.ctx, as(minh), x, o) }

		w.kind(errs.Invalid, act(Order{Kind: Hide}))
		w.kind(errs.Invalid, act(Order{Kind: Look, Reason: "no"}))
		w.kind(errs.Invalid, act(Order{Kind: Stand, Reason: "no"}))
		w.kind(errs.Invalid, act(Order{Kind: Mute, Reason: "no"}))
		w.kind(errs.Invalid, act(Order{Kind: Mute, Reason: "no", Days: 91}))

		// A note leaves the case in the queue, and the person does not hear of it.
		w.ok(act(Order{Kind: Note, Reason: "I ask Thu."}))
		w.only()
		if n := len(w.told(kim)); n != 0 {
			t.Errorf("Kim hears of %d actions, want 0", n)
		}

		w.ok(act(Order{Kind: Hide, Reason: "Attack on Lan."}))
		if !w.things[p].hidden {
			t.Error("the post is not hidden")
		}
		if cases, _, err := w.Queue(w.ctx, as(minh)); err != nil || len(cases) != 0 {
			t.Errorf("the queue has %d cases, %v", len(cases), err)
		}
		if done, next, err := w.Done(w.ctx, as(minh), 0); err != nil || len(done) != 1 || next != 0 {
			t.Errorf("the done cases are %+v, %v", done, err)
		}
		if can := w.file(minh, x).Can(); !slices.Contains(can, Show) || slices.Contains(can, Hide) || slices.Contains(can, Keep) {
			t.Errorf("the actions after Hide are %v", can)
		}
		if n, err := w.Unseen(w.ctx, as(kim)); err != nil || n != 1 {
			t.Errorf("Kim has %d new messages, %v", n, err)
		}
		w.ok(w.See(w.ctx, as(kim)))
		if n, err := w.Unseen(w.ctx, as(kim)); err != nil || n != 0 {
			t.Errorf("after the look, Kim has %d new messages, %v", n, err)
		}

		w.now = w.now.Add(time.Minute)
		w.ok(act(Order{Kind: Show, Reason: "I was too fast."}))
		w.now = w.now.Add(time.Minute)
		w.ok(act(Order{Kind: Mute, Reason: "Be kind.", Days: 3}))
		w.kind(errs.Denied, w.MayWrite(w.ctx, as(kim)))
		w.ok(w.MayWrite(w.ctx, as(lan)))
		w.ok(w.MayWrite(w.ctx, access.Viewer{}))
		if can := w.file(minh, x).Can(); !slices.Contains(can, Unmute) || slices.Contains(can, Mute) {
			t.Errorf("the actions after Mute are %v", can)
		}
		w.now = w.now.AddDate(0, 0, 3)
		w.ok(w.MayWrite(w.ctx, as(kim)))
		w.ok(act(Order{Kind: Mute, Reason: "Again.", Days: 1}))
		w.ok(act(Order{Kind: Unmute, Reason: "You are right."}))
		w.ok(w.MayWrite(w.ctx, as(kim)))

		w.now = w.now.Add(time.Minute)
		w.ok(act(Order{Kind: Close, Reason: "Too much."}))
		if w.shut[kim] != "Too much." || !w.file(minh, x).Shut {
			t.Error("the account is not closed")
		}
		w.now = w.now.Add(time.Minute)
		w.ok(act(Order{Kind: Open, Reason: "Welcome back."}))
		if w.shut[kim] != "" || w.file(minh, x).Shut {
			t.Error("the account is not open")
		}

		w.now = w.now.Add(time.Minute)
		w.ok(act(Order{Kind: Remove, Reason: "It is spam."}))
		if f := w.file(minh, x); !f.Gone || f.Body != "bad words" || slices.Contains(f.Can(), Hide) || slices.Contains(f.Can(), Remove) {
			t.Errorf("after Remove the case is %+v", f)
		}
		w.kind(errs.Invalid, act(Order{Kind: Remove, Reason: "Again."}))

		var kinds []string
		for _, a := range w.told(kim) {
			kinds = append(kinds, string(a.Kind))
		}
		if got := strings.Join(kinds, " "); got != "remove open close unmute mute mute show hide" {
			t.Errorf("Kim hears of %q", got)
		}
		if last := w.told(kim)[0]; last.Text != "bad words" || last.Reason != "It is spam." || !last.Open {
			t.Errorf("the message about the removal is %+v", last)
		}
	})
}

// The events tell other features about a report and an action, but never who the moderator is.
func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		x := w.report(lan, w.post(1, kim, "x"))
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Note, Reason: "wait"}))
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Warn, Reason: "stop"}))
		var got []event.Event
		bus := event.NewBus(w.d, nil)
		bus.On("test", nil, func(_ context.Context, e event.Event) error { got = append(got, e); return nil })
		w.ok(bus.Drain(w.ctx))
		if len(got) != 2 || got[0].Kind != "moderate.reported" || got[1].Kind != "moderate.acted" || got[1].Author != kim {
			t.Fatalf("the events are %+v", got)
		}
		for _, e := range got {
			if e.Actor != 0 || e.Audience != (access.Audience{}) {
				t.Errorf("the event is %+v", e)
			}
		}
		if d, err := got[1].Decode[Details](); err != nil || d.Kind != Warn || d.Action != w.told(kim)[0].ID {
			t.Errorf("the details are %+v, %v", d, err)
		}
	})
}

func TestReportAPerson(t *testing.T) {
	each(t, func(w *world) {
		w.kind(errs.Denied, w.Report(w.ctx, as(kim), Report{Object: ref.Of(ref.User, kim), Reason: Spam}))
		x := w.report(lan, ref.Of(ref.User, kim))
		f := w.file(minh, x)
		if can := f.Can(); !slices.Equal(can, []Kind{Keep, Warn, Mute, Close, Note}) {
			t.Errorf("the actions about a person are %v", can)
		}
		w.kind(errs.Invalid, w.Act(w.ctx, as(minh), x, Order{Kind: Hide, Reason: "no"}))
		w.kind(errs.Invalid, w.Act(w.ctx, as(minh), x, Order{Kind: Picture, Reason: "no"}))

		w.face = map[id.ID]string{kim: "/face"}
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Picture, Reason: "Not here."}))
		if len(w.face) != 0 || w.told(kim)[0].Kind != Picture {
			t.Errorf("the pictures are %v, and Kim knows about %v", w.face, w.told(kim))
		}
	})
}

func TestAppeal(t *testing.T) {
	each(t, func(w *world) {
		p := w.post(1, kim, "a joke")
		x := w.report(lan, p)
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Hide, Reason: "An attack."}))
		hide := w.told(kim)[0].ID
		w.kind(errs.SignIn, w.Appeal(w.ctx, access.Viewer{}, hide, "no"))
		w.kind(errs.NotFound, w.Appeal(w.ctx, as(lan), hide, "no"))
		w.kind(errs.Invalid, w.Appeal(w.ctx, as(kim), hide, " "))
		w.kind(errs.NotFound, w.Answer(w.ctx, as(thu), hide, true, "yes"))
		w.ok(w.Appeal(w.ctx, as(kim), hide, "It was a joke with a friend."))
		w.kind(errs.Conflict, w.Appeal(w.ctx, as(kim), hide, "Please."))
		if a := w.told(kim)[0]; a.Appeal == "" || a.Open || a.Answered {
			t.Errorf("after the appeal, the message is %+v", a)
		}

		// Another moderator answers. The one who took the action cannot, when there are two.
		for by, second := range map[id.ID]bool{minh: true, thu: false} {
			if _, asked, err := w.Queue(w.ctx, as(by)); err != nil || len(asked) != 1 || asked[0].Second != second || asked[0].Case.ID != x || asked[0].Action.Kind != Hide {
				t.Errorf("the appeals for %d are %+v, %v", by, asked, err)
			}
		}
		w.kind(errs.Denied, w.Answer(w.ctx, as(minh), hide, false, "I am right."))
		w.kind(errs.Invalid, w.Answer(w.ctx, as(thu), hide, true, ""))
		w.now = w.now.Add(time.Minute)
		w.ok(w.Answer(w.ctx, as(thu), hide, true, "You are right."))
		w.kind(errs.NotFound, w.Answer(w.ctx, as(thu), hide, false, "No."))
		if w.things[p].hidden {
			t.Error("the post is still hidden")
		}
		list := w.told(kim)
		if len(list) != 2 || list[0].Kind != Show || list[0].Open || !list[1].Answered {
			t.Errorf("after the answer, the messages are %+v", list)
		}
		w.kind(errs.NotFound, w.Appeal(w.ctx, as(kim), list[0].ID, "And again."))

		// An appeal about a thing that its author deleted gets an answer too.
		q := w.post(2, kim, "another joke")
		x = w.report(lan, q)
		w.now = w.now.Add(time.Minute)
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Hide, Reason: "An attack."}))
		hide = w.told(kim)[0].ID
		w.ok(w.Appeal(w.ctx, as(kim), hide, "A joke."))
		delete(w.things, q)
		w.now = w.now.Add(time.Minute)
		w.ok(w.Answer(w.ctx, as(thu), hide, true, "Yes."))
		if a := w.told(kim)[0]; a.Kind != Show {
			t.Errorf("the answer is %+v", a)
		}
	})
}

func TestAppealAClosedAccount(t *testing.T) {
	each(t, func(w *world) {
		w.crew = []id.ID{minh}
		x := w.report(lan, ref.Of(ref.User, kim))
		w.kind(errs.NotFound, w.AppealClosed(w.ctx, kim, "Let me in."))
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Close, Reason: "A bot."}))
		w.ok(w.AppealClosed(w.ctx, kim, "I am a person."))
		w.kind(errs.Conflict, w.AppealClosed(w.ctx, kim, "Really."))

		// There is only one moderator, so the same one answers.
		_, asked, err := w.Queue(w.ctx, as(minh))
		w.ok(err)
		w.now = w.now.Add(time.Minute)
		w.ok(w.Answer(w.ctx, as(minh), asked[0].Action.ID, false, "The posts say no."))
		if w.shut[kim] == "" {
			t.Error("the account is open")
		}
		if a := w.told(kim)[0]; a.Kind != Stand || a.Reason != "The posts say no." || a.Open {
			t.Errorf("the answer is %+v", a)
		}
	})
}

func TestTotals(t *testing.T) {
	each(t, func(w *world) {
		p := w.post(1, kim, "x")
		x := w.report(lan, p)
		w.file(minh, x)
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Warn, Reason: "Stop."}))
		w.ok(w.Appeal(w.ctx, as(kim), w.told(kim)[0].ID, "No."))
		w.now = time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
		w.ok(w.Answer(w.ctx, as(thu), w.told(kim)[0].ID, true, "Yes."))
		list, err := w.Totals(w.ctx)
		w.ok(err)
		if len(list) != 2 || list[0].Quarter != "2027-Q2" || list[1].Quarter != "2027-Q1" {
			t.Fatalf("the totals are %+v", list)
		}
		new, old := list[0], list[1]
		if old.Reports[Spam] != 1 || old.Actions[Warn] != 1 || old.Appeals != 1 || old.Agreed != 0 || len(old.Actions) != 1 {
			t.Errorf("the first quarter is %+v", old)
		}
		if new.Agreed != 1 || new.Actions[Withdraw] != 1 || len(new.Reports) != 0 {
			t.Errorf("the second quarter is %+v", new)
		}

		// The records go after a year. The totals and the cases that still wait stay.
		waits := w.post(2, kim, "y")
		w.ok(w.Report(w.ctx, as(lan), Report{Object: waits, Reason: Spam}))
		w.now = w.now.AddDate(1, 0, 1)
		w.ok(w.clean(w.ctx))
		if n := len(w.told(kim)); n != 0 {
			t.Errorf("Kim still has %d messages", n)
		}
		w.only()
		for table, want := range map[string]int{"moderate_case": 1, "moderate_report": 1, "moderate_action": 0, "moderate_appeal": 0} {
			w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
				n, err := tx.One[int]("SELECT COUNT(*) FROM " + table)
				if n != want {
					t.Errorf("%s has %d rows, want %d", table, n, want)
				}
				return err
			}))
		}
		if list, err := w.Totals(w.ctx); err != nil || len(list) != 2 {
			t.Errorf("the totals are %+v, %v", list, err)
		}
	})
}

func (w *world) export(p id.ID) string {
	w.t.Helper()
	var buf bytes.Buffer
	z := archive.New(&buf)
	w.ok(w.Export(w.ctx, p, z.Folder("moderate")))
	w.ok(z.Close("Test"))
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	w.ok(err)
	f, err := r.Open("moderate/moderation.json")
	w.ok(err)
	b, err := io.ReadAll(f)
	w.ok(errors.Join(err, f.Close()))
	return string(b)
}

func TestExportAndErase(t *testing.T) {
	each(t, func(w *world) {
		p := w.post(1, kim, "a secret text")
		w.ok(w.Report(w.ctx, as(lan), Report{Object: p, Reason: Other, Note: "a note by Lan"}))
		x := w.only()
		w.ok(w.Act(w.ctx, as(minh), x, Order{Kind: Remove, Reason: "a reason for Kim"}))
		w.ok(w.Appeal(w.ctx, as(kim), w.told(kim)[0].ID, "the words of Kim"))

		got := w.export(kim)
		for _, part := range []string{"a secret text", "a reason for Kim", "the words of Kim"} {
			if !strings.Contains(got, part) {
				t.Errorf("the export of Kim has no %q:\n%s", part, got)
			}
		}
		for _, part := range []string{"a note by Lan", "moderator"} {
			if strings.Contains(got, part) {
				t.Errorf("the export of Kim has %q:\n%s", part, got)
			}
		}
		if got := w.export(lan); !strings.Contains(got, "a note by Lan") || strings.Contains(got, "a reason for Kim") {
			t.Errorf("the export of Lan is %s", got)
		}

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		f := w.file(minh, x)
		if f.Body != "" || f.Title != "" || len(f.Asked) != 0 {
			t.Errorf("after the erase, the case is %+v", f)
		}
		for _, a := range f.Actions {
			if a.Kind == Remove && (a.Reason != "" || a.Person != kim) {
				t.Errorf("after the erase, the action is %+v", a)
			}
		}
		if len(f.Said) != 1 || f.Said[0].Note != "a note by Lan" {
			t.Errorf("the reports are %+v", f.Said)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		if f := w.file(minh, x); f.Said[0].Note != "" {
			t.Errorf("after the erase of Lan, the reports are %+v", f.Said)
		}
	})
}
