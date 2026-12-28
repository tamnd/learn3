package path

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Channel is a place in a group for a plan, as one viewer sees it. A plan is a path that belongs to the group: all members see the same steps, and each member has their own ticks.
type Channel struct {
	ID       id.ID
	Name     string
	About    string          // some words about it
	Above    ref.Card        // the group, for a link
	Audience access.Audience // everybody who can read the plan
	Rights   ChannelRights
}

// ChannelRights says what a viewer can do in a channel with a plan.
type ChannelRights struct {
	Read bool // the plan, and with an account also tick its steps
	Edit bool // make, change and delete the plan
}

// May says what the viewer can do with a path.
type May struct {
	Edit bool `json:"edit"`
	Tick bool `json:"tick"`
}

var (
	errNoChannel = errs.New(errs.NotFound, "this channel does not exist, or you cannot see it")
	errNoPlan    = errs.New(errs.Denied, "you cannot change the plan of this channel")
	errOnePlan   = errs.New(errs.Conflict, "this channel has a plan already")
)

// Channel returns a channel for a plan that the viewer can read.
func (s *Service) Channel(ctx context.Context, v access.Viewer, channel id.ID) (Channel, error) {
	if s.opt.Channels == nil || channel == 0 {
		return Channel{}, errNoChannel
	}
	c, err := s.opt.Channels(ctx, v, channel)
	if err == nil && (c.ID != channel || !c.Rights.Read) {
		err = errNoChannel
	}
	if err != nil {
		return Channel{}, err
	}
	return c, nil
}

// planner returns a channel where the viewer can change the plan.
func (s *Service) planner(ctx context.Context, v access.Viewer, channel id.ID) (Channel, error) {
	c, err := s.Channel(ctx, v, channel)
	if err == nil && !c.Rights.Edit {
		err = errNoPlan
	}
	return c, err
}

// placed fills the channels of the plans in a list, and leaves out the plans that the viewer cannot read. Only the channel says who can read a plan.
func (s *Service) placed(ctx context.Context, v access.Viewer, list []row) ([]row, error) {
	out, seen := list[:0:0], map[id.ID]*Channel{}
	for _, a := range list {
		if a.Channel == 0 {
			out = append(out, a)
			continue
		}
		c, known := seen[a.Channel]
		if !known {
			x, err := s.Channel(ctx, v, a.Channel)
			switch {
			case err == nil:
				c = &x
			case errs.KindOf(err) != errs.NotFound:
				return nil, err
			}
			seen[a.Channel] = c
		}
		if a.place = c; c != nil {
			out = append(out, a)
		}
	}
	return out, nil
}

func (a row) may(v access.Viewer) May {
	if a.place != nil {
		return May{Edit: a.place.Rights.Edit, Tick: v.SignedIn()}
	}
	own := v.SignedIn() && a.Author == v.User
	return May{own, own}
}

// Plan returns a channel and its plan. The plan is nil when nobody made one yet.
func (s *Service) Plan(ctx context.Context, v access.Viewer, channel id.ID) (Channel, *Path, error) {
	c, err := s.Channel(ctx, v, channel)
	if err != nil {
		return c, nil, err
	}
	list, err := s.rows(ctx, "t.channel > 0 AND t.channel = ?", channel)
	if err != nil || len(list) == 0 {
		return c, nil, err
	}
	list[0].place = &c
	all, err := s.show(ctx, v, true, list[0])
	if err != nil {
		return c, nil, err
	}
	return c, &all[0], nil
}

// mostPlans is the number of plans on one page of a person.
const mostPlans = 20

// Plans returns the plans in the groups of the viewer that they did not finish, with their steps. The one with the last change is the first.
func (s *Service) Plans(ctx context.Context, v access.Viewer) ([]Path, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	if s.opt.Channels == nil || len(v.Spaces) == 0 {
		return []Path{}, nil
	}
	list, err := s.rows(ctx, "t.channel > 0 AND t.aud = 1 AND t.aud_id {{in ids}} ORDER BY t.changed DESC, t.id DESC LIMIT ?", db.List(v.Spaces), mostPlans)
	if err != nil {
		return nil, err
	}
	if list, err = s.placed(ctx, v, list); err != nil {
		return nil, err
	}
	all, err := s.show(ctx, v, true, list...)
	return slices.DeleteFunc(all, func(p Path) bool { return p.Next == nil }), err
}

