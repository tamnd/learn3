package full

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/notify"
	"github.com/tamnd/learn3/ref"
)

// habit tells the notifications what a person can learn next and what they did in a week, for the reminder and the letter that people can switch on.
type habit struct {
	day      today
	lesson   taught
	accounts *account.Service
	groups   *group.Service // nil when the site does not have it
}

// request makes a request for the parts of the program that want one. Nobody sent it.
func request(ctx context.Context, v access.Viewer) (*http.Request, error) {
	return http.NewRequestWithContext(access.With(ctx, v), http.MethodGet, "/today", nil)
}

// next returns the first step of the page Today.
func (x habit) next(ctx context.Context, v access.Viewer) (out notify.Lesson, err error) {
	r, err := request(ctx, v)
	if err != nil {
		return out, err
	}
	d := x.day.begin(r)
	if err := d.steps(); err != nil {
		return out, err
	}
	if s := d.d.First; s != nil {
		out.Number, out.Title, out.URL, out.Minutes = s.Number, s.Name.Plain, s.URL, s.Minutes
	}
	out.Did = len(d.done) > 0 && !d.done[0].At.Before(d.start)
	if x.day.days != nil && !out.Did {
		state, err := x.day.days.Get(ctx, v)
		if err != nil {
			return out, err
		}
		out.Did = slices.Contains(state.Days, state.Today)
	}
	sessions, err := x.accounts.Sessions(ctx, v.User, 0)
	if len(sessions) > 0 {
		out.Seen = sessions[0].Seen
	}
	return out, err
}

// week returns the numbers of the last seven days, and how far the groups of the person are with what they read.
func (x habit) week(ctx context.Context, v access.Viewer) (out notify.Work, err error) {
	sum, said, err := x.lesson.worked(ctx, v)
	if err != nil || sum.Days == 0 {
		return out, err
	}
	out.Days, out.Sections, out.Exercises, out.Sentences = sum.Days, sum.Sections, sum.Exercises, len(said)
	if out.Next, err = x.next(ctx, v); err != nil {
		return out, err
	}
	out.Goals, err = x.goals(ctx, v)
	return out, err
}

func (x habit) goals(ctx context.Context, v access.Viewer) (out []notify.Goal, err error) {
	if x.groups == nil || !x.groups.Goals() {
		return nil, nil
	}
	r, err := request(ctx, v)
	if err != nil {
		return nil, err
	}
	in, _, err := x.groups.Mine(ctx, v)
	if err != nil {
		return nil, err
	}
	now := day.Of(time.Now().In(v.Location()))
	read := together{x.day.books, x.day.known, x.day.days}
	for _, g := range in {
		goal, err := x.groups.Goal(ctx, v, g.ID)
		if err != nil {
			return nil, err
		}
		// Only the places of the people who show them count. A goal that ended long ago is not news of this week.
		if goal.Thing.IsZero() || len(goal.People) == 0 || goal.Until != 0 && goal.Until < now-7 {
			continue
		}
		c, ok, err := read.Chapter(r, goal.Thing)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		people, sections := make([]id.ID, len(goal.People)), make([]ref.Ref, len(c.Steps))
		for i, p := range goal.People {
			people[i] = p.ID
		}
		for i, s := range c.Steps {
			sections[i] = s.Ref
		}
		marks, err := read.Read(ctx, people, sections)
		if err != nil {
			return nil, err
		}
		out = append(out, notify.Goal{Group: g.Name, Title: c.Plain, People: len(people), Read: len(marks), All: len(people) * len(sections)})
	}
	return out, nil
}
