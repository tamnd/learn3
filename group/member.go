package group

import (
	"cmp"
	"context"
	"crypto/rand"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
)

// Role is a name for some rights that members can have, as "Assistant".
type Role struct {
	ID     id.ID  `json:"id"`
	Name   string `json:"name"`
	Place  int    `json:"place"` // a person can change the people and the roles with a lower place
	Rights Rights `json:"rights"`

	Members int `json:"members,omitzero" db:"-"` // how many have it, only in Roles
}

// Member is a person in a group.
type Member struct {
	access.Person
	Joined time.Time `json:"joined"`
	Owner  bool      `json:"owner,omitzero"`
	Co     bool      `json:"co_owner,omitzero"`
	Roles  []Role    `json:"roles"`          // the highest one first
	Under  bool      `json:"under,omitzero"` // the viewer is above this person, and can change their roles with the right for it
}

// room says whether a person can be in one more group.
func room(tx *db.Tx, person id.ID) error {
	n, err := tx.One[int]("SELECT COUNT(*) FROM group_member WHERE person = ?", person)
	if err == nil && n >= MaxJoined {
		err = errs.New(errs.Conflict, "a person is in at most %d groups", MaxJoined)
	}
	return err
}

// put makes a person a member. The caller checks that they are not one.
func (s *Service) put(tx *db.Tx, group, person, role id.ID) error {
	if n, err := tx.Exec("UPDATE group_group SET members = members + 1 WHERE id = ? AND members < ?", group, MaxMembers); err != nil {
		return err
	} else if n == 0 {
		return errs.New(errs.Conflict, "a group has at most %d members", MaxMembers)
	}
	if _, err := tx.Exec("INSERT INTO group_member (id, grp, person, co) VALUES (?, ?, ?, 0)", s.opt.IDs.Next(), group, person); err != nil {
		return err
	}
	if role != 0 {
		if _, err := tx.Exec("INSERT INTO group_member_role (grp, person, role) VALUES (?, ?, ?)", group, person, role); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM group_ask WHERE grp = ? AND person = ?", group, person); err != nil {
		return err
	}
	return live.End(tx, person)
}

// take ends the membership of a person. Their invites end too.
func (s *Service) take(tx *db.Tx, group, person id.ID) error {
	n, err := tx.Exec("DELETE FROM group_member WHERE grp = ? AND person = ?", group, person)
	if err != nil {
		return err
	}
	if n == 0 {
		return errMember
	}
	for _, q := range []string{"DELETE FROM group_member_role WHERE grp = ? AND person = ?", "DELETE FROM group_invite WHERE grp = ? AND author = ?"} {
		if _, err := tx.Exec(q, group, person); err != nil {
			return err
		}
	}
	// What a channel denies to the person stays, so that nobody gets around it with a new start.
	for _, q := range []string{"UPDATE group_rule SET allow = 0 WHERE grp = ? AND person = ?", "DELETE FROM group_rule WHERE grp = ? AND person = ? AND deny = 0"} {
		if _, err := tx.Exec(q, group, person); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE group_group SET members = members - 1 WHERE id = ?", group); err != nil {
		return err
	}
	return live.End(tx, person)
}

// Entry is what a person says when they want to be in a group.
type Entry struct {
	Code  string `json:"code,omitzero"`  // of an invite
	Words string `json:"words,omitzero"` // for the people who answer
	Agree bool   `json:"agree,omitzero"` // the person accepts the rules of the group. It is necessary when the group has some
}

