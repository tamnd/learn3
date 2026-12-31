package group

import (
	"context"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/ref"
)

// URL is the address of the page of a group.
func URL(group id.ID) string { return "/groups/" + group.String() }

// Kinds returns the kind of a group.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Group} }

// Resolve makes cards for the groups that the viewer can see.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	var ids []id.ID
	for _, r := range refs {
		if i, ok := r.ID(); ok {
			ids = append(ids, i)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := s.list(ctx, v, "g.id {{in ids}} AND (g.door <> 'hidden' AND g.shut = 0 OR g.id IN (SELECT grp FROM group_member WHERE person = ?))", db.List(ids), v.User)
	out := make(map[ref.Ref]ref.Card, len(all))
	for _, g := range all {
		c := card(row{ID: g.ID, Name: g.Name, Owner: g.Owner.ID}, g.Owner.Handle)
		out[c.Ref] = c
	}
	return out, err
}

func card(g row, handle string) ref.Card {
	return ref.Card{Ref: ref.Of(ref.Group, g.ID), Title: g.Name, Subtitle: "@" + handle, URL: URL(g.ID), Author: g.Owner}
}

func object(tx *db.Tx, o ref.Ref) (row, error) {
	x, ok := o.ID()
	if !ok || o.Kind != ref.Group {
		return row{}, errGone
	}
	return find(tx, x)
}

// Copy returns the card and the words of a group for a report to the moderators. There is no filter for a viewer.
func (s *Service) Copy(ctx context.Context, o ref.Ref) (ref.Card, string, error) {
	var g row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		g, err = object(tx, o)
		return err
	})
	if err != nil {
		return ref.Card{}, "", err
	}
	people, err := s.opt.People.People(ctx, []id.ID{g.Owner})
	text := g.Name
	for _, more := range []string{g.About, g.Rules} {
		if more != "" {
			text += "\n\n" + more
		}
	}
	return card(g, people[g.Owner].Handle), text, err
}

// Hide takes a group off the lists, so that nobody can find or join it, or shows it again. The members keep it.
func (s *Service) Hide(tx *db.Tx, o ref.Ref, hide bool) error {
	g, err := object(tx, o)
	if err != nil || g.Shut == hide {
		return err
	}
	if _, err := tx.Exec("UPDATE group_group SET shut = ? WHERE id = ?", hide, g.ID); err != nil {
		return err
	}
	return s.event(tx, "group.changed", 0, g.ID, 0)
}

// Jobs deletes the invites that ended, each night.
func (s *Service) Jobs() []job.Job {
	return []job.Job{{Name: "group.clean", When: job.Daily(3, 50), Run: func(ctx context.Context) error {
		return s.db.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("DELETE FROM group_invite WHERE ends < ? OR uses = 0", s.now())
			return err
		})
	}}}
}

// Export writes the groups of a person with their place in them. The owner is the only other person in it.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	in, asked, err := s.Mine(ctx, access.Viewer{User: person})
	if err != nil {
		return err
	}
	type place struct {
		Group
		Joined time.Time `json:"joined,omitzero"`
		Roles  []string  `json:"roles"`
		Shows  bool      `json:"shows,omitzero"` // the group sees how far the person is
	}
	out := struct {
		Groups []place `json:"groups"`
		Asked  []Group `json:"asked"`
	}{[]place{}, asked}
	for _, g := range in {
		m, err := s.Member(ctx, access.Viewer{User: person}, g.ID, person)
		if err != nil {
			return err
		}
		goal, err := s.Goal(ctx, access.Viewer{User: person}, g.ID)
		if err != nil {
			return err
		}
		p := place{g, m.Joined, []string{}, goal.Shows}
		for _, r := range m.Roles {
			p.Roles = append(p.Roles, r.Name)
		}
		out.Groups = append(out.Groups, p)
	}
	return f.JSON("groups.json", out)
}

// Erase takes a person out of all groups. A group that they own goes to the oldest co-owner, or to the oldest member who may give roles, or to the oldest member. A group with nobody else is deleted.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	owned, err := tx.All[id.ID]("SELECT id FROM group_group WHERE owner = ?", person)
	if err != nil {
		return err
	}
	for _, g := range owned {
		next, err := heir(tx, g, person)
		if err != nil {
			return err
		}
		if next == 0 {
			err = s.drop(tx, g, person)
		} else {
			err = s.hand(tx, g, 0, next, false)
		}
		if err != nil {
			return err
		}
	}
	in, err := tx.All[id.ID]("SELECT grp FROM group_member WHERE person = ?", person)
	if err != nil {
		return err
	}
	for _, g := range in {
		if err := s.take(tx, g, person); err != nil {
			return err
		}
	}
	ruled, err := tx.All[id.ID]("SELECT DISTINCT grp FROM group_rule WHERE person = ?", person)
	if err != nil {
		return err
	}
	for _, g := range ruled {
		if err := s.unrule(tx, g, 0, person); err != nil {
			return err
		}
	}
	for _, q := range []string{
		"DELETE FROM group_ask WHERE person = ?",
		"DELETE FROM group_out WHERE person = ?",
		"DELETE FROM group_invite WHERE author = ?",
		"UPDATE group_audit SET actor = 0 WHERE actor = ?",
		"DELETE FROM group_audit WHERE person = ?",
	} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return live.End(tx, person)
}

// heir returns the member who gets a group when its owner goes, or zero.
func heir(tx *db.Tx, group, owner id.ID) (id.ID, error) {
	list, err := tx.All[id.ID](`SELECT m.person FROM group_member m WHERE m.grp = ? AND m.person <> ?
		ORDER BY m.co DESC, CASE WHEN EXISTS (SELECT 1 FROM group_member_role x JOIN group_role r ON r.id = x.role WHERE x.grp = m.grp AND x.person = m.person AND (r.rights & ?) <> 0) THEN 0 ELSE 1 END, m.id LIMIT 1`, group, owner, ManageRoles)
	if err != nil || len(list) == 0 {
		return 0, err
	}
	return list[0], nil
}

// Moderated gives the groups to the moderators of a site. A moderator can take away a group as the owner can.
type Moderated struct{ *Service }

// Remove deletes a group.
func (m Moderated) Remove(tx *db.Tx, o ref.Ref) error {
	g, err := object(tx, o)
	if err != nil {
		return err
	}
	return m.drop(tx, g.ID, 0)
}
