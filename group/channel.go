package group

import (
	"cmp"
	"context"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/ref"
)

// The limits of the channels.
const (
	MaxChannels = 50 // of one group
	MaxPeople   = 50 // with a rule of their own in one channel
)

// Kind is a kind of channel. The program gives the kinds to the service, because another feature fills the channels.
type Kind struct {
	Name   string // as "chat"
	Rights Rights // the ones that do something in a channel of this kind
}

// inside has the rights that a channel can change. The other ones are for the whole group.
const inside = SeeProgress<<1 - 1

// Channel is a part of a group, as one viewer sees it.
type Channel struct {
	ID      id.ID  `json:"id"`
	Group   id.ID  `json:"group"`
	Name    string `json:"name"`
	About   string `json:"about,omitzero"`
	Kind    string `json:"kind"`
	Heading string `json:"heading,omitzero"` // channels with the same heading stand together
	Closed  bool   `json:"closed,omitzero"`  // some members cannot see it
	Rights  Rights `json:"rights"`           // of the viewer in this channel
	Since   id.ID  `json:"-"`                // the id of the moment when the viewer joined the group, zero for a person who is not in it
	Members int    `json:"-"`                // how many people the group has
}

// Audience is for a text in the channel that each person may read who sees the channel.
func (c Channel) Audience() access.Audience {
	if c.Closed {
		return access.In(c.ID)
	}
	return access.In(c.Group)
}

type channel struct {
	ID      id.ID
	Grp     id.ID
	Name    string
	About   string
	Kind    string
	Heading string
	Place   int
	Own     bool
}

func (c channel) show(r Rights, since id.ID, members int) Channel {
	return Channel{ID: c.ID, Group: c.Grp, Name: c.Name, About: c.About, Kind: c.Kind, Heading: c.Heading, Closed: c.Own, Rights: r, Since: since, Members: members}
}

const channelColumns = "id, grp, name, about, kind, heading, place, own"

// Rule changes some rights in one channel for a role, for a person, or for everybody when both are zero.
type Rule struct {
	Role   id.ID  `json:"role,omitzero"`
	Person id.ID  `json:"person,omitzero"`
	Allow  Rights `json:"allow"`
	Deny   Rights `json:"deny"`
}

func (r Rule) everybody() bool { return r.Role == 0 && r.Person == 0 }

func hasRole(roles []Role, role id.ID) bool {
	return role != 0 && slices.ContainsFunc(roles, func(r Role) bool { return r.ID == role })
}

// Effective returns what a member may do in a channel who does not run the group. All has the rights of each member. The rule for everybody comes first, then the rules for the roles together, and the rule for the person is the last one. When two roles disagree, the one that allows wins. A person who cannot see a channel can do nothing in it.
func Effective(all Rights, roles []Role, person id.ID, rules []Rule) Rights {
	var every, some, one Rule
	for _, r := range rules {
		switch {
		case r.everybody():
			every = r
		case r.Person != 0 && r.Person == person:
			one = r
		case r.Person == 0 && hasRole(roles, r.Role):
			some.Allow |= r.Allow
			some.Deny |= r.Deny
		}
	}
	for _, r := range roles {
		all |= r.Rights
	}
	for _, r := range []Rule{every, some, one} {
		all = all&^(r.Deny&inside) | r.Allow&inside
	}
	if !all.Has(View) {
		return 0
	}
	return all
}