// Join puts the viewer into an open group, or into any group with an invite. In a listed group without an invite, the viewer then waits for an answer, and in is false. It does nothing for a member.
func (s *Service) Join(ctx context.Context, v access.Viewer, group id.ID, e Entry) (in bool, err error) {
	if err := s.begin(ctx, v, true); err != nil {
		return false, err
	}
	if e.Words, err = clean("words", e.Words, MaxWords, false); err != nil {
		return false, err
	}
	// The blocks are of another feature, so this comes before the transaction.
	var owner id.ID
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		g, err := find(tx, group)
		owner = g.Owner
		return err
	}); err != nil {
		return false, err
	}
	blocks := false
	if owner != v.User {
		if blocks, err = s.opt.People.Blocks(ctx, v.User, owner); err != nil {
			return false, err
		}
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		g, err := find(tx, group)
		if err != nil {
			return err
		}
		me, err := stand(tx, g, v.User)
		if err != nil || me.in {
			in = me.in
			return err
		}
		var with Link
		if e.Code != "" {
			if with, err = s.link(tx, e.Code); err != nil || with.Group != group || g.Shut {
				return errLink
			}
		}
		if e.Code == "" && !g.sees() {
			return errGone
		}
		out, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM group_out WHERE grp = ? AND person = ?)", group, v.User)
		if err != nil {
			return err
		}
		if out || blocks {
			return errs.New(errs.Denied, "you cannot join this group")
		}
		if g.Rules != "" && !e.Agree {
			return errs.Field("agree", "accept the rules of the group first")
		}
		if err := room(tx, v.User); err != nil {
			return err
		}
		if e.Code == "" && g.Door != Open {
			return s.ask(tx, v.User, group, e.Words)
		}
		if e.Code != "" {
			if n, err := tx.Exec("UPDATE group_invite SET uses = uses - 1 WHERE code = ? AND uses > 0", with.Code); err != nil {
				return err
			} else if n == 0 {
				return errLink
			}
		}
		in = true
		if err := s.put(tx, group, v.User, with.Role); err != nil {
			return err
		}
		return s.event(tx, "group.joined", v.User, group, v.User)
	})
	return in, err
}

func (s *Service) ask(tx *db.Tx, person, group id.ID, words string) error {
	if n, err := tx.One[int]("SELECT COUNT(*) FROM group_ask WHERE grp = ?", group); err != nil {
		return err
	} else if n >= MaxAsks {
		return errs.New(errs.Conflict, "too many people wait for an answer of this group. Try again later")
	}
	n, err := tx.Exec("INSERT INTO group_ask (id, grp, person, words) VALUES (?, ?, ?, ?) ON CONFLICT (grp, person) DO NOTHING", s.opt.IDs.Next(), group, person, words)
	if err != nil || n == 0 {
		return err
	}
	return s.event(tx, "group.asked", person, group, person)
}

// Leave ends the membership of the viewer, or the question of a person who waits. The owner cannot leave.
func (s *Service) Leave(ctx context.Context, v access.Viewer, group id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if n, err := tx.Exec("DELETE FROM group_ask WHERE grp = ? AND person = ?", group, v.User); err != nil || n > 0 {
			return err
		}
		g, _, err := may(tx, v, group, 0)
		if err != nil {
			return err
		}
		if g.Owner == v.User {
			return errs.New(errs.Conflict, "you own this group. Give it to another member first, or delete it")
		}
		if err := s.take(tx, group, v.User); err != nil {
			return err
		}
		return s.event(tx, "group.left", v.User, group, v.User)
	})
}

// Ask is a person who waits for an answer.
type Ask struct {
	access.Person
	Words string    `json:"words,omitzero"`
	At    time.Time `json:"at"`
}

type asked struct {
	ID     id.ID
	Person id.ID
	Words  string
}

// Asks returns the people who wait, the one who waits longest first. It needs the right Accept. After is the last person of the page before, or zero.
func (s *Service) Asks(ctx context.Context, v access.Viewer, group, after id.ID) (out []Ask, next id.ID, err error) {
	var rows []asked
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, Accept); err != nil {
			return err
		}
		rows, err = tx.All[asked]("SELECT id, person, words FROM group_ask WHERE grp = ? AND id > ? ORDER BY id LIMIT ?", group, after, peopleOn+1)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	if len(rows) > peopleOn {
		rows = rows[:peopleOn]
		next = rows[peopleOn-1].ID
	}
	people, err := s.names(ctx, rows, func(a asked) id.ID { return a.Person })
	out = []Ask{}
	for _, a := range rows {
		if p, ok := people[a.Person]; ok {
			out = append(out, Ask{p, a.Words, a.ID.Time()})
		}
	}
	return out, next, err
}

