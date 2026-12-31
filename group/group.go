// Package group has groups of people who study together: who is in, how people come in, and who may do what.
//
// A group is a space of the package access, so a feature can share a text with the members of a group and does not have to know this package. Give Service.Spaces to the feature with the accounts, and each viewer has the spaces of their groups. The package has no messages.
//
// The owner of a group may do everything, and so may the co-owners. Each other member has the rights of all members and the rights of their roles.
package group

import (
	"cmp"
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// The limits.
const (
	MaxName    = 60   // characters
	MaxAbout   = 500  // characters
	MaxRules   = 2000 // characters
	MaxWords   = 300  // characters, of a person who asks to join
	MaxMembers = 10000
	MaxAsks    = 1000 // people who wait for an answer
	MaxOwned   = 20   // groups of one owner
	MaxJoined  = 80   // groups of one person
	MaxInvites = 100  // links of one group that still work

	pageSize = 30
	peopleOn = 50 // a page with people
)

// Door says who can see a group and how people come in.
type Door string

// The doors.
const (
	Open   Door = "open"   // everybody can read it and join
	Listed Door = "listed" // everybody can see its name and ask to join
	Hidden Door = "hidden" // only the members know of it, and people come in with an invite
)

// Doors returns the doors, the most open one first.
func Doors() []Door { return []Door{Open, Listed, Hidden} }

// Options has what the service needs from the program.
type Options struct {
	// People has the names and the blocks. It is necessary.
	People access.People

	// MayWrite returns an error for a person whom a moderator of the site stopped. Without it, everybody may write.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Kinds has the kinds of channels that the program can fill. Without one, a group has no channels.
	Kinds []Kind

	// Shift gives all texts of a channel another audience. The service calls it in the transaction that opens, closes or deletes the channel. After a deletion the audience is empty, and only the author of a text can still read it.
	Shift func(tx *db.Tx, channel id.ID, to access.Audience) error

	// Goal returns the first page of the chapter of a section, which stands for the chapter in the goal of a group. The error has the kind NotFound when there is no such section. Without it, a group has no goal.
	Goal func(ctx context.Context, section ref.Ref) (ref.Ref, error)

	// Pace is the speed of a person. Each change uses 1. The default is 30 in a minute, and 60 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	// Now is the clock.
	Now func() time.Time
}

// Service has all actions on groups.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil {
		return nil, errs.New(errs.Internal, "group: the options need People")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 30, Burst: 60}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{d, opt}, nil
}