// trace is Effective for a single right, with the reason for the answer.
func trace(right, all Rights, roles []Role, person id.ID, rules []Rule) Reason {
	out := Reason{Right: right.Names()[0], From: Nothing}
	names := func(which func(Role) bool) (list []string) {
		for _, r := range roles {
			if which(r) {
				list = append(list, r.Name)
			}
		}
		return list
	}
	if all.Has(right) {
		out.Has, out.From = true, FromAll
	} else if by := names(func(r Role) bool { return r.Rights.Has(right) }); by != nil {
		out.Has, out.From, out.Roles = true, FromRoles, by
	}
	if !inside.Has(right) {
		return out
	}
	set := func(has bool, from Source, by []string) { out.Has, out.From, out.Roles = has, from, by }
	for _, r := range rules {
		if r.everybody() && (r.Allow | r.Deny).Has(right) {
			set(r.Allow.Has(right), ChannelAll, nil)
		}
	}
	rule := func(of func(Rule) Rights) []string {
		return names(func(x Role) bool {
			return slices.ContainsFunc(rules, func(r Rule) bool { return r.Person == 0 && r.Role == x.ID && of(r).Has(right) })
		})
	}
	if by := rule(func(r Rule) Rights { return r.Allow }); by != nil {
		set(true, ChannelRoles, by)
	} else if by := rule(func(r Rule) Rights { return r.Deny }); by != nil {
		set(false, ChannelRoles, by)
	}
	for _, r := range rules {
		if r.Person != 0 && r.Person == person && (r.Allow | r.Deny).Has(right) {
			set(r.Allow.Has(right), ChannelPerson, nil)
		}
	}
	return out
}

// inChannel returns what somebody may do in a channel.
func (g row) inChannel(it standing, person id.ID, c channel, rules []Rule) Rights {
	switch {
	case it.runs:
		return All
	case it.in:
		return Effective(g.Rights, it.roles, person, rules)
	case g.Door == Open && !g.Shut && !c.Own:
		return View | History
	}
	return 0
}

type rule struct {
	Channel id.ID
	Rule
}

// rulesOf returns the rules of all channels of a group.
func rulesOf(tx *db.Tx, group id.ID) (map[id.ID][]Rule, error) {
	all, err := tx.All[rule]("SELECT channel, role, person, allow, deny FROM group_rule WHERE grp = ? ORDER BY channel, person, role", group)
	out := map[id.ID][]Rule{}
	for _, r := range all {
		out[r.Channel] = append(out[r.Channel], r.Rule)
	}
	return out, err
}

func channels(tx *db.Tx, group id.ID) ([]channel, error) {
	return tx.All[channel]("SELECT "+channelColumns+" FROM group_channel WHERE grp = ? ORDER BY place, id", group)
}

// seen is what a viewer sees of one channel.
type seen struct {
	person id.ID // the viewer
	g      row
	me     standing
	c      channel
	rules  []Rule
	rights Rights
}

// look returns a channel. One that the viewer cannot see gives errChannel.
func look(tx *db.Tx, v access.Viewer, ch id.ID) (x seen, err error) {
	x.person = v.User
	if x.c, err = tx.One[channel]("SELECT "+channelColumns+" FROM group_channel WHERE id = ?", ch); err != nil {
		if errs.KindOf(err) == errs.NotFound {
			err = errChannel
		}
		return x, err
	}
	if x.g, x.me, err = enter(tx, v, x.c.Grp); err != nil {
		if errs.KindOf(err) == errs.NotFound {
			err = errChannel
		}
		return x, err
	}
	rules, err := tx.All[rule]("SELECT channel, role, person, allow, deny FROM group_rule WHERE channel = ? ORDER BY person, role", ch)
	if err != nil {
		return x, err
	}
	for _, r := range rules {
		x.rules = append(x.rules, r.Rule)
	}
	if x.rights = x.g.inChannel(x.me, v.User, x.c, x.rules); !x.rights.Has(View) {
		err = errChannel
	}
	return x, err
}

// manages is look for a member who needs a right of the whole group.
func manages(tx *db.Tx, v access.Viewer, ch id.ID, need Rights) (seen, error) {
	x, err := look(tx, v, ch)
	if err == nil && (!x.me.in || !x.me.rights.Has(need)) {
		err = errRight
	}
	return x, err
}