func (s *Service) names[T any](ctx context.Context, rows []T, of func(T) id.ID) (map[id.ID]access.Person, error) {
	ids := make([]id.ID, len(rows))
	for i, r := range rows {
		ids[i] = of(r)
	}
	return s.opt.People.People(ctx, ids)
}

// Able returns the owner, the co-owners and the members with a role that has some rights. A right that all members have is not a reason to be in the list.
func (s *Service) Able(ctx context.Context, group id.ID, r Rights) (out []id.ID, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		out, err = tx.All[id.ID]("SELECT owner FROM group_group WHERE id = ? UNION SELECT person FROM group_member WHERE grp = ? AND co = 1 UNION SELECT m.person FROM group_member_role m JOIN group_role r ON r.id = m.role WHERE m.grp = ? AND r.rights & ? = ?", group, group, group, r, r)
		return err
	})
	return out, err
}

// Among returns the ones of some people who are members of a group, in the order of their names. Only a member can ask.
func (s *Service) Among(ctx context.Context, v access.Viewer, group id.ID, people []id.ID) (out []access.Person, err error) {
	var in []id.ID
	if err = s.db.Read(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, 0); err != nil {
			return err
		}
		in, err = tx.All[id.ID]("SELECT person FROM group_member WHERE grp = ? AND person {{in ids}}", group, db.List(people))
		return err
	}); err != nil {
		return nil, err
	}
	return s.byName(ctx, in)
}

// byName returns people in the order of their names.
func (s *Service) byName(ctx context.Context, people []id.ID) ([]access.Person, error) {
	all, err := s.opt.People.People(ctx, people)
	if err != nil {
		return nil, err
	}
	return inOrder(all, people), nil
}

func inOrder(all map[id.ID]access.Person, people []id.ID) []access.Person {
	out := make([]access.Person, len(people))
	for i, p := range people {
		out[i] = all[p]
	}
	slices.SortStableFunc(out, func(a, b access.Person) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Handle, b.Handle))
	})
	return out
}

// Together reports whether two people are members of one group.
func (s *Service) Together(ctx context.Context, a, b id.ID) (yes bool, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		yes, err = tx.One[bool]("SELECT EXISTS (SELECT 1 FROM group_member x JOIN group_member y ON y.grp = x.grp WHERE x.person = ? AND y.person = ?)", a, b)
		return err
	})
	return yes, err
}

// Mates returns the other members of the groups of a person that have at most some members, as the people whom the person perhaps knows.
func (s *Service) Mates(ctx context.Context, person id.ID, size int) (out []id.ID, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		out, err = tx.All[id.ID]("SELECT DISTINCT y.person FROM group_member x JOIN group_member y ON y.grp = x.grp WHERE x.person = ? AND y.person <> ? AND (SELECT COUNT(*) FROM group_member n WHERE n.grp = x.grp) <= ?", person, person, size)
		return err
	})
	return out, err
}

// Answer lets a person who waits into the group, or refuses them. The person can ask again. It needs the right Accept.
func (s *Service) Answer(ctx context.Context, v access.Viewer, group, person id.ID, yes bool) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, Accept); err != nil {
			return err
		}
		if n, err := tx.Exec("DELETE FROM group_ask WHERE grp = ? AND person = ?", group, person); err != nil {
			return err
		} else if n == 0 {
			return errs.New(errs.NotFound, "this person does not wait for an answer")
		}
		what := "refused"
		if yes {
			what = "accepted"
			if err := room(tx, person); err != nil {
				return err
			}
			if err := s.put(tx, group, person, 0); err != nil {
				return err
			}
			if err := s.event(tx, "group.accepted", v.User, group, person); err != nil {
				return err
			}
			if err := s.event(tx, "group.joined", person, group, person); err != nil {
				return err
			}
		}
		return s.note(tx, group, v.User, what, person, "")
	})
}

// below is for a change of another member. It gives an error when the viewer is not above them.
func below(tx *db.Tx, g row, me standing, person id.ID) (standing, error) {
	it, err := stand(tx, g, person)
	switch {
	case err != nil:
		return it, err
	case !it.in:
		return it, errMember
	case it.runs || it.top >= me.top:
		return it, errs.New(errs.Denied, "this person has the same place in the group as you, or a higher one")
	}
	return it, nil
}