// settle repairs a plan that was made while its channel changed. Shift finds only a plan that is stored already, so the service asks for the channel again after it stored a new one.
func (s *Service) settle(ctx context.Context, v access.Viewer, a row) error {
	c, err := s.Channel(ctx, v, a.Channel)
	gone := errs.KindOf(err) == errs.NotFound
	if err != nil && !gone || err == nil && c.Audience == a.Audience {
		return err
	}
	if err := s.db.Write(ctx, func(tx *db.Tx) error { return s.Shift(tx, a.Channel, c.Audience) }); err != nil {
		return err
	}
	if gone {
		return errNoChannel
	}
	return nil
}

// Shift says who can read the plan of a channel from now on. The feature that has the channels calls it in the transaction that opens, closes or deletes one. With the empty audience, the channel is deleted, and its plan too.
func (s *Service) Shift(tx *db.Tx, channel id.ID, to access.Audience) error {
	list, err := tx.All[row]("SELECT "+columns+" FROM path_path t WHERE t.channel > 0 AND t.channel = ?", channel)
	if err != nil || len(list) == 0 {
		return err
	}
	a := list[0]
	if to == (access.Audience{}) {
		return s.remove(tx, a, 0)
	}
	a.Audience = to
	if _, err := tx.Exec("UPDATE path_path SET aud = ?, aud_id = ? WHERE id = ?", to.Level, to.Space, a.ID); err != nil {
		return err
	}
	return s.event(tx, "path.changed", a, 0)
}

// tickStep is the number of ticks that one step deletes.
const tickStep = 1000

// Subscribe adds the reader that deletes the ticks of a plan that is gone. A large group has many of them.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("path.ticks", []string{"path.deleted"}, func(ctx context.Context, e event.Event) error {
		path, ok := e.Object.ID()
		for ok {
			var n int64
			err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
				n, err = tx.Exec("DELETE FROM path_tick WHERE path = ? AND (person, step) IN (SELECT person, step FROM path_tick WHERE path = ? LIMIT ?)", path, path, tickStep)
				return err
			})
			if err != nil || n < tickStep {
				return err
			}
		}
		return nil
	})
}

// Week returns the steps for this week: the ones with a day from today to six days later, and before them the late ones that the person did not do. The days are in UTC.
func (s *Service) Week(p Path) (out []Step) {
	from, to := Date(s.now().UTC().Format(time.DateOnly)), Date(s.now().UTC().AddDate(0, 0, 6).Format(time.DateOnly))
	for _, k := range p.Steps {
		if k.Due != "" && k.Due <= to && (k.Due >= from || !k.Done) {
			out = append(out, k)
		}
	}
	slices.SortStableFunc(out, func(a, b Step) int { return cmp.Compare(a.Due, b.Due) })
	return out
}

// Monday returns the first day of the next week in UTC.
func (s *Service) Monday() Date {
	day := s.now().UTC()
	return Date(day.AddDate(0, 0, 7-(int(day.Weekday())+6)%7).Format(time.DateOnly))
}

// Spread gives days to the steps from the place from on, which starts at 0. The first few steps are for the week that starts with the day first, the next ones for the week after it, and so on. Each step gets the last day of its week. Few is the number of steps in a week.
func Spread(steps []Step, from, few int, first Date) []Step {
	out, day := slices.Clone(steps), first.Time()
	for i := max(from, 0); i < len(out); i++ {
		out[i].Due = Date(day.AddDate(0, 0, 7*((i-max(from, 0))/max(few, 1))+6).Format(time.DateOnly))
	}
	return out
}

// planTick is a tick in the plan of a group, for the export of a person.
type planTick struct {
	Plan ref.Ref   `json:"plan"`
	Step int       `json:"step"`
	At   time.Time `json:"at"`
}

// exportTicks writes what a person ticked in the plans of groups. The plans belong to the groups, so their words are not there.
func (s *Service) exportTicks(ctx context.Context, person id.ID, f *archive.Folder) error {
	list := []planTick{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		type tick struct {
			Path id.ID
			Step int
			At   time.Time
		}
		for k, err := range tx.Rows[tick]("SELECT k.path, k.step, k.at FROM path_tick k JOIN path_path t ON t.id = k.path WHERE k.person = ? AND t.channel > 0 ORDER BY k.path, k.step", person) {
			if err != nil {
				return err
			}
			list = append(list, planTick{ref.Of(ref.Path, k.Path), k.Step, k.At})
		}
		return nil
	})
	if err != nil || len(list) == 0 {
		return err
	}
	return f.JSON("plan-ticks.json", list)
}
