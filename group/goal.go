package group

import (
	"context"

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

// aim returns what a group reads together, or nothing.
func aim(tx *db.Tx, group id.ID) (a Aim, err error) {
	list, err := tx.All[Aim]("SELECT thing, until FROM group_goal WHERE grp = ?", group)
	if len(list) > 0 {
		a = list[0]
	}
	return a, err
}

// Goal returns the goal of a group for a member.
func (s *Service) Goal(ctx context.Context, v access.Viewer, group id.ID) (g Goal, err error) {
	var shown []id.ID
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, 0); err != nil {
			return err
		}
		var err error
		if g.Aim, err = aim(tx, group); err != nil {
			return err
		}
		if g.Shows, err = tx.One[bool]("SELECT shown FROM group_member WHERE grp = ? AND person = ?", group, v.User); err != nil {
			return err
		}
		shown, err = tx.All[id.ID]("SELECT person FROM group_member WHERE grp = ? AND shown = 1 ORDER BY id LIMIT ?", group, MaxShown)
		return err
	}); err != nil {
		return g, err
	}
	me, err := s.opt.People.People(ctx, []id.ID{v.User})
	if err != nil {
		return g, err
	}
	g.Me = me[v.User]
	g.People, err = s.byName(ctx, shown)
	return g, err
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
