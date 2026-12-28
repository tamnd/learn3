package path

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	circle id.ID = 100 // a group
	board  id.ID = 200 // its channel for the plan
	second id.ID = 201 // another channel for a plan
)

// plans is a group for the tests: Kim changes its plans, Lan reads them, and Minh is outside.
type plans struct {
	*world
	rights    map[[2]id.ID]ChannelRights
	aud       map[id.ID]access.Audience
	meanwhile func() // it runs once, after the next look at a channel
}

var minh = access.Viewer{User: 3}

func withPlans(w *world) *plans {
	n := &plans{world: w, aud: map[id.ID]access.Audience{board: access.In(circle), second: access.In(circle)}}
	n.rights = map[[2]id.ID]ChannelRights{{board, 1}: {true, true}, {board, 2}: {Read: true}, {second, 1}: {true, true}}
	w.opt.Channels = func(_ context.Context, v access.Viewer, channel id.ID) (Channel, error) {
		c := Channel{ID: channel, Name: "Plan", Above: ref.Card{Title: "Circle"}, Audience: n.aud[channel], Rights: n.rights[[2]id.ID{channel, v.User}]}
		if fn := n.meanwhile; fn != nil {
			n.meanwhile = nil
			fn()
		}
		return c, nil
	}
	return n
}

// in gives a viewer the group.
func in(v access.Viewer) access.Viewer {
	v.Spaces = []id.ID{circle}
	return v
}

func (n *plans) plan(channel id.ID, title string, steps ...Step) Path {
	n.t.Helper()
	n.now = n.now.Add(time.Minute)
	p, err := n.Make(n.ctx, in(kim), Change{Title: &title, Steps: &steps, Channel: channel})
	n.ok(err)
	return p
}

func (n *plans) shift(channel id.ID, to access.Audience) {
	n.t.Helper()
	n.aud[channel] = to
	n.ok(n.d.Write(n.ctx, func(tx *db.Tx) error { return n.Shift(tx, channel, to) }))
}

func (n *plans) count(query string, args ...any) (out int) {
	n.t.Helper()
	n.ok(n.d.Read(n.ctx, func(tx *db.Tx) (err error) {
		out, err = tx.One[int](query, args...)
		return err
	}))
	return out
}

func titles(list []Path) string {
	var out []string
	for _, p := range list {
		out = append(out, p.Title)
	}
	return strings.Join(out, ", ")
}