// Name returns "group".
func (s *Service) Name() string { return "group" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

var (
	errSignIn  = errs.New(errs.SignIn, "sign in to use groups")
	errGone    = errs.New(errs.NotFound, "this group does not exist, or you cannot see it")
	errMember  = errs.New(errs.NotFound, "this person is not in the group")
	errRight   = errs.New(errs.Denied, "you do not have the right to do this in the group")
	errRole    = errs.New(errs.NotFound, "this role does not exist")
	errChannel = errs.New(errs.NotFound, "this channel does not exist, or you cannot see it")
	errOwner   = errs.New(errs.Denied, "only the owner of the group can do this")
)

// Group is a group as a viewer sees it.
type Group struct {
	ID       id.ID         `json:"id"`
	Name     string        `json:"name"`
	About    string        `json:"about,omitzero"`
	Rules    string        `json:"rules,omitzero"`
	Door     Door          `json:"door"`
	Template Template      `json:"template"`
	Owner    access.Person `json:"owner"`
	Members  int           `json:"members"` // how many are in it
	Made     time.Time     `json:"made"`
	Shut     bool          `json:"shut,omitzero"` // a moderator of the site hid it

	Member    bool   `json:"member,omitzero"`    // the viewer is in it
	Runs      bool   `json:"runs,omitzero"`      // the viewer is the owner or a co-owner
	Mine      bool   `json:"mine,omitzero"`      // the viewer is the owner
	Asked     bool   `json:"asked,omitzero"`     // the viewer waits for an answer
	Rights    Rights `json:"rights,omitzero"`    // of the viewer
	Everybody Rights `json:"everybody,omitzero"` // of each member without a role, for a member
	Waiting   int    `json:"waiting,omitzero"`   // the people who wait, for a viewer who may answer them
}

// Reads reports whether the viewer can read what is in the group.
func (g Group) Reads() bool { return g.Member || g.Door == Open && !g.Shut }

type row struct {
	ID       id.ID
	Owner    id.ID
	Name     string
	About    string
	Rules    string
	Door     Door
	Template Template
	Rights   Rights
	Members  int
	Shut     bool
}

const columns = "g.id, g.owner, g.name, g.about, g.rules, g.door, g.template, g.rights, g.members, g.shut"

// member is a person in a group.
type member struct {
	ID     id.ID
	Grp    id.ID
	Person id.ID
	Co     bool
}

// standing is what one person is in one group.
type standing struct {
	in     bool
	since  id.ID // the row of the member, so the moment when the person joined
	runs   bool  // the owner or a co-owner
	rights Rights
	top    int    // the highest place of the roles. A person who runs the group is above all places
	roles  []Role // the highest one first. Not for a person who runs the group
}

const above = 1 << 30

func find(tx *db.Tx, group id.ID) (row, error) {
	g, err := tx.One[row]("SELECT "+columns+" FROM group_group g WHERE g.id = ?", group)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return g, err
}

func stand(tx *db.Tx, g row, person id.ID) (standing, error) {
	if person == 0 {
		return standing{}, nil
	}
	in, err := tx.All[member]("SELECT id, grp, person, co FROM group_member WHERE grp = ? AND person = ?", g.ID, person)
	if err != nil || len(in) == 0 {
		return standing{}, err
	}
	if g.Owner == person || in[0].Co {
		return standing{in: true, since: in[0].ID, runs: true, rights: All, top: above}, nil
	}
	roles, err := tx.All[Role]("SELECT r.id, r.name, r.place, r.rights FROM group_role r JOIN group_member_role m ON m.role = r.id WHERE m.grp = ? AND m.person = ? ORDER BY r.place DESC, r.id", g.ID, person)
	out := standing{in: true, since: in[0].ID, rights: g.Rights, roles: roles}
	for _, r := range roles {
		out.rights |= r.Rights
		out.top = max(out.top, r.Place)
	}
	return out, err
}

// sees reports whether somebody who is not in the group can see it.
func (g row) sees() bool { return g.Door != Hidden && !g.Shut }

// enter returns a group with the standing of the viewer. A group that the viewer cannot see gives errGone.
func enter(tx *db.Tx, v access.Viewer, group id.ID) (row, standing, error) {
	g, err := find(tx, group)
	if err != nil {
		return g, standing{}, err
	}
	me, err := stand(tx, g, v.User)
	if err == nil && !me.in && !g.sees() {
		err = errGone
	}
	return g, me, err
}

// may is enter for a member who needs some rights.
func may(tx *db.Tx, v access.Viewer, group id.ID, need Rights) (row, standing, error) {
	if !v.SignedIn() {
		return row{}, standing{}, errSignIn
	}
	g, me, err := enter(tx, v, group)
	if err == nil && (!me.in || !me.rights.Has(need)) {
		err = errRight
	}
	return g, me, err
}

// runs is enter for the owner and the co-owners.
func runs(tx *db.Tx, v access.Viewer, group id.ID) (row, error) {
	g, me, err := may(tx, v, group, 0)
	if err == nil && !me.runs {
		err = errOwner
	}
	return g, err
}

// owned is enter for the owner alone.
func owned(tx *db.Tx, v access.Viewer, group id.ID) (row, error) {
	g, _, err := may(tx, v, group, 0)
	if err == nil && g.Owner != v.User {
		err = errOwner
	}
	return g, err
}

// show makes rows ready for a viewer. The owners have only their ids, and people adds the rest after the transaction, because the accounts need one of their own.
func show(tx *db.Tx, v access.Viewer, rows []row) ([]Group, error) {
	out := []Group{}
	for _, g := range rows {
		me, err := stand(tx, g, v.User)
		if err != nil {
			return nil, err
		}
		x := Group{
			ID: g.ID, Name: g.Name, About: g.About, Rules: g.Rules, Door: g.Door, Template: g.Template, Owner: access.Person{ID: g.Owner}, Members: g.Members, Made: g.ID.Time(), Shut: g.Shut,
			Member: me.in, Runs: me.runs, Mine: me.in && g.Owner == v.User, Rights: me.rights,
		}
		if !me.in && v.SignedIn() {
			if x.Asked, err = tx.One[bool]("SELECT EXISTS (SELECT 1 FROM group_ask WHERE grp = ? AND person = ?)", g.ID, v.User); err != nil {
				return nil, err
			}
		}
		if me.in {
			x.Everybody = g.Rights
		}
		if me.rights.Has(Accept) {
			if x.Waiting, err = tx.One[int]("SELECT COUNT(*) FROM group_ask WHERE grp = ?", g.ID); err != nil {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// people puts the names of the owners into groups that come from show.
func (s *Service) people(ctx context.Context, groups []Group) error {
	owners := make([]id.ID, len(groups))
	for i, g := range groups {
		owners[i] = g.Owner.ID
	}
	slices.Sort(owners)
	people, err := s.opt.People.People(ctx, slices.Compact(owners))
	for i := range groups {
		groups[i].Owner = people[groups[i].Owner.ID]
	}
	return err
}

// Get returns a group that the viewer can see.
func (s *Service) Get(ctx context.Context, v access.Viewer, group id.ID) (g Group, err error) {
	var all []Group
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		r, _, err := enter(tx, v, group)
		if err == nil {
			all, err = show(tx, v, []row{r})
		}
		return err
	}); err != nil {
		return g, err
	}
	err = s.people(ctx, all)
	return all[0], err
}

func (s *Service) list(ctx context.Context, v access.Viewer, query string, args ...any) (out []Group, err error) {
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err := tx.All[row]("SELECT "+columns+" FROM group_group g WHERE "+query, args...)
		if err == nil {
			out, err = show(tx, v, rows)
		}
		return err
	}); err != nil {
		return nil, err
	}
	return out, s.people(ctx, out)
}

// Mine returns the groups of the viewer in the order of their names, and then the groups that did not answer yet.
func (s *Service) Mine(ctx context.Context, v access.Viewer) (in, asked []Group, err error) {
	if !v.SignedIn() {
		return nil, nil, errSignIn
	}
	if in, err = s.list(ctx, v, "g.id IN (SELECT grp FROM group_member WHERE person = ?) ORDER BY LOWER(g.name), g.id", v.User); err != nil {
		return nil, nil, err
	}
	asked, err = s.list(ctx, v, "g.id IN (SELECT grp FROM group_ask WHERE person = ?) AND g.door <> 'hidden' AND g.shut = 0 ORDER BY LOWER(g.name), g.id", v.User)
	return in, asked, err
}

// Page is a part of a list. Next is the value for before in the next call, and it is zero at the end.
type Page struct {
	Groups []Group
	Next   id.ID
}

// Public returns the groups that everybody can see and that the viewer is not in, the newest one first.
func (s *Service) Public(ctx context.Context, v access.Viewer, before id.ID) (p Page, err error) {
	if before == 0 {
		before = 1<<63 - 1
	}
	p.Groups, err = s.list(ctx, v, "g.door <> 'hidden' AND g.shut = 0 AND g.id < ? AND g.id NOT IN (SELECT grp FROM group_member WHERE person = ?) ORDER BY g.id DESC LIMIT ?", before, v.User, pageSize+1)
	if len(p.Groups) > pageSize {
		p.Groups = p.Groups[:pageSize]
		p.Next = p.Groups[pageSize-1].ID
	}
	return p, err
}

// Spaces returns the spaces of a person: the groups that they are in, and the closed channels that they can see. Give it to account.Options.Spaces.
func (s *Service) Spaces(ctx context.Context, person id.ID) (out []id.ID, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		out, err = tx.All[id.ID]("SELECT grp FROM group_member WHERE person = ? ORDER BY grp", person)
		if err != nil || len(out) == 0 {
			return err
		}
		more, err := closed(tx, person)
		out = append(out, more...)
		return err
	})
	return out, err
}