// Remove takes a member out of the group. They cannot come back alone, also not with an invite, until somebody calls Return. It needs the right Remove, and a higher place than the member has. Only the owner can remove a co-owner.
func (s *Service) Remove(ctx context.Context, v access.Viewer, group, person id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		g, me, err := may(tx, v, group, Remove)
		if err != nil {
			return err
		}
		if g.Owner != v.User || person == v.User {
			if _, err := below(tx, g, me, person); err != nil {
				return err
			}
		}
		if err := s.take(tx, group, person); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO group_out (id, grp, person) VALUES (?, ?, ?) ON CONFLICT (grp, person) DO NOTHING", s.opt.IDs.Next(), group, person); err != nil {
			return err
		}
		if err := s.note(tx, group, v.User, "removed", person, ""); err != nil {
			return err
		}
		return s.event(tx, "group.left", v.User, group, person)
	})
}

// Return lets a person who was removed join again. It needs the right Remove.
func (s *Service) Return(ctx context.Context, v access.Viewer, group, person id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, Remove); err != nil {
			return err
		}
		n, err := tx.Exec("DELETE FROM group_out WHERE grp = ? AND person = ?", group, person)
		if err != nil || n == 0 {
			return err
		}
		return s.note(tx, group, v.User, "returned", person, "")
	})
}

// Out is a person who was removed.
type Out struct {
	access.Person
	At time.Time `json:"at"`
}

// Outs returns the people who were removed, the last one first. It needs the right Remove.
func (s *Service) Outs(ctx context.Context, v access.Viewer, group, before id.ID) (out []Out, next id.ID, err error) {
	if before == 0 {
		before = 1<<63 - 1
	}
	var rows []asked
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, Remove); err != nil {
			return err
		}
		rows, err = tx.All[asked]("SELECT id, person, '' AS words FROM group_out WHERE grp = ? AND id < ? ORDER BY id DESC LIMIT ?", group, before, peopleOn+1)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	if len(rows) > peopleOn {
		rows = rows[:peopleOn]
		next = rows[peopleOn-1].ID
	}
	people, err := s.names(ctx, rows, func(a asked) id.ID { return a.Person })
	out = []Out{}
	for _, a := range rows {
		if p, ok := people[a.Person]; ok {
			out = append(out, Out{p, a.ID.Time()})
		}
	}
	return out, next, err
}

type held struct {
	Person id.ID
	Role
}

// Members returns the people in a group, the one who joined first is the first one. Only members see them. After is the value of next from the page before, or zero.
func (s *Service) Members(ctx context.Context, v access.Viewer, group, after id.ID) (out []Member, next id.ID, err error) {
	return s.members(ctx, v, group, "m.id > ? ORDER BY m.id LIMIT ?", after, peopleOn+1)
}

// Member returns one member.
func (s *Service) Member(ctx context.Context, v access.Viewer, group, person id.ID) (Member, error) {
	list, _, err := s.members(ctx, v, group, "m.person = ?", person)
	if err == nil && len(list) == 0 {
		err = errMember
	}
	if err != nil {
		return Member{}, err
	}
	return list[0], nil
}

func (s *Service) members(ctx context.Context, v access.Viewer, group id.ID, where string, args ...any) (out []Member, next id.ID, err error) {
	var g row
	var me standing
	var rows []member
	roles := map[id.ID][]Role{}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		if g, me, err = may(tx, v, group, 0); err != nil {
			return err
		}
		if rows, err = tx.All[member]("SELECT m.id, m.grp, m.person, m.co FROM group_member m WHERE m.grp = ? AND "+where, append([]any{group}, args...)...); err != nil {
			return err
		}
		ids := make([]id.ID, len(rows))
		for i, m := range rows {
			ids[i] = m.Person
		}
		all, err := tx.All[held]("SELECT m.person, r.id, r.name, r.place, r.rights FROM group_member_role m JOIN group_role r ON r.id = m.role WHERE m.grp = ? AND m.person {{in ids}} ORDER BY r.place DESC, r.id", group, db.List(ids))
		for _, h := range all {
			roles[h.Person] = append(roles[h.Person], h.Role)
		}
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	if len(rows) > peopleOn {
		rows = rows[:peopleOn]
		next = rows[peopleOn-1].ID
	}
	people, err := s.names(ctx, rows, func(m member) id.ID { return m.Person })
	out = []Member{}
	for _, m := range rows {
		p, ok := people[m.Person]
		if !ok {
			continue
		}
		x := Member{Person: p, Joined: m.ID.Time(), Owner: m.Person == g.Owner, Co: m.Co, Roles: roles[m.Person]}
		if x.Roles == nil {
			x.Roles = []Role{}
		}
		top := 0
		if len(x.Roles) > 0 {
			top = x.Roles[0].Place
		}
		x.Under = !x.Owner && m.Person != v.User && (g.Owner == v.User || !m.Co && top < me.top)
		out = append(out, x)
	}
	return out, next, err
}

