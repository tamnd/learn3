package group

import (
	"context"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// The limits of the roles.
const (
	MaxRoles    = 30 // of one group
	MaxRoleName = 40 // characters
)

// Used returns the rights that have an effect in this program. A page shows only these.
func (s *Service) Used() Rights {
	r := Invite | Accept | Remove | ManageRoles
	for _, k := range s.opt.Kinds {
		r |= k.Rights&inside&^View | ManageChannels
	}
	return r
}

// Each returns the rights of the set one by one.
func (r Rights) Each() []Rights {
	out := make([]Rights, 0, bits.OnesCount32(uint32(r)))
	for ; r != 0; r &= r - 1 {
		out = append(out, r&-r)
	}
	return out
}

func roles(tx *db.Tx, group id.ID) ([]Role, error) {
	return tx.All[Role]("SELECT id, name, place, rights FROM group_role WHERE grp = ? ORDER BY place DESC, id", group)
}

// order gives the roles of a group new places, so that the first one in the list is the highest.
func order(tx *db.Tx, list []Role) error {
	for i, r := range list {
		if place := 10 * (len(list) - i); place != r.Place {
			if _, err := tx.Exec("UPDATE group_role SET place = ? WHERE id = ?", place, r.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) cleanRole(tx *db.Tx, group, role id.ID, name string) (string, error) {
	name, err := clean("name", name, MaxRoleName, false)
	if err != nil {
		return "", err
	}
	if name == "" {
		return "", errs.Field("name", "the name is empty")
	}
	if taken, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM group_role WHERE grp = ? AND name = ? AND id <> ?)", group, name, role); err != nil {
		return "", err
	} else if taken {
		return "", errs.Field("name", "the group has a role with this name already")
	}
	return name, nil
}

var errGive = errs.Field("rights", "you can give only rights that you have")

// NewRole is a role that does not exist yet.
type NewRole struct {
	Name   string `json:"name"`
	Rights Rights `json:"rights"`
}

// MakeRole adds a role below all others. It needs the right ManageRoles and each right that the role gets.
func (s *Service) MakeRole(ctx context.Context, v access.Viewer, group id.ID, d NewRole) (r Role, err error) {
	if err := s.begin(ctx, v, true); err != nil {
		return r, err
	}
	r = Role{ID: s.opt.IDs.Next(), Rights: d.Rights & All}
	return r, s.db.Write(ctx, func(tx *db.Tx) error {
		_, me, err := may(tx, v, group, ManageRoles)
		if err != nil {
			return err
		}
		if r.Name, err = s.cleanRole(tx, group, 0, d.Name); err != nil {
			return err
		}
		if !me.rights.Has(r.Rights) {
			return errGive
		}
		list, err := roles(tx, group)
		if err != nil {
			return err
		}
		if len(list) >= MaxRoles {
			return errs.New(errs.Conflict, "a group has at most %d roles", MaxRoles)
		}
		if _, err := tx.Exec("INSERT INTO group_role (id, grp, name, place, rights) VALUES (?, ?, ?, 0, ?)", r.ID, group, r.Name, r.Rights); err != nil {
			return err
		}
		if err := order(tx, append(list, r)); err != nil {
			return err
		}
		r.Place = 10
		return s.altered(tx, v, group, "role_made", r.Name)
	})
}

// altered writes a change of the roles into the record and tells the other features.
func (s *Service) altered(tx *db.Tx, v access.Viewer, group id.ID, what, name string) error {
	if err := s.note(tx, group, v.User, what, 0, name); err != nil {
		return err
	}
	return s.event(tx, "group.changed", v.User, group, 0)
}

// ender ends the invites that give a role and that people with one of some roles made. Their rights are other ones now.
func ender(tx *db.Tx, group id.ID, changed ...id.ID) error {
	_, err := tx.Exec("DELETE FROM group_invite WHERE grp = ? AND role <> 0 AND author IN (SELECT person FROM group_member_role WHERE grp = ? AND role {{in ids}})", group, group, db.List(changed))
	return err
}

// Move says where a role goes in the order.
type Move string

// The moves. Each one is a single step.
const (
	Up   Move = "up"
	Down Move = "down"
)

// RoleChange has the new values of a role. A nil or empty value does not change.
type RoleChange struct {
	Name   *string `json:"name,omitzero"`
	Rights *Rights `json:"rights,omitzero"`
	Move   Move    `json:"move,omitzero"`
}

// lower returns the roles of a group and the index of one that is below the viewer.
func lower(tx *db.Tx, v access.Viewer, group, role id.ID) (list []Role, i int, me standing, err error) {
	if _, me, err = may(tx, v, group, ManageRoles); err != nil {
		return nil, 0, me, err
	}
	if list, err = roles(tx, group); err != nil {
		return nil, 0, me, err
	}
	if i = slices.IndexFunc(list, func(r Role) bool { return r.ID == role }); i < 0 {
		return nil, 0, me, errRole
	}
	if list[i].Place >= me.top {
		return nil, 0, me, errs.New(errs.Denied, "you can change only roles that are below your own")
	}
	return list, i, me, nil
}

// ChangeRole changes the name, the rights or the place of a role. It needs the right ManageRoles, and the role must be below the highest one of the viewer. The viewer can give and take only rights that they have.
func (s *Service) ChangeRole(ctx context.Context, v access.Viewer, group, role id.ID, c RoleChange) (r Role, err error) {
	if err := s.begin(ctx, v, true); err != nil {
		return r, err
	}
	return r, s.db.Write(ctx, func(tx *db.Tx) error {
		list, i, me, err := lower(tx, v, group, role)
		if err != nil {
			return err
		}
		r = list[i]
		if c.Name != nil {
			if r.Name, err = s.cleanRole(tx, group, role, *c.Name); err != nil {
				return err
			}
		}
		if c.Rights != nil {
			if !me.rights.Has((r.Rights ^ *c.Rights) & All) {
				return errGive
			}
			r.Rights = *c.Rights & All
		}
		changed := []id.ID{role}
		if c.Move != "" {
			to := i + 1
			switch c.Move {
			case Up:
				to = i - 1
			case Down:
			default:
				return errs.Field("move", "a role goes up or down")
			}
			if to < 0 || to == len(list) || list[to].Place >= me.top {
				return errs.New(errs.Conflict, "this role cannot go further")
			}
			changed = append(changed, list[to].ID)
			list[i], list[to] = list[to], list[i]
			if err := order(tx, list); err != nil {
				return err
			}
			r.Place = 10 * (len(list) - to)
		}
		if _, err := tx.Exec("UPDATE group_role SET name = ?, rights = ? WHERE id = ?", r.Name, r.Rights, role); err != nil {
			return err
		}
		if err := ender(tx, group, changed...); err != nil {
			return err
		}
		return s.altered(tx, v, group, "role_changed", r.Name)
	})
}

// DeleteRole takes a role from all people who have it, and deletes it. It needs the same as ChangeRole.
func (s *Service) DeleteRole(ctx context.Context, v access.Viewer, group, role id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		list, i, _, err := lower(tx, v, group, role)
		if err != nil {
			return err
		}
		if err := ender(tx, group, role); err != nil {
			return err
		}
		for _, q := range []string{"DELETE FROM group_invite WHERE grp = ? AND role = ?", "DELETE FROM group_member_role WHERE grp = ? AND role = ?", "DELETE FROM group_role WHERE grp = ? AND id = ?"} {
			if _, err := tx.Exec(q, group, role); err != nil {
				return err
			}
		}
		if err := s.unrule(tx, group, role, 0); err != nil {
			return err
		}
		return s.altered(tx, v, group, "role_deleted", list[i].Name)
	})
}

