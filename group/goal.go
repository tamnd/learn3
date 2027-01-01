package group

import (
	"context"
	"slices"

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

// Sight is what one group of a person reads, without the places of the others.
type Sight struct {
	Aim
	Group id.ID
	Name  string // of the group
	Shows bool   // the person lets the group see how far they are
}

// Sights returns what each group of the viewer reads. A group without an aim is not in it.
func (s *Service) Sights(ctx context.Context, v access.Viewer) (out []Sight, err error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		type line struct {
			Grp   id.ID
			Name  string
			Shown bool
			Thing ref.Ref
			Until day.Day
		}
		list, err := tx.All[line]("SELECT a.grp, g.name, m.shown, a.thing, a.until FROM group_member m JOIN group_goal a ON a.grp = m.grp JOIN group_group g ON g.id = m.grp WHERE m.person = ? ORDER BY a.grp", v.User)
		out = make([]Sight, len(list))
		for i, l := range list {
			out[i] = Sight{Aim{l.Thing, l.Until}, l.Grp, l.Name, l.Shown}
		}
		return err
	})
	return out, err
}

// maxFaces is how many members of a group a list shows, the ones who joined first.
const maxFaces = 5

// Faces returns some members of each group, in the order of their names. A group that the viewer is not in has none.
func (s *Service) Faces(ctx context.Context, v access.Viewer, groups []id.ID) (map[id.ID][]access.Person, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	first, all := map[id.ID][]id.ID{}, []id.ID{}
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		clear(first)
		all = all[:0]
		for _, g := range groups {
			list, err := tx.All[id.ID]("SELECT person FROM group_member WHERE grp = ? AND EXISTS (SELECT 1 FROM group_member WHERE grp = ? AND person = ?) ORDER BY id LIMIT ?", g, g, v.User, maxFaces)
			if err != nil {
				return err
			}
			first[g], all = list, append(all, list...)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	slices.Sort(all)
	people, err := s.opt.People.People(ctx, slices.Compact(all))
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID][]access.Person, len(first))
	for g, list := range first {
		out[g] = inOrder(people, list)
	}
	return out, nil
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