// Channels returns the channels of a group that the viewer can see. The ones without a heading come first, and then each heading with its channels.
func (s *Service) Channels(ctx context.Context, v access.Viewer, group id.ID) (out []Channel, err error) {
	out = []Channel{}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		g, me, err := enter(tx, v, group)
		if err != nil {
			return err
		}
		all, err := channels(tx, group)
		if err != nil {
			return err
		}
		rules, err := rulesOf(tx, group)
		for _, c := range all {
			if r := g.inChannel(me, v.User, c, rules[c.ID]); r.Has(View) {
				out = append(out, c.show(r, me.since, g.Members))
			}
		}
		return err
	})
	heads := []string{""}
	for _, c := range out {
		if !slices.Contains(heads, c.Heading) {
			heads = append(heads, c.Heading)
		}
	}
	slices.SortStableFunc(out, func(a, b Channel) int { return slices.Index(heads, a.Heading) - slices.Index(heads, b.Heading) })
	return out, err
}

// Channel returns one channel that the viewer can see. A feature that fills a channel asks this before it shows or changes something.
func (s *Service) Channel(ctx context.Context, v access.Viewer, ch id.ID) (c Channel, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		x, err := look(tx, v, ch)
		if err == nil {
			c = x.c.show(x.rights, x.me.since, x.g.Members)
		}
		return err
	})
	return c, err
}

// Can says whether the viewer may do something in a group or in a channel. The action is the name of a right, as "start-topic".
func (s *Service) Can(ctx context.Context, v access.Viewer, a access.Action, space id.ID) (yes bool, err error) {
	need, err := ParseRights([]string{string(a)})
	if err != nil {
		return false, errs.Wrap(errs.Internal, err, "group: the action %q", a)
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		x, err := look(tx, v, space)
		if err == nil {
			yes = x.rights.Has(need)
			return nil
		}
		if errs.KindOf(err) != errs.NotFound {
			return err
		}
		_, me, err := enter(tx, v, space)
		if errs.KindOf(err) == errs.NotFound {
			return nil
		}
		yes = me.in && me.rights.Has(need)
		return err
	})
	return yes, err
}

// NewChannel is a channel that does not exist yet.
type NewChannel struct {
	Name    string `json:"name"`
	About   string `json:"about,omitzero"`
	Kind    string `json:"kind"`
	Heading string `json:"heading,omitzero"`
	Rules   []Rule `json:"rules,omitzero"` // the first rules. They need the same as SetRules
}

func (s *Service) cleanChannel(name, about, heading string) (string, string, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return "", "", "", err
	}
	if about, err = clean("about", about, MaxAbout, false); err != nil {
		return "", "", "", err
	}
	heading, err = clean("heading", heading, MaxName, false)
	return name, about, heading, err
}

func (s *Service) has(kind string) bool {
	return slices.ContainsFunc(s.opt.Kinds, func(k Kind) bool { return k.Name == kind })
}

// HasChannels reports whether this program has at least one kind of channel.
func (s *Service) HasChannels() bool { return len(s.opt.Kinds) > 0 }

// Offers returns the kinds of channels that a person can make here.
func (s *Service) Offers() []Kind { return slices.Clone(s.opt.Kinds) }

// open makes the first channels of a new group.
func (s *Service) open(tx *db.Tx, group id.ID, list []first, roles []id.ID, names map[string]string) error {
	for i, f := range list {
		if !s.has(f.kind) {
			continue
		}
		c := channel{ID: s.opt.IDs.Next(), Grp: group, Name: cmp.Or(names[f.name], f.name), Kind: f.kind, Place: i + 1}
		if err := addChannel(tx, c); err != nil {
			return err
		}
		if !f.quiet {
			continue
		}
		const words = Write | StartTopic
		if err := addRule(tx, c, Rule{Deny: words}); err != nil {
			return err
		}
		for _, r := range roles {
			if err := addRule(tx, c, Rule{Role: r, Allow: words}); err != nil {
				return err
			}
		}
	}
	return nil
}