// SetRights sets what each member may do without a role. Each member always sees the group, and nobody gets the right ManageRoles in this way. It needs the right ManageRoles and each right that changes.
func (s *Service) SetRights(ctx context.Context, v access.Viewer, group id.ID, r Rights) error {
	if err := s.begin(ctx, v, true); err != nil {
		return err
	}
	r = r&All | View
	if r.Has(ManageRoles) {
		return errs.Field("rights", "only a role can have the right to change roles")
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		g, me, err := may(tx, v, group, ManageRoles)
		if err != nil {
			return err
		}
		if !me.rights.Has(g.Rights ^ r) {
			return errGive
		}
		if g.Rights == r {
			return nil
		}
		if _, err := tx.Exec("UPDATE group_group SET rights = ? WHERE id = ?", r, group); err != nil {
			return err
		}
		return s.altered(tx, v, group, "rights", "")
	})
}

// Source says where a right of a person comes from.
type Source string

// The sources.
const (
	FromOwner Source = "owner"
	FromCo    Source = "co-owner"
	FromAll   Source = "members" // each member has it
	FromRoles Source = "roles"
	Nothing   Source = "nothing" // the person does not have it

	ChannelAll    Source = "channel"        // the rule of the channel for everybody decides
	ChannelRoles  Source = "channel-roles"  // the rules of the channel for the roles of the person decide
	ChannelPerson Source = "channel-person" // the rule of the channel for this person decides
	Unseen        Source = "unseen"         // the person cannot see the channel
)

