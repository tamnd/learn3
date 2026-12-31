package group

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// MaxAhead is how many days ahead a goal can be.
const MaxAhead = 366

// MaxShown is how many people a goal shows, the ones who joined first.
const MaxShown = 50

// Aim is what a group wants to read together.
type Aim struct {
	Thing ref.Ref `json:"thing,omitzero"` // a section stands for its chapter
	Until day.Day `json:"until,omitzero"` // the day when they want to be at its end, or zero
}

// Goal is the aim of a group with the members who let the group see how far they are. A group without an aim can have such members too.
type Goal struct {
	Aim
	Shows  bool            `json:"shows"`  // the viewer is one of the people
	People []access.Person `json:"people"` // in the order of their names
	Me     access.Person   `json:"-"`      // the viewer, who always sees their own place
}

// Goal returns the goal of a group for a member.
func (s *Service) Goal(ctx context.Context, v access.Viewer, group id.ID) (g Goal, err error) {
	var shown []id.ID
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, 0); err != nil {
			return err
		}
		list, err := tx.All[Aim]("SELECT thing, until FROM group_goal WHERE grp = ?", group)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			g.Aim = list[0]
		}
		if g.Shows, err = tx.One[bool]("SELECT shown FROM group_member WHERE grp = ? AND person = ?", group, v.User); err != nil {
			return err
		}
		shown, err = tx.All[id.ID]("SELECT person FROM group_member WHERE grp = ? AND shown = 1 ORDER BY id LIMIT ?", group, MaxShown)
		return err
	}); err != nil {
		return g, err
	}
	people, err := s.opt.People.People(ctx, append(shown, v.User))
	if err != nil {
		return g, err
	}
	g.Me, g.People = people[v.User], []access.Person{}
	for _, p := range shown {
		g.People = append(g.People, people[p])
	}
	slices.SortStableFunc(g.People, func(a, b access.Person) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Handle, b.Handle))
	})
	return g, nil
}

// Goals reports whether a group can have a goal.
func (s *Service) Goals() bool { return s.opt.Goal != nil }

// SetGoal sets what the group reads together, in place of what was there. It needs the right EditPlan.
func (s *Service) SetGoal(ctx context.Context, v access.Viewer, group id.ID, a Aim) error {
	if err := s.begin(ctx, v, true); err != nil {
		return err
	}
	if !s.Goals() {
		return errs.New(errs.NotFound, "this site has no books for a goal")
	}
	if a.Thing.IsZero() {
		return errs.Field("thing", "choose a chapter")
	}
	if today := day.Of(s.now().In(v.Location())); a.Until != 0 && (a.Until < today || a.Until > today+MaxAhead) {
		return errs.Field("until", "choose a day from today to one year ahead")
	}
	// The books are of another feature, so this comes before the transaction.
	thing, err := s.opt.Goal(ctx, a.Thing)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, EditPlan); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO group_goal (grp, thing, until) VALUES (?, ?, ?) ON CONFLICT (grp) DO UPDATE SET thing = excluded.thing, until = excluded.until", group, thing, a.Until)
		return err
	})
}

// EndGoal takes the goal away. It needs the right EditPlan.
func (s *Service) EndGoal(ctx context.Context, v access.Viewer, group id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, EditPlan); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM group_goal WHERE grp = ?", group)
		return err
	})
}

// ShowPlace says whether the other members see how far the viewer is in the chapter and on which days they worked. Nobody sees it before the person says so, and it ends when they leave the group.
func (s *Service) ShowPlace(ctx context.Context, v access.Viewer, group id.ID, show bool) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, 0); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE group_member SET shown = ? WHERE grp = ? AND person = ?", show, group, v.User)
		return err
	})
}
