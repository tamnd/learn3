package group

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// TestEffective goes through all ways in which the rights of a group and the rules of a channel can meet for one right.
func TestEffective(t *testing.T) {
	const right = Write
	rule := func(r Rule, how int) Rule { // 0 says nothing, 1 allows, 2 denies
		switch how {
		case 1:
			r.Allow = right
		case 2:
			r.Deny = right
		}
		return r
	}
	n := 0
	for i := range 2 * 2 * 3 * 3 * 3 * 3 {
		next := func(k int) int { x := i % k; i /= k; return x }
		inAll, inRole, every, first, second, person := next(2), next(2), next(3), next(3), next(3), next(3)
		all, roles := View, []Role{{ID: 11, Name: "a"}, {ID: 12, Name: "b"}}
		if inAll == 1 {
			all |= right
		}
		if inRole == 1 {
			roles[1].Rights = right
		}
		var want bool
		switch { // the closest rule decides
		case person > 0:
			want = person == 1
		case first > 0 || second > 0: // a role that allows is stronger than one that denies
			want = first == 1 || second == 1
		case every > 0:
			want = every == 1
		default:
			want = inAll == 1 || inRole == 1
		}
		got := Effective(all, roles, lan, []Rule{
			rule(Rule{Person: lan}, person), rule(Rule{Role: 12}, second), rule(Rule{Role: 11}, first), rule(Rule{}, every),
			{Person: minh, Deny: View | right}, {Role: 13, Deny: View | right}, // these are for others
		})
		if got.Has(right) != want {
			t.Errorf("all %d, role %d, everybody %d, roles %d and %d, person %d: the right is %v", inAll, inRole, every, first, second, person, got.Has(right))
		}
		n++
	}
	if n < 200 {
		t.Errorf("only %d cases", n)
	}
	if got := Effective(All, nil, lan, []Rule{{Deny: View}}); got != 0 {
		t.Errorf("a person who does not see the channel has %v", got.Names())
	}
	if got := Effective(View|Remove, nil, lan, []Rule{{Deny: Remove, Allow: ManageRoles}}); got != View|Remove {
		t.Errorf("a channel changed the rights of the group to %v", got.Names())
	}
}

// FuzzEffective checks that a person who cannot see a channel has no rights in it, and that the reasons say the same as the rights.
func FuzzEffective(f *testing.F) {
	f.Add(uint64(1), uint64(2))
	f.Fuzz(func(t *testing.T, a, b uint64) {
		r := rand.New(rand.NewPCG(a, b))
		bits := func() Rights { return Rights(r.Uint32()) & All }
		all, person := bits()|View, id.ID(1)
		var roles []Role
		for i := range r.IntN(4) {
			roles = append(roles, Role{ID: id.ID(10 + i), Name: fmt.Sprint(i), Rights: bits()})
		}
		var rules []Rule
		for _, to := range []Rule{{}, {Role: 10}, {Role: 11}, {Role: 12}, {Role: 19}, {Person: 1}, {Person: 2}} {
			if r.IntN(3) > 0 {
				to.Allow = bits()
				to.Deny = bits() &^ to.Allow
				rules = append(rules, to)
			}
		}
		got := Effective(all, roles, person, rules)
		if !got.Has(View) && got != 0 {
			t.Fatalf("rights without a view: %v", got.Names())
		}
		g := row{Rights: all}
		for _, x := range g.explain(standing{in: true, roles: roles}, person, All, rules) {
			if one, err := ParseRights([]string{x.Right}); err != nil || got.Has(one) != x.Has && x.From != Unseen || x.From == Unseen && (x.Has || got != 0) {
				t.Fatalf("%s is %v from %s, and the rights are %v", x.Right, x.Has, x.From, got.Names())
			}
		}
	})
}

var chatOnly = []Kind{{"chat", View | History | Write | StartTopic}, {"news", View | Write}}

func (w *world) channel(p, g id.ID, name string, rules ...Rule) id.ID {
	w.t.Helper()
	c, err := w.MakeChannel(w.ctx, as(p), g, NewChannel{Name: name, Kind: "chat", Rules: rules})
	w.ok(err)
	return c.ID
}