func addRule(tx *db.Tx, c channel, r Rule) error {
	_, err := tx.Exec("INSERT INTO group_rule (channel, grp, role, person, allow, deny) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (channel, role, person) DO UPDATE SET allow = excluded.allow, deny = excluded.deny",
		c.ID, c.Grp, r.Role, r.Person, r.Allow, r.Deny)
	return err
}

// MakeChannel makes a channel and puts it below the others. It needs the right ManageChannels.
func (s *Service) MakeChannel(ctx context.Context, v access.Viewer, group id.ID, d NewChannel) (Channel, error) {
	if err := s.begin(ctx, v, true); err != nil {
		return Channel{}, err
	}
	c := channel{ID: s.opt.IDs.Next(), Grp: group, Kind: d.Kind}
	var err error
	if c.Name, c.About, c.Heading, err = s.cleanChannel(d.Name, d.About, d.Heading); err != nil {
		return Channel{}, err
	}
	if !s.has(d.Kind) {
		return Channel{}, errs.Field("kind", "this site does not have this kind of channel")
	}
	if err := s.db.Write(ctx, func(tx *db.Tx) error {
		g, me, err := may(tx, v, group, ManageChannels)
		if err != nil {
			return err
		}
		all, err := channels(tx, group)
		if err != nil {
			return err
		}
		if len(all) >= MaxChannels {
			return errs.New(errs.Conflict, "a group has at most %d channels", MaxChannels)
		}
		if len(all) > 0 {
			c.Place = all[len(all)-1].Place
		}
		c.Place++
		if err := addChannel(tx, c); err != nil {
			return err
		}
		if len(d.Rules) > 0 {
			x := seen{person: v.User, g: g, me: me, c: c, rights: me.rights}
			if _, err := s.rule(tx, &x, d.Rules); err != nil {
				return err
			}
			c = x.c
		}
		return s.channelled(tx, v, c, "made")
	}); err != nil {
		return Channel{}, err
	}
	return s.Channel(ctx, v, c.ID)
}

func addChannel(tx *db.Tx, c channel) error {
	_, err := tx.Exec("INSERT INTO group_channel ("+channelColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?)", c.ID, c.Grp, c.Name, c.About, c.Kind, c.Heading, c.Place, c.Own)
	return err
}

// channelled writes a change of a channel into the record and tells the other features. The name of a closed channel does not go into the record, because not everybody who reads the record sees this channel.
func (s *Service) channelled(tx *db.Tx, v access.Viewer, c channel, what string) error {
	name := c.Name
	if c.Own {
		name = ""
	}
	if err := s.note(tx, c.Grp, v.User, "channel_"+what, 0, name); err != nil {
		return err
	}
	return s.channelEvent(tx, c, v.User, what)
}

func (s *Service) channelEvent(tx *db.Tx, c channel, actor id.ID, what string) error {
	return event.Append(tx, event.Event{Kind: "channel." + what, Actor: actor, Object: ref.Of(ref.Channel, c.ID), About: []ref.Ref{ref.Of(ref.Group, c.Grp)}, Audience: c.show(0, 0, 0).Audience(), At: s.now()}, nil)
}

// ChannelChange has the new values of a channel. A nil or empty value does not change.
type ChannelChange struct {
	Name    *string `json:"name,omitzero"`
	About   *string `json:"about,omitzero"`
	Heading *string `json:"heading,omitzero"`
	Move    Move    `json:"move,omitzero"` // one step between the channels with the same heading
}