// Draft is a new group.
type Draft struct {
	Name     string   `json:"name"`
	About    string   `json:"about,omitzero"`
	Template Template `json:"template,omitzero"` // Circle when it is empty

	// Names has other names for the roles and the channels of the templates, by the English ones. The pages use it for the language of the person.
	Names map[string]string `json:"-"`
}

// Create makes a group with the viewer as its owner.
func (s *Service) Create(ctx context.Context, v access.Viewer, d Draft) (Group, error) {
	if err := s.begin(ctx, v, true); err != nil {
		return Group{}, err
	}
	name, err := cleanName(d.Name)
	if err != nil {
		return Group{}, err
	}
	about, err := clean("about", d.About, MaxAbout, false)
	if err != nil {
		return Group{}, err
	}
	if d.Template == "" {
		d.Template = Circle
	}
	t, ok := starts[d.Template]
	if !ok {
		return Group{}, errs.Field("template", "the template is circle, class or community")
	}
	g := s.opt.IDs.Next()
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if n, err := tx.One[int]("SELECT COUNT(*) FROM group_group WHERE owner = ?", v.User); err != nil {
			return err
		} else if n >= MaxOwned {
			return errs.New(errs.Conflict, "a person has at most %d groups of their own", MaxOwned)
		}
		if err := room(tx, v.User); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO group_group (id, owner, name, about, rules, door, template, rights, members, shut) VALUES (?, ?, ?, ?, '', ?, ?, ?, 0, 0)", g, v.User, name, about, t.door, d.Template, t.rights); err != nil {
			return err
		}
		var roles []id.ID
		for _, r := range t.roles {
			r.ID = s.opt.IDs.Next()
			roles = append(roles, r.ID)
			if _, err := tx.Exec("INSERT INTO group_role (id, grp, name, place, rights) VALUES (?, ?, ?, ?, ?)", r.ID, g, cmp.Or(d.Names[r.Name], r.Name), r.Place, r.Rights); err != nil {
				return err
			}
		}
		if err := s.open(tx, g, t.first, roles, d.Names); err != nil {
			return err
		}
		if err := s.put(tx, g, v.User, 0); err != nil {
			return err
		}
		return s.event(tx, "group.made", v.User, g, v.User)
	})
	if err != nil {
		return Group{}, err
	}
	return s.Get(ctx, v, g)
}