// Reason is one right of a person, with the reason for it.
type Reason struct {
	Right string   `json:"right"` // its name, as in Rights.Names
	Has   bool     `json:"has"`
	From  Source   `json:"from"`
	Roles []string `json:"roles,omitzero"` // the names of the roles that decide
}

// Explain tells what a member may do in the group and why. Each member can ask this about themselves, and a member with the right ManageRoles about everybody.
func (s *Service) Explain(ctx context.Context, v access.Viewer, group, person id.ID) (out []Reason, err error) {
	need := ManageRoles
	if person == v.User {
		need = 0
	}
	var g row
	var it standing
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		if g, _, err = may(tx, v, group, need); err != nil {
			return err
		}
		if it, err = stand(tx, g, person); err == nil && !it.in {
			err = errMember
		}
		return err
	}); err != nil {
		return nil, err
	}
	return g.explain(it, person, s.Used(), nil), nil
}

// ExplainIn is Explain for one channel. The person must be a member.
func (s *Service) ExplainIn(ctx context.Context, v access.Viewer, ch, person id.ID) (out []Reason, err error) {
	need := ManageRoles
	if person == v.User {
		need = 0
	}
	var x seen
	var it standing
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		if x, err = manages(tx, v, ch, need); err != nil {
			return err
		}
		if it, err = stand(tx, x.g, person); err == nil && !it.in {
			err = errMember
		}
		return err
	}); err != nil {
		return nil, err
	}
	used := View
	for _, k := range s.opt.Kinds {
		if k.Name == x.c.Kind {
			used |= k.Rights & inside
		}
	}
	return x.g.explain(it, person, used, x.rules), nil
}

// explain gives a reason for each right of a member. With rules it is about the channel that has them.
func (g row) explain(it standing, person id.ID, used Rights, rules []Rule) (out []Reason) {
	unseen := false
	for _, r := range used.Each() {
		x := trace(r, g.Rights, it.roles, person, rules)
		switch {
		case g.Owner == person:
			x = Reason{Right: x.Right, Has: true, From: FromOwner}
		case it.runs:
			x = Reason{Right: x.Right, Has: true, From: FromCo}
		case unseen:
			x = Reason{Right: x.Right, From: Unseen}
		}
		// View is the first right.
		unseen = unseen || r == View && !x.Has
		out = append(out, x)
	}
	return out
}

// Acts returns the values that Act.What can have.
func Acts() []string {
	return []string{"changed", "refused", "accepted", "removed", "returned", "gave", "took", "co", "not_co", "owner", "invited", "role_made", "role_changed", "role_deleted", "rights", "channel_made", "channel_changed", "channel_deleted", "channel_rules"}
}

// Act is something that a person did who runs a group.
type Act struct {
	ID     id.ID          `json:"id"`
	At     time.Time      `json:"at"`
	Actor  *access.Person `json:"actor,omitzero"` // nil when the account does not exist any more
	What   string         `json:"what"`
	Person *access.Person `json:"person,omitzero"` // whom it is about
	Name   string         `json:"name,omitzero"`   // of a role or a channel
	Closed bool           `json:"closed,omitzero"` // the channel was closed, so its name is not in the record
}

type act struct {
	ID     id.ID
	Actor  id.ID
	What   string
	Person id.ID
	Name   string
}

// Record returns what the people who run a group did, the last thing first. It needs the right ManageRoles. Before is the value of next from the page before, or zero.
func (s *Service) Record(ctx context.Context, v access.Viewer, group, before id.ID) (out []Act, next id.ID, err error) {
	if before == 0 {
		before = 1<<63 - 1
	}
	var rows []act
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		if _, _, err := may(tx, v, group, ManageRoles); err != nil {
			return err
		}
		rows, err = tx.All[act]("SELECT id, actor, what, person, name FROM group_audit WHERE grp = ? AND id < ? ORDER BY id DESC LIMIT "+strconv.Itoa(peopleOn+1), group, before)
		return err
	}); err != nil {
		return nil, 0, err
	}
	if len(rows) > peopleOn {
		rows = rows[:peopleOn]
		next = rows[peopleOn-1].ID
	}
	var ids []id.ID
	for _, a := range rows {
		ids = append(ids, a.Actor, a.Person)
	}
	slices.Sort(ids)
	people, err := s.opt.People.People(ctx, slices.DeleteFunc(slices.Compact(ids), func(x id.ID) bool { return x == 0 }))
	one := func(x id.ID) *access.Person {
		if p, ok := people[x]; ok {
			return &p
		}
		return nil
	}
	out = []Act{}
	for _, a := range rows {
		out = append(out, Act{a.ID, a.ID.Time(), one(a.Actor), a.What, one(a.Person), a.Name, a.Name == "" && strings.HasPrefix(a.What, "channel_")})
	}
	return out, next, err
}