// ChangeChannel changes the words or the place of a channel. It needs the right ManageChannels.
func (s *Service) ChangeChannel(ctx context.Context, v access.Viewer, ch id.ID, d ChannelChange) (Channel, error) {
	if err := s.begin(ctx, v, true); err != nil {
		return Channel{}, err
	}
	if err := s.db.Write(ctx, func(tx *db.Tx) error {
		x, err := manages(tx, v, ch, ManageChannels)
		if err != nil {
			return err
		}
		c := x.c
		for _, f := range []struct{ to, from *string }{{&c.Name, d.Name}, {&c.About, d.About}, {&c.Heading, d.Heading}} {
			if f.from != nil {
				*f.to = *f.from
			}
		}
		if c.Name, c.About, c.Heading, err = s.cleanChannel(c.Name, c.About, c.Heading); err != nil {
			return err
		}
		if d.Move != "" {
			if err := moveChannel(tx, x, &c, d.Move); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE group_channel SET name = ?, about = ?, heading = ?, place = ? WHERE id = ?", c.Name, c.About, c.Heading, c.Place, ch); err != nil {
			return err
		}
		return s.channelled(tx, v, c, "changed")
	}); err != nil {
		return Channel{}, err
	}
	return s.Channel(ctx, v, ch)
}

// moveChannel changes the places of a channel and of the next one that the viewer sees under the same heading.
func moveChannel(tx *db.Tx, x seen, c *channel, to Move) error {
	if to != Up && to != Down {
		return errs.Field("move", "a channel goes up or down")
	}
	all, err := channels(tx, c.Grp)
	if err != nil {
		return err
	}
	rules, err := rulesOf(tx, c.Grp)
	if err != nil {
		return err
	}
	if to == Up {
		slices.Reverse(all)
	}
	i := slices.IndexFunc(all, func(o channel) bool { return o.ID == c.ID })
	for _, o := range all[i+1:] {
		if o.Heading == c.Heading && x.g.inChannel(x.me, x.person, o, rules[o.ID]).Has(View) {
			c.Place, o.Place = o.Place, c.Place
			_, err := tx.Exec("UPDATE group_channel SET place = ? WHERE id = ?", o.Place, o.ID)
			return err
		}
	}
	return errs.New(errs.Conflict, "this channel cannot go further")
}

// DeleteChannel deletes a channel. It needs the right ManageChannels. The event channel.deleted tells the feature that has the texts.
func (s *Service) DeleteChannel(ctx context.Context, v access.Viewer, ch id.ID) error {
	if err := s.begin(ctx, v, false); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		x, err := manages(tx, v, ch, ManageChannels)
		if err != nil {
			return err
		}
		if err := s.dropChannel(tx, x.c); err != nil {
			return err
		}
		return s.channelled(tx, v, x.c, "deleted")
	})
}

func (s *Service) dropChannel(tx *db.Tx, c channel) error {
	for _, q := range []string{"DELETE FROM group_rule WHERE channel = ?", "DELETE FROM group_channel WHERE id = ?"} {
		if _, err := tx.Exec(q, c.ID); err != nil {
			return err
		}
	}
	return s.shift(tx, c.ID, access.Audience{})
}

func (s *Service) shift(tx *db.Tx, ch id.ID, to access.Audience) error {
	if s.opt.Shift == nil {
		return nil
	}
	return s.opt.Shift(tx, ch, to)
}

// Rules returns the rules of a channel. It needs the right ManageRoles.
func (s *Service) Rules(ctx context.Context, v access.Viewer, ch id.ID) (out []Rule, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		x, err := manages(tx, v, ch, ManageRoles)
		out = x.rules
		return err
	})
	if err != nil {
		return nil, err
	}
	return append([]Rule{}, out...), nil
}

// Ruled is a person with a rule of their own in a channel.
type Ruled struct {
	access.Person
	Rule   Rule
	Member bool // false for a person who left. Their rule refuses something, and it is there again when they come back
}