// sees checks the channels of a person, as "Talk -Announcements *Staff". - says that they cannot write there, and * that the channel is closed. It also checks the spaces.
func (w *world) sees(p, g id.ID, want string) {
	w.t.Helper()
	list, err := w.Channels(w.ctx, as(p), g)
	w.ok(err)
	var got []string
	spaces := []id.ID{g}
	for _, c := range list {
		s := c.Name
		if !c.Rights.Has(Write) {
			s = "-" + s
		}
		if c.Closed {
			s = "*" + s
			spaces = append(spaces, c.ID)
		}
		got = append(got, s)
		one, err := w.Channel(w.ctx, as(p), c.ID)
		if err != nil || one != c {
			w.t.Errorf("the channel alone is %v and in the list %v: %v", one, c, err)
		}
	}
	if s := strings.Join(got, " "); s != want {
		w.t.Fatalf("%v sees %q, want %q", p, s, want)
	}
	if x, err := w.Get(w.ctx, as(p), g); err != nil || !x.Member {
		return
	}
	in, err := w.Spaces(w.ctx, p)
	slices.Sort(spaces)
	slices.Sort(in)
	if err != nil || !slices.Equal(in, spaces) {
		w.t.Errorf("the spaces of %v are %v, want %v: %v", p, in, spaces, err)
	}
}

// shifts collects the calls of the option Shift.
func (w *world) shifts() func(want string) {
	var got []string
	w.opt.Kinds = chatOnly
	w.opt.Shift = func(_ *db.Tx, ch id.ID, to access.Audience) error {
		s := "nobody"
		if to == access.In(ch) {
			s = "own"
		} else if to != (access.Audience{}) {
			s = "group"
		}
		got = append(got, s)
		return nil
	}
	return func(want string) {
		w.t.Helper()
		if s := strings.Join(got, " "); s != want {
			w.t.Fatalf("the texts went to %q, want %q", s, want)
		}
		got = nil
	}
}

// TestChannels checks how channels are made, ordered and deleted.
func TestChannels(t *testing.T) {
	each(t, func(w *world) {
		_, err := w.MakeChannel(w.ctx, as(kim), w.make(Circle), NewChannel{Name: "Talk", Kind: "chat"})
		w.kind(errs.Invalid, err)
		w.shifts()
		g := w.make(Class, lan, minh)
		w.ok(w.Give(w.ctx, as(kim), g, lan, w.role(g, "Teacher"), true))
		w.sees(lan, g, "Announcements Talk")
		w.sees(minh, g, "-Announcements Talk")

		_, err = w.MakeChannel(w.ctx, as(minh), g, NewChannel{Name: "Mine", Kind: "chat"})
		w.kind(errs.Denied, err)
		_, err = w.MakeChannel(w.ctx, as(thu), g, NewChannel{Name: "Mine", Kind: "chat"})
		w.kind(errs.Denied, err)
		_, err = w.MakeChannel(w.ctx, as(lan), g, NewChannel{Name: " ", Kind: "chat"})
		w.kind(errs.Invalid, err)
		_, err = w.MakeChannel(w.ctx, as(lan), g, NewChannel{Name: "Files", Kind: "forum"})
		w.kind(errs.Invalid, err)

		a, b := w.channel(lan, g, "Rings"), w.channel(lan, g, "Fields")
		head := "Homework"
		c, err := w.ChangeChannel(w.ctx, as(lan), a, ChannelChange{Heading: &head})
		if err != nil || c.Heading != head || c.Name != "Rings" {
			t.Errorf("the channel is %v, %v", c, err)
		}
		w.sees(minh, g, "-Announcements Talk Fields Rings")
		_, err = w.ChangeChannel(w.ctx, as(lan), b, ChannelChange{Move: Up})
		w.ok(err)
		w.sees(minh, g, "-Announcements Fields Talk Rings")
		_, err = w.ChangeChannel(w.ctx, as(lan), a, ChannelChange{Move: Up})
		w.kind(errs.Conflict, err)
		_, err = w.ChangeChannel(w.ctx, as(lan), a, ChannelChange{Move: "left"})
		w.kind(errs.Invalid, err)
		_, err = w.ChangeChannel(w.ctx, as(minh), a, ChannelChange{Move: Up})
		w.kind(errs.Denied, err)

		w.kind(errs.Denied, w.DeleteChannel(w.ctx, as(minh), a))
		w.ok(w.DeleteChannel(w.ctx, as(lan), a))
		w.kind(errs.NotFound, w.DeleteChannel(w.ctx, as(lan), a))
		w.sees(minh, g, "-Announcements Fields Talk")
		for i := range MaxChannels - 3 {
			w.channel(kim, g, fmt.Sprint(i))
		}
		_, err = w.MakeChannel(w.ctx, as(kim), g, NewChannel{Name: "More", Kind: "chat"})
		w.kind(errs.Conflict, err)
		w.ok(w.Delete(w.ctx, as(kim), g))
	})
}