func TestPlan(t *testing.T) {
	each(t, func(w *world) {
		n := withPlans(w)
		if c, p, err := w.Plan(w.ctx, in(lan), board); err != nil || p != nil || c.Name != "Plan" {
			t.Errorf("a channel without a plan gives %+v, %+v, %v", c, p, err)
		}
		p := n.plan(board, "Rank in four weeks", Step{Ref: rows, Due: "2027-03-02"}, Step{Note: "Talk about it", Due: "2027-03-09"})
		if p.Author.ID != 0 || p.Channel != board || p.Place == nil || p.May != (May{true, true}) || p.Public || p.Mine(kim) {
			t.Fatalf("the plan is %+v", p)
		}

		// Each member has their own ticks.
		w.ok(w.Tick(w.ctx, in(lan), p.ID, 2, true))
		c, seen, err := w.Plan(w.ctx, in(lan), board)
		w.ok(err)
		if c.ID != board || seen == nil || steps(*seen) != "1:rows 2:Talk about it+" || seen.May != (May{Tick: true}) {
			t.Errorf("Lan sees %+v in %+v", seen, c)
		}
		if p, err = w.Get(w.ctx, in(kim), p.ID); err != nil || steps(p) != "1:rows 2:Talk about it" {
			t.Errorf("Kim sees %s, %v", steps(p), err)
		}

		// The plan is not in the lists of a person, and everybody finds it in the list of the plans.
		for _, v := range []access.Viewer{kim, lan} {
			if list, err := w.Mine(w.ctx, in(v)); err != nil || len(list) != 0 {
				t.Errorf("the paths of a member are %v, %v", list, err)
			}
			if list, err := w.Active(w.ctx, in(v)); err != nil || len(list) != 0 {
				t.Errorf("the active paths of a member are %v, %v", list, err)
			}
			if list, err := w.Plans(w.ctx, in(v)); err != nil || titles(list) != p.Title || len(list[0].Steps) != 2 {
				t.Errorf("the plans of a member are %v, %v", list, err)
			}
		}
		if l, err := w.Public(w.ctx, in(lan), 0, 0); err != nil || len(l.Paths) != 0 {
			t.Errorf("the public paths are %v, %v", l, err)
		}
		w.ok(w.Tick(w.ctx, in(lan), p.ID, 1, true))
		if list, err := w.Plans(w.ctx, in(lan)); err != nil || len(list) != 0 {
			t.Errorf("a finished plan is still in the list: %v, %v", list, err)
		}

		// Who can do what.
		title := "x"
		_, err = w.Change(w.ctx, in(lan), p.ID, Change{Title: &title})
		w.kind(err, errs.Denied)
		w.kind(w.Delete(w.ctx, in(lan), p.ID), errs.Denied)
		_, err = w.Make(w.ctx, in(lan), Change{Title: &title, Channel: board})
		w.kind(err, errs.Denied)
		_, err = w.Make(w.ctx, in(lan), Change{Title: &title, Channel: second})
		w.kind(err, errs.NotFound)
		_, err = w.Make(w.ctx, in(kim), Change{Title: &title, Channel: board})
		w.kind(err, errs.Conflict)
		_, err = w.Make(w.ctx, visitor, Change{Title: &title, Channel: board})
		w.kind(err, errs.SignIn)
		for _, v := range []access.Viewer{minh, in(minh), visitor} {
			_, err = w.Get(w.ctx, v, p.ID)
			w.kind(err, errs.NotFound)
			_, _, err = w.Plan(w.ctx, v, board)
			w.kind(err, errs.NotFound)
			_, err = w.Take(w.ctx, v, p.ID, 0)
			w.kind(err, map[bool]errs.Kind{true: errs.NotFound, false: errs.SignIn}[v.SignedIn()])
			if w.Tick(w.ctx, v, p.ID, 1, true) == nil || w.Delete(w.ctx, v, p.ID) == nil {
				t.Errorf("the viewer %d can change the plan", v.User)
			}
		}

		// A plan has no level of its own, and it stays in its channel.
		for _, c := range []Change{{Public: new(true)}, {Away: new(true)}, {Channel: second}} {
			_, err = w.Change(w.ctx, in(kim), p.ID, c)
			w.kind(err, errs.Invalid)
		}
		own := w.make(kim, "Own")
		_, err = w.Change(w.ctx, in(kim), own.ID, Change{Channel: second})
		w.kind(err, errs.Invalid)

		title = "Rank in five weeks"
		p, err = w.Change(w.ctx, in(kim), p.ID, Change{Title: &title, Public: new(false), Away: new(false)})
		w.ok(err)
		w.silent = true
		_, err = w.Change(w.ctx, in(kim), p.ID, Change{Title: &title})
		w.kind(err, errs.Denied)
		w.silent = false

		// The title and the address for a text that has a link to the plan.
		x := ref.Of(ref.Path, p.ID)
		cards, err := w.Resolve(w.ctx, in(lan), []ref.Ref{x})
		if c := cards[x]; err != nil || c.Title != title || c.Subtitle != "Circle" || c.URL != PlanURL(board) {
			t.Errorf("the card is %+v, %v", c, err)
		}
		if cards, err = w.Resolve(w.ctx, minh, []ref.Ref{x}); err != nil || len(cards) != 0 {
			t.Errorf("a person outside gets the cards %v, %v", cards, err)
		}
		_, _, err = w.Copy(w.ctx, x)
		w.kind(err, errs.NotFound)

		// A person who leaves the group loses the plan at once.
		n.rights[[2]id.ID{board, 2}] = ChannelRights{}
		_, err = w.Get(w.ctx, in(lan), p.ID)
		w.kind(err, errs.NotFound)
		if list, err := w.Plans(w.ctx, in(lan)); err != nil || len(list) != 0 {
			t.Errorf("the plans of a person who left are %v, %v", list, err)
		}
	})
}

func TestPlanCopy(t *testing.T) {
	each(t, func(w *world) {
		n := withPlans(w)
		own := w.make(kim, "Own", Step{Ref: rows, Due: "2027-03-02"}, Step{Note: "Rest"})
		p, err := w.Take(w.ctx, in(kim), own.ID, board)
		w.ok(err)
		if p.Channel != board || p.Source != own.ID || p.Steps[0].Due != "2027-03-02" {
			t.Errorf("the plan from an own path is %+v", p)
		}
		c, err := w.Take(w.ctx, in(lan), p.ID, 0)
		w.ok(err)
		if c.Channel != 0 || !c.Mine(lan) || c.Steps[0].Due != "" || c.May != (May{true, true}) {
			t.Errorf("the own copy of a plan is %+v", c)
		}
		_, err = w.Take(w.ctx, in(lan), c.ID, board)
		w.kind(err, errs.Denied)
		w.ok(w.Delete(w.ctx, in(kim), p.ID))
		n.plan(board, "Next")
	})
}