// Ruled returns the people with a rule of their own in a channel. It needs the right ManageRoles.
func (s *Service) Ruled(ctx context.Context, v access.Viewer, ch id.ID) (out []Ruled, err error) {
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		out = nil
		x, err := manages(tx, v, ch, ManageRoles)
		if err != nil {
			return err
		}
		var ids []id.ID
		for _, r := range x.rules {
			if r.Person != 0 {
				ids, out = append(ids, r.Person), append(out, Ruled{Rule: r})
			}
		}
		in, err := tx.All[id.ID]("SELECT person FROM group_member WHERE grp = ? AND person {{in ids}}", x.c.Grp, db.List(ids))
		for i, r := range out {
			out[i].Member = slices.Contains(in, r.Rule.Person)
		}
		return err
	}); err != nil {
		return nil, err
	}
	people, err := s.names(ctx, out, func(r Ruled) id.ID { return r.Rule.Person })
	list := out[:0]
	for _, r := range out {
		if p, ok := people[r.Rule.Person]; ok {
			r.Person = p
			list = append(list, r)
		}
	}
	return list, err
}

// SetRules sets some rules of a channel together. A rule without rights goes away, and the rules for others stay. It needs the right ManageRoles. The viewer can change only rights that they have in this channel, for everybody, for roles up to their own and for people below them, and cannot take anything from their own highest role.
func (s *Service) SetRules(ctx context.Context, v access.Viewer, ch id.ID, rules []Rule) error {
	if err := s.begin(ctx, v, true); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		x, err := manages(tx, v, ch, ManageRoles)
		if err != nil {
			return err
		}
		if changed, err := s.rule(tx, &x, rules); err != nil || !changed {
			return err
		}
		return s.channelled(tx, v, x.c, "rules")
	})
}

// rule puts some rules into a channel, and reports whether one of them was new.
func (s *Service) rule(tx *db.Tx, x *seen, rules []Rule) (done bool, err error) {
	if !x.me.rights.Has(ManageRoles) {
		return false, errRight
	}
	views := false
	for _, r := range rules {
		if !inside.Has(r.Allow|r.Deny) || r.Role != 0 && r.Person != 0 {
			return false, errs.Field("rules", "a channel cannot have this rule")
		}
		if r.Allow&r.Deny != 0 {
			return false, errs.Field("rules", "a rule cannot allow and refuse the same right")
		}
		i := slices.IndexFunc(x.rules, func(o Rule) bool { return o.Role == r.Role && o.Person == r.Person })
		old := Rule{Role: r.Role, Person: r.Person}
		if i >= 0 {
			old = x.rules[i]
		}
		if old == r {
			continue
		}
		done = true
		changed := (old.Allow ^ r.Allow) | (old.Deny ^ r.Deny)
		if !x.rights.Has(changed) {
			return false, errGive
		}
		views = views || changed.Has(View)
		if err := subject(tx, x, old, r); err != nil {
			return false, err
		}
		if i >= 0 {
			x.rules = slices.Delete(x.rules, i, i+1)
		}
		if r.Allow|r.Deny == 0 {
			if _, err := tx.Exec("DELETE FROM group_rule WHERE channel = ? AND role = ? AND person = ?", x.c.ID, r.Role, r.Person); err != nil {
				return false, err
			}
			continue
		}
		x.rules = append(x.rules, r)
		if err := addRule(tx, x.c, r); err != nil {
			return false, err
		}
	}
	people := 0
	for _, r := range x.rules {
		if r.Person != 0 {
			people++
		}
	}
	if people > MaxPeople {
		return false, errs.New(errs.Conflict, "a channel has rules for at most %d people. Use a role", MaxPeople)
	}
	if !x.g.inChannel(x.me, x.person, x.c, x.rules).Has(View) {
		return false, errs.New(errs.Conflict, "you could not see the channel yourself after this change. Let one of your roles see it")
	}
	if !views {
		return done, nil
	}
	return done, s.settle(tx, &x.c, x.rules)
}