// begin has the checks before each change.
func (s *Service) begin(ctx context.Context, v access.Viewer, writes bool) error {
	if !v.SignedIn() {
		return errSignIn
	}
	if writes && s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return err
		}
	}
	return s.opt.Pace.Person(v.User, 1)
}

// event writes an event that the members can read. About is the person whom it is about, or zero.
func (s *Service) event(tx *db.Tx, kind string, actor, group, about id.ID) error {
	return event.Append(tx, event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.Group, group), Author: about, Audience: access.In(group), At: s.now()}, nil)
}

// note writes what a person who runs the group did.
func (s *Service) note(tx *db.Tx, group, actor id.ID, what string, person id.ID, name string) error {
	_, err := tx.Exec("INSERT INTO group_audit (id, grp, actor, what, person, name) VALUES (?, ?, ?, ?, ?, ?)", s.opt.IDs.Next(), group, actor, what, person, name)
	return err
}

// clean checks a text and makes it one line, or lines without empty ones at both ends.
func clean(field, text string, limit int, lines bool) (string, error) {
	text = strings.Map(func(r rune) rune {
		// Characters that change the direction of the text could make one name look like another.
		if unicode.IsControl(r) && !unicode.IsSpace(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\r' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
	if lines {
		text = strings.TrimSpace(text)
	} else {
		text = strings.Join(strings.Fields(text), " ")
	}
	if utf8.RuneCountInString(text) > limit {
		return "", errs.Field(field, "this text has at most %d characters", limit)
	}
	return text, nil
}

func cleanName(name string) (string, error) {
	name, err := clean("name", name, MaxName, false)
	if err == nil && name == "" {
		err = errs.Field("name", "the name is empty")
	}
	return name, err
}

// Change has the new values of a group. A nil value does not change.
type Change struct {
	Name  *string `json:"name,omitzero"`
	About *string `json:"about,omitzero"`
	Rules *string `json:"rules,omitzero"`
	Door  *Door   `json:"door,omitzero"`
}

// Change changes a group. The owner and the co-owners can do it.
func (s *Service) Change(ctx context.Context, v access.Viewer, group id.ID, c Change) (Group, error) {
	if err := s.begin(ctx, v, true); err != nil {
		return Group{}, err
	}
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		g, err := runs(tx, v, group)
		if err != nil {
			return err
		}
		if c.Name != nil {
			if g.Name, err = cleanName(*c.Name); err != nil {
				return err
			}
		}
		if c.About != nil {
			if g.About, err = clean("about", *c.About, MaxAbout, false); err != nil {
				return err
			}
		}
		if c.Rules != nil {
			if g.Rules, err = clean("rules", *c.Rules, MaxRules, true); err != nil {
				return err
			}
		}
		if c.Door != nil {
			if g.Door = *c.Door; !slices.Contains(Doors(), g.Door) {
				return errs.Field("door", "a group is open, listed or hidden")
			}
		}
		if _, err := tx.Exec("UPDATE group_group SET name = ?, about = ?, rules = ?, door = ? WHERE id = ?", g.Name, g.About, g.Rules, g.Door, group); err != nil {
			return err
		}
		if err := s.note(tx, group, v.User, "changed", 0, ""); err != nil {
			return err
		}
		return s.event(tx, "group.changed", v.User, group, 0)
	})
	if err != nil {
		return Group{}, err
	}
	return s.Get(ctx, v, group)
}

// Delete deletes a group for all its members. Only the owner can do it. The event group.deleted tells the features that have texts in it.
func (s *Service) Delete(ctx context.Context, v access.Viewer, group id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := owned(tx, v, group); err != nil {
			return err
		}
		return s.drop(tx, group, v.User)
	})
}

// drop deletes a group with all rows about it.
func (s *Service) drop(tx *db.Tx, group, actor id.ID) error {
	if err := live.EndSpace(tx, group); err != nil {
		return err
	}
	all, err := channels(tx, group)
	if err != nil {
		return err
	}
	for _, c := range all {
		if err := s.dropChannel(tx, c); err != nil {
			return err
		}
		if err := s.channelEvent(tx, c, actor, "deleted"); err != nil {
			return err
		}
	}
	for _, t := range []string{"group_member", "group_role", "group_member_role", "group_ask", "group_out", "group_invite", "group_audit", "group_goal"} {
		if _, err := tx.Exec("DELETE FROM "+t+" WHERE grp = ?", group); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM group_group WHERE id = ?", group); err != nil {
		return err
	}
	return s.event(tx, "group.deleted", actor, group, 0)
}