func TestPlanShift(t *testing.T) {
	each(t, func(w *world) {
		n := withPlans(w)
		p := n.plan(board, "Rank", Step{Ref: rows}, Step{Note: "Rest"})
		other := n.plan(second, "Other", Step{Ref: rows})
		w.ok(w.Tick(w.ctx, in(lan), p.ID, 1, true))
		w.ok(w.Tick(w.ctx, in(kim), p.ID, 1, true))
		w.ok(w.Tick(w.ctx, in(kim), other.ID, 1, true))

		// A closed channel has its own audience. A change of the plan at the same moment does not bring the old one back.
		title := "Rank again"
		n.meanwhile = func() { n.shift(board, access.In(board)) }
		_, err := w.Change(w.ctx, in(kim), p.ID, Change{Title: &title})
		w.ok(err)
		if got := n.count("SELECT aud_id FROM path_path WHERE id = ?", p.ID); got != int(board) {
			t.Errorf("the audience is the space %d", got)
		}
		if list, err := w.Plans(w.ctx, in(kim)); err != nil || titles(list) != "" {
			t.Errorf("without the space of the channel, the plans are %v, %v", list, err)
		}
		v := in(kim)
		v.Spaces = append(v.Spaces, board)
		if list, err := w.Plans(w.ctx, v); err != nil || titles(list) != title {
			t.Errorf("the plans are %v, %v", list, err)
		}

		// A deleted channel takes its plan and all ticks with it, and nothing else.
		n.shift(board, access.Audience{})
		_, err = w.Get(w.ctx, in(kim), p.ID)
		w.kind(err, errs.NotFound)
		bus := event.NewBus(w.d, slog.New(slog.DiscardHandler))
		w.Subscribe(bus)
		w.ok(bus.Drain(w.ctx))
		if got := n.count("SELECT COUNT(*) FROM path_tick"); got != 1 {
			t.Errorf("there are %d ticks, want the one of the other plan", got)
		}

		// A channel that is closed or deleted while a person makes its plan.
		n.aud[board] = access.In(circle)
		n.meanwhile = func() { n.shift(board, access.In(board)) }
		p = n.plan(board, "New")
		if got := n.count("SELECT aud_id FROM path_path WHERE id = ?", p.ID); got != int(board) {
			t.Errorf("the audience of a new plan is the space %d", got)
		}
		w.ok(w.Delete(w.ctx, in(kim), p.ID))
		n.meanwhile = func() {
			n.shift(board, access.Audience{})
			n.rights[[2]id.ID{board, 1}] = ChannelRights{}
		}
		_, err = w.Make(w.ctx, in(kim), Change{Title: &title, Channel: board})
		w.kind(err, errs.NotFound)
		if got := n.count("SELECT COUNT(*) FROM path_path WHERE channel = ?", board); got != 0 {
			t.Errorf("a plan without a channel stayed")
		}
	})
}

func TestPlanKeep(t *testing.T) {
	each(t, func(w *world) {
		n := withPlans(w)
		p := n.plan(board, "Secret plan", Step{Ref: rows}, Step{Note: "Rest"})
		w.ok(w.Tick(w.ctx, in(kim), p.ID, 2, true))
		w.ok(w.Tick(w.ctx, in(lan), p.ID, 2, true))

		var out bytes.Buffer
		a := archive.New(&out)
		w.ok(w.Export(w.ctx, lan.User, a.Folder("path")))
		w.ok(a.Close(""))
		z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
		w.ok(err)
		f, err := z.Open("path/plan-ticks.json")
		w.ok(err)
		text, err := io.ReadAll(f)
		w.ok(err)
		if !strings.Contains(string(text), p.ID.String()) || strings.Contains(string(text), "Secret") {
			t.Errorf("the ticks are %s", text)
		}

		// The plan belongs to the group, so it stays when the person who made it deletes their account.
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim.User) }))
		if got := n.count("SELECT COUNT(*) FROM path_tick"); got != 1 {
			t.Errorf("there are %d ticks, want the one of Lan", got)
		}
		if _, p, err := w.Plan(w.ctx, in(lan), board); err != nil || p == nil {
			t.Errorf("the plan is %v, %v", p, err)
		}
	})
}

func TestWeek(t *testing.T) {
	s := &Service{opt: Options{Now: func() time.Time { return time.Date(2027, 3, 7, 23, 0, 0, 0, time.UTC) }}} // a Sunday
	list := Spread([]Step{{ID: 1, Due: "2020-01-01"}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}, {ID: 6}}, 1, 2, "2027-02-22")
	if got := days(list); got != "1:2020-01-01 2:2027-02-28 3:2027-02-28 4:2027-03-07 5:2027-03-07 6:2027-03-14" {
		t.Errorf("the days are %s", got)
	}
	list[2].Done, list[3].Done = true, true
	if got := days(s.Week(Path{Steps: append(list, Step{ID: 7}, Step{ID: 8, Due: "2027-03-13"}, Step{ID: 9, Due: "2027-03-14"})})); got != "1:2020-01-01 2:2027-02-28 4:2027-03-07 5:2027-03-07 8:2027-03-13" {
		t.Errorf("the steps of the week are %s", got)
	}
	if Spread(nil, 0, 0, "") != nil {
		t.Error("no steps give some steps")
	}
}

func days(list []Step) string {
	var out []string
	for _, k := range list {
		out = append(out, string(rune('0'+k.ID))+":"+string(k.Due))
	}
	return strings.Join(out, " ")
}