// TestClosed checks who sees a closed channel, and what happens to it when roles and people go.
func TestClosed(t *testing.T) {
	each(t, func(w *world) {
		shifted := w.shifts()
		g := w.make(Community, lan, minh, thu)
		staff := w.role(g, "Moderator")
		w.ok(w.Give(w.ctx, as(kim), g, lan, staff, true))
		w.sees(crowd, g, "-Announcements -Talk -Off topic")
		c := w.channel(kim, g, "Staff", Rule{Deny: View}, Rule{Role: staff, Allow: View})
		shifted("own")
		w.sees(kim, g, "Announcements Talk Off topic *Staff")
		w.sees(lan, g, "Announcements Talk Off topic *Staff")
		w.sees(minh, g, "-Announcements Talk Off topic")
		w.sees(crowd, g, "-Announcements -Talk -Off topic")
		_, err := w.Channel(w.ctx, as(minh), c)
		w.kind(errs.NotFound, err)
		_, err = w.Channel(w.ctx, access.Viewer{}, c)
		w.kind(errs.NotFound, err)

		can := func(p id.ID, a access.Action, space id.ID, want bool) {
			t.Helper()
			if got, err := w.Can(w.ctx, as(p), a, space); got != want || err != nil {
				t.Errorf("%v can %s: %v, %v", p, a, got, err)
			}
		}
		can(lan, "write", c, true)
		can(minh, "write", c, false)
		can(minh, "write", g, true)
		can(minh, "remove", g, false)
		can(crowd, "write", g, false)
		can(crowd, "write", 77, false)
		if _, err := w.Can(w.ctx, as(kim), "fly", g); err == nil {
			t.Error("an unknown action gives no error")
		}

		// One person can get in and out alone.
		w.ok(w.SetRules(w.ctx, as(kim), c, []Rule{{Person: minh, Allow: View}, {Person: lan, Deny: View}}))
		w.sees(minh, g, "-Announcements Talk Off topic *Staff")
		w.sees(lan, g, "Announcements Talk Off topic")
		w.ok(w.Leave(w.ctx, as(minh), g))
		w.ok(w.Leave(w.ctx, as(lan), g))
		w.in(g, minh)
		w.in(g, lan)
		w.ok(w.Give(w.ctx, as(kim), g, lan, staff, true))
		w.sees(minh, g, "-Announcements Talk Off topic")
		w.sees(lan, g, "Announcements Talk Off topic")
		ruled := func(want string) {
			t.Helper()
			list, err := w.Ruled(w.ctx, as(kim), c)
			w.ok(err)
			var got []string
			for _, r := range list {
				got = append(got, fmt.Sprint(r.ID == r.Rule.Person, r.ID == lan, r.Member, r.Rule.Deny == View))
			}
			if s := strings.Join(got, ", "); s != want {
				t.Errorf("the people with a rule are %s, want %s", s, want)
			}
		}
		ruled("true true true true")
		w.ok(w.Leave(w.ctx, as(lan), g))
		ruled("true true false true")
		_, err = w.Ruled(w.ctx, as(minh), c)
		w.kind(errs.NotFound, err)
		w.in(g, lan)
		w.ok(w.Give(w.ctx, as(kim), g, lan, staff, true))
		w.ok(w.SetRules(w.ctx, as(kim), c, []Rule{{Person: lan}}))
		ruled("")
		w.sees(lan, g, "Announcements Talk Off topic *Staff")
		w.ok(w.Co(w.ctx, as(kim), g, thu, true))
		w.sees(thu, g, "Announcements Talk Off topic *Staff")
		shifted("")

		// The channel opens again with the last rule that hides it.
		w.ok(w.SetRules(w.ctx, as(kim), c, []Rule{{}}))
		shifted("group")
		w.sees(minh, g, "-Announcements Talk Off topic Staff")
		w.ok(w.SetRules(w.ctx, as(kim), c, []Rule{{Role: staff, Deny: View}}))
		shifted("own")
		w.sees(lan, g, "Announcements Talk Off topic")
		w.ok(w.DeleteRole(w.ctx, as(kim), g, staff))
		shifted("group")
		w.sees(lan, g, "-Announcements Talk Off topic Staff")
		w.ok(w.SetRules(w.ctx, as(kim), c, []Rule{{Person: lan, Deny: View}}))
		shifted("own")
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		shifted("group")

		w.ok(w.DeleteChannel(w.ctx, as(kim), c))
		shifted("nobody")
		w.ok(w.Delete(w.ctx, as(kim), g))
		shifted("nobody nobody nobody")
		w.empty()
	})
}