type count struct {
	Role id.ID
	N    int
}

// Roles returns the roles of a group, the highest one first. Only members see them.
func (s *Service) Roles(ctx context.Context, v access.Viewer, group id.ID) (out []Role, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, 0); err != nil {
			return err
		}
		if out, err = roles(tx, group); err != nil {
			return err
		}
		counts, err := tx.All[count]("SELECT role, COUNT(*) AS n FROM group_member_role WHERE grp = ? GROUP BY role", group)
		for _, c := range counts {
			if i := slices.IndexFunc(out, func(r Role) bool { return r.ID == c.Role }); i >= 0 {
				out[i].Members = c.N
			}
		}
		return err
	})
	return out, err
}

// gives returns a role that a person may give to others: it is below their own highest one, and has only rights that they have.
func gives(tx *db.Tx, me standing, group, role id.ID) (Role, error) {
	r, err := tx.One[Role]("SELECT id, name, place, rights FROM group_role WHERE grp = ? AND id = ?", group, role)
	switch {
	case errs.KindOf(err) == errs.NotFound:
		return r, errRole
	case err != nil:
		return r, err
	case r.Place >= me.top || !me.rights.Has(r.Rights):
		return r, errs.New(errs.Denied, "you can give only roles that are below your own")
	}
	return r, nil
}

// Give gives a role to a member, or takes it away. It needs the right ManageRoles, and the viewer must be above the role and above the member.
func (s *Service) Give(ctx context.Context, v access.Viewer, group, person, role id.ID, has bool) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		g, me, err := may(tx, v, group, ManageRoles)
		if err != nil {
			return err
		}
		if g.Owner != v.User && (person != v.User || !me.runs) {
			if _, err := below(tx, g, me, person); err != nil {
				return err
			}
		}
		r, err := gives(tx, me, group, role)
		if err != nil {
			return err
		}
		if in, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM group_member WHERE grp = ? AND person = ?)", group, person); err != nil {
			return err
		} else if !in {
			return errMember
		}
		q, what := "INSERT INTO group_member_role (grp, person, role) VALUES (?, ?, ?) ON CONFLICT (grp, person, role) DO NOTHING", "gave"
		if !has {
			q, what = "DELETE FROM group_member_role WHERE grp = ? AND person = ? AND role = ?", "took"
		}
		if n, err := tx.Exec(q, group, person, role); err != nil || n == 0 {
			return err
		}
		if err := s.note(tx, group, v.User, what, person, r.Name); err != nil {
			return err
		}
		return s.moved(tx, v, group, person)
	})
}

// moved tells the other features that a person has other rights now. Their invites that give a role end, because they were made with the old rights.
func (s *Service) moved(tx *db.Tx, v access.Viewer, group, person id.ID) error {
	if _, err := tx.Exec("DELETE FROM group_invite WHERE grp = ? AND author = ? AND role <> 0", group, person); err != nil {
		return err
	}
	if err := live.End(tx, person); err != nil {
		return err
	}
	return s.event(tx, "group.role", v.User, group, person)
}