// subject checks that the viewer may change a rule for this role or person.
func subject(tx *db.Tx, x *seen, old, r Rule) error {
	switch {
	case r.Person != 0:
		it, err := stand(tx, x.g, r.Person)
		if err != nil {
			return err
		}
		if x.me.runs && it.runs {
			if r.Allow|r.Deny == 0 {
				return nil
			}
			return errs.Field("rules", "the owner and the co-owners can do everything in each channel")
		}
		_, err = below(tx, x.g, x.me, r.Person)
		// A rule for a person who left can only go away.
		if errs.KindOf(err) == errs.NotFound && r.Allow|r.Deny == 0 {
			return nil
		}
		return err
	case r.Role != 0:
		role, err := tx.One[Role]("SELECT id, name, place, rights FROM group_role WHERE grp = ? AND id = ?", x.c.Grp, r.Role)
		if errs.KindOf(err) == errs.NotFound {
			return errRole
		}
		if err != nil {
			return err
		}
		takes := r.Deny&^old.Deny | old.Allow&^r.Allow
		if role.Place > x.me.top || role.Place == x.me.top && takes != 0 {
			return errs.New(errs.Denied, "you can change only roles that are below your own")
		}
	}
	return nil
}

// settle finds out whether a channel is closed after a change of who can see it. The texts then go to the other space in the same transaction, and the open streams end, because the people in the space are other ones now.
func (s *Service) settle(tx *db.Tx, c *channel, rules []Rule) error {
	own := slices.ContainsFunc(rules, func(r Rule) bool { return r.Deny.Has(View) })
	if !own && !c.Own {
		return nil
	}
	if own != c.Own {
		c.Own = own
		if _, err := tx.Exec("UPDATE group_channel SET own = ? WHERE id = ?", own, c.ID); err != nil {
			return err
		}
		if err := s.shift(tx, c.ID, c.show(0, 0, 0).Audience()); err != nil {
			return err
		}
	}
	return live.EndSpace(tx, c.Grp)
}

// unrule deletes the rules for a role or a person and settles the channels that had one.
func (s *Service) unrule(tx *db.Tx, group, role, person id.ID) error {
	had, err := tx.All[id.ID]("DELETE FROM group_rule WHERE grp = ? AND role = ? AND person = ? RETURNING channel", group, role, person)
	if err != nil || len(had) == 0 {
		return err
	}
	all, err := channels(tx, group)
	if err != nil {
		return err
	}
	rules, err := rulesOf(tx, group)
	if err != nil {
		return err
	}
	for _, c := range all {
		if slices.Contains(had, c.ID) {
			if err := s.settle(tx, &c, rules[c.ID]); err != nil {
				return err
			}
		}
	}
	return nil
}

type door struct {
	Channel id.ID
	Owner   id.ID
	Co      bool
	Rule
}

// closed returns the closed channels that a person can see, in all their groups.
func closed(tx *db.Tx, person id.ID) (out []id.ID, err error) {
	all, err := tx.All[door](`SELECT c.id AS channel, g.owner, m.co, COALESCE(r.role, 0) AS role, COALESCE(r.person, 0) AS person, COALESCE(r.allow, 0) AS allow, COALESCE(r.deny, 0) AS deny
		FROM group_member m JOIN group_group g ON g.id = m.grp JOIN group_channel c ON c.grp = m.grp AND c.own = 1
		LEFT JOIN group_rule r ON r.channel = c.id AND (r.person = m.person OR r.person = 0 AND (r.role = 0 OR EXISTS (SELECT 1 FROM group_member_role x WHERE x.grp = m.grp AND x.person = m.person AND x.role = r.role)))
		WHERE m.person = ? ORDER BY c.id`, person)
	for len(all) > 0 {
		var rules []Rule
		var roles []Role
		d, n := all[0], 0
		for ; n < len(all) && all[n].Channel == d.Channel; n++ {
			rules, roles = append(rules, all[n].Rule), append(roles, Role{ID: all[n].Role})
		}
		all = all[n:]
		if d.Owner == person || d.Co || Effective(View, roles, person, rules).Has(View) {
			out = append(out, d.Channel)
		}
	}
	return out, err
}