// TestChannelRules checks that nobody gets more power with a rule.
func TestChannelRules(t *testing.T) {
	each(t, func(w *world) {
		w.shifts()
		g := w.make(Class, lan, minh, thu)
		teacher, assistant := w.role(g, "Teacher"), w.role(g, "Assistant")
		w.ok(w.Give(w.ctx, as(kim), g, lan, teacher, true))
		w.ok(w.Give(w.ctx, as(kim), g, minh, assistant, true))
		c := w.channel(kim, g, "Exam")
		set := func(p id.ID, rules ...Rule) error { return w.SetRules(w.ctx, as(p), c, rules) }

		w.kind(errs.Denied, set(minh, Rule{Deny: Write}))
		w.kind(errs.Denied, set(thu, Rule{Deny: Write}))
		w.kind(errs.NotFound, set(crowd, Rule{Deny: Write})) // the class is listed, but its channels are not for others
		w.kind(errs.Invalid, set(kim, Rule{Deny: Remove}))
		w.kind(errs.Invalid, set(kim, Rule{Allow: Write, Deny: Write}))
		w.kind(errs.Invalid, set(kim, Rule{Role: teacher, Person: lan, Deny: Write}))
		w.kind(errs.NotFound, set(kim, Rule{Role: 99, Deny: Write}))
		w.kind(errs.NotFound, set(kim, Rule{Person: crowd, Deny: Write}))
		w.ok(set(kim, Rule{Person: crowd}))
		w.kind(errs.Invalid, set(kim, Rule{Person: kim, Deny: Write}))

		// A teacher cannot take something from teachers or from the owner, and cannot shut themselves out.
		w.kind(errs.Denied, set(lan, Rule{Role: teacher, Deny: Write}))
		w.kind(errs.Denied, set(lan, Rule{Person: kim, Deny: Write}))
		w.kind(errs.Conflict, set(lan, Rule{Deny: View}))
		w.ok(set(lan, Rule{Deny: View | Pin}, Rule{Role: teacher, Allow: View}, Rule{Role: assistant, Allow: View, Deny: Write}))
		w.sees(minh, g, "Announcements Talk *-Exam")
		w.sees(thu, g, "-Announcements Talk")
		// The teacher denied a right to everybody and has lost it too, so only somebody above can give it back.
		w.kind(errs.Invalid, set(lan, Rule{Deny: View}))
		w.kind(errs.Invalid, set(lan, Rule{Role: assistant, Allow: View | Pin}))
		// From allowed to refused is a change too.
		w.ok(set(kim, Rule{Role: assistant, Allow: View | Pin, Deny: Write}))
		w.kind(errs.Invalid, set(lan, Rule{Role: assistant, Allow: View, Deny: Pin | Write}))
		w.ok(set(kim, Rule{Role: assistant, Allow: View, Deny: Write}))
		rules, err := w.Rules(w.ctx, as(lan), c)
		if err != nil || len(rules) != 3 {
			t.Errorf("the rules are %v, %v", rules, err)
		}
		_, err = w.Rules(w.ctx, as(minh), c)
		w.kind(errs.Denied, err)

		say := func(viewer, p id.ID, want string) {
			t.Helper()
			list, err := w.ExplainIn(w.ctx, as(viewer), c, p)
			w.ok(err)
			var got []string
			for _, r := range list {
				got = append(got, fmt.Sprintf("%s %v %s%v", r.Right, r.Has, r.From, r.Roles))
			}
			if s := strings.Join(got, ", "); s != want {
				t.Errorf("the reasons are\n%s, want\n%s", s, want)
			}
		}
		say(minh, minh, "view true channel-roles[Assistant], history true members[], write false channel-roles[Assistant], start-topic true members[]")
		say(lan, thu, "view false channel[], history false unseen[], write false unseen[], start-topic false unseen[]")
		say(lan, kim, "view true owner[], history true owner[], write true owner[], start-topic true owner[]")
		_, err = w.ExplainIn(w.ctx, as(minh), c, lan)
		w.kind(errs.Denied, err)
		_, err = w.ExplainIn(w.ctx, as(thu), c, thu)
		w.kind(errs.NotFound, err)

		// The record does not tell the name of a closed channel.
		acts, _, err := w.Record(w.ctx, as(lan), g, 0)
		if err != nil || acts[0].What != "channel_rules" || acts[0].Name != "" || acts[3].What != "channel_made" || acts[3].Name != "Exam" {
			t.Errorf("the record is %v, %v", acts, err)
		}
	})
}