// Co makes a member a co-owner, who may do everything but delete the group, give it away or make co-owners. Only the owner can do it.
func (s *Service) Co(ctx context.Context, v access.Viewer, group, person id.ID, co bool) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := owned(tx, v, group); err != nil {
			return err
		}
		if person == v.User {
			return errs.New(errs.Conflict, "you own this group already")
		}
		if n, err := tx.Exec("UPDATE group_member SET co = ? WHERE grp = ? AND person = ?", co, group, person); err != nil {
			return err
		} else if n == 0 {
			return errMember
		}
		what := "co"
		if !co {
			what = "not_co"
		}
		if err := s.note(tx, group, v.User, what, person, ""); err != nil {
			return err
		}
		return s.moved(tx, v, group, person)
	})
}

// Hand gives the group to another member. The viewer, who was the owner, is then a co-owner.
func (s *Service) Hand(ctx context.Context, v access.Viewer, group, person id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := owned(tx, v, group); err != nil {
			return err
		}
		if person == v.User {
			return errs.New(errs.Conflict, "you own this group already")
		}
		if n, err := tx.One[int]("SELECT COUNT(*) FROM group_group WHERE owner = ?", person); err != nil {
			return err
		} else if n >= MaxOwned {
			return errs.New(errs.Conflict, "a person has at most %d groups of their own", MaxOwned)
		}
		return s.hand(tx, group, v.User, person, true)
	})
}

func (s *Service) hand(tx *db.Tx, group, from, to id.ID, stays bool) error {
	if n, err := tx.Exec("UPDATE group_member SET co = 0 WHERE grp = ? AND person = ?", group, to); err != nil {
		return err
	} else if n == 0 {
		return errMember
	}
	if _, err := tx.Exec("UPDATE group_group SET owner = ? WHERE id = ?", to, group); err != nil {
		return err
	}
	if stays {
		if _, err := tx.Exec("UPDATE group_member SET co = 1 WHERE grp = ? AND person = ?", group, from); err != nil {
			return err
		}
	}
	if err := s.note(tx, group, from, "owner", to, ""); err != nil {
		return err
	}
	return s.event(tx, "group.owner", from, group, to)
}

// Link is an invite: an address that lets people into a group.
type Link struct {
	Code   string    `json:"code"`
	Group  id.ID     `json:"group" db:"grp"`
	Author id.ID     `json:"author"`
	Role   id.ID     `json:"role,omitzero"` // the role that the new member gets
	Uses   int       `json:"uses"`          // how many people can still use it
	Made   time.Time `json:"made"`
	Ends   time.Time `json:"ends"`
}

// The limits of a new invite.
const (
	MaxUses = 1000
	MaxDays = 90
)

var errLink = errs.New(errs.NotFound, "this invite does not work any more. Ask for a new one")

// Pass is a new invite.
type Pass struct {
	Uses int   `json:"uses,omitzero"` // 1 when zero
	Days int   `json:"days,omitzero"` // 7 when zero
	Role id.ID `json:"role,omitzero"` // the role that the new members get. It needs the right to give it
}

// Invite makes an invite. It needs the right Invite.
func (s *Service) Invite(ctx context.Context, v access.Viewer, group id.ID, p Pass) (l Link, err error) {
	if err := s.begin(ctx, v, true); err != nil {
		return l, err
	}
	if p.Uses == 0 {
		p.Uses = 1
	}
	if p.Days == 0 {
		p.Days = 7
	}
	if p.Uses < 0 || p.Uses > MaxUses {
		return l, errs.Field("uses", "an invite is for 1 to %d people", MaxUses)
	}
	if p.Days < 0 || p.Days > MaxDays {
		return l, errs.Field("days", "an invite works for 1 to %d days", MaxDays)
	}
	now := s.now()
	l = Link{Code: strings.ToLower(rand.Text()), Group: group, Author: v.User, Role: p.Role, Uses: p.Uses, Made: now, Ends: now.AddDate(0, 0, p.Days)}
	return l, s.db.Write(ctx, func(tx *db.Tx) error {
		_, me, err := may(tx, v, group, Invite)
		if err != nil {
			return err
		}
		name := ""
		if p.Role != 0 {
			if !me.rights.Has(ManageRoles) {
				return errRight
			}
			r, err := gives(tx, me, group, p.Role)
			if err != nil {
				return err
			}
			name = r.Name
		}
		if _, err := tx.Exec("DELETE FROM group_invite WHERE grp = ? AND (ends < ? OR uses = 0)", group, now); err != nil {
			return err
		}
		if n, err := tx.One[int]("SELECT COUNT(*) FROM group_invite WHERE grp = ?", group); err != nil {
			return err
		} else if n >= MaxInvites {
			return errs.New(errs.Conflict, "a group has at most %d invites at the same time. End one first", MaxInvites)
		}
		if _, err := tx.Exec("INSERT INTO group_invite (code, grp, author, role, uses, made, ends) VALUES (?, ?, ?, ?, ?, ?, ?)", l.Code, group, l.Author, l.Role, l.Uses, l.Made, l.Ends); err != nil {
			return err
		}
		return s.note(tx, group, v.User, "invited", 0, name)
	})
}

// link returns an invite that still works.
func (s *Service) link(tx *db.Tx, code string) (Link, error) {
	l, err := tx.One[Link]("SELECT code, grp, author, role, uses, made, ends FROM group_invite WHERE code = ? AND uses > 0 AND ends > ?", strings.ToLower(strings.TrimSpace(code)), s.now())
	if errs.KindOf(err) == errs.NotFound {
		err = errLink
	}
	return l, err
}

// Invites returns the invites of a group that still work, the newest one first. A member with the right Invite sees their own, and a member with the right ManageRoles sees all.
func (s *Service) Invites(ctx context.Context, v access.Viewer, group id.ID) (out []Link, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		_, me, err := may(tx, v, group, Invite)
		if err != nil {
			return err
		}
		out, err = tx.All[Link]("SELECT code, grp, author, role, uses, made, ends FROM group_invite WHERE grp = ? AND uses > 0 AND ends > ? ORDER BY made DESC, code", group, s.now())
		if !me.rights.Has(ManageRoles) {
			out = slices.DeleteFunc(out, func(l Link) bool { return l.Author != v.User })
		}
		return err
	})
	return out, err
}

// EndInvite makes an invite useless.
func (s *Service) EndInvite(ctx context.Context, v access.Viewer, group id.ID, code string) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, me, err := may(tx, v, group, 0)
		if err != nil {
			return err
		}
		n, err := tx.Exec("DELETE FROM group_invite WHERE grp = ? AND code = ? AND (author = ? OR ? = 1)", group, code, v.User, me.rights.Has(ManageRoles))
		if err == nil && n == 0 {
			err = errLink
		}
		return err
	})
}

// Invitation is what a person sees who has the address of an invite.
type Invitation struct {
	Link  Link
	Group Group
	Aim   Aim           // what the group reads together, or nothing
	By    access.Person // who made the invite
}

// Look returns what an invite shows, also to a visitor. A group that is hidden from everybody else is there too, because the invite shows it.
func (s *Service) Look(ctx context.Context, v access.Viewer, code string) (i Invitation, err error) {
	var l Link
	var all []Group
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		if l, err = s.link(tx, code); err != nil {
			return err
		}
		r, err := find(tx, l.Group)
		if err != nil || r.Shut {
			return errLink
		}
		if all, err = show(tx, v, []row{r}); err != nil {
			return err
		}
		i.Aim, err = aim(tx, l.Group)
		return err
	})
	if err == nil {
		err = s.people(ctx, all)
	}
	if err != nil {
		return Invitation{}, err
	}
	people, err := s.opt.People.People(ctx, []id.ID{l.Author})
	i.Link, i.Group, i.By = l, all[0], people[l.Author]
	return i, err
}

// Own returns an invite of the viewer that gives no role and still works for more than one person and for more than a day. When there is none, it makes one with the pass.
func (s *Service) Own(ctx context.Context, v access.Viewer, group id.ID, p Pass) (Link, error) {
	list, err := s.Invites(ctx, v, group)
	if err != nil {
		return Link{}, err
	}
	later := s.now().AddDate(0, 0, 1)
	for _, l := range list {
		if l.Author == v.User && l.Role == 0 && l.Uses > 1 && l.Ends.After(later) {
			return l, nil
		}
	}
	return s.Invite(ctx, v, group, p)
}
