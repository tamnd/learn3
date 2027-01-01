package group

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
	thu
	crowd // the first of many people without a name
)

var handles = []string{"", "kim", "lan", "minh", "thu", "crowd"}

type world struct {
	*Service
	t      *testing.T
	ctx    context.Context
	d      *db.DB
	now    time.Time
	blocks [][2]id.ID
	stop   id.ID // who may not write
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if i > 0 {
			out[i] = access.Person{ID: i, Handle: handles[min(i, crowd)]}
		}
	}
	return out, nil
}

func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }

func (w *world) Hidden(context.Context, id.ID) ([]id.ID, error) { return nil, nil }

func (w *world) Blocks(_ context.Context, a, b id.ID) (bool, error) {
	return slices.Contains(w.blocks, [2]id.ID{a, b}) || slices.Contains(w.blocks, [2]id.ID{b, a}), nil
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}
		s, err := New(d, Options{
			People: w,
			MayWrite: func(_ context.Context, v access.Viewer) error {
				if v.User == w.stop {
					return errs.New(errs.Denied, "you are stopped")
				}
				return nil
			},
			Goal: func(_ context.Context, section ref.Ref) (ref.Ref, error) {
				if section.Kind != ref.Section {
					return ref.Ref{}, errs.New(errs.NotFound, "there is no such section")
				}
				return ref.Ref{Kind: ref.Section, Key: "math/L1/01-lines"}, nil
			},
			Now: func() time.Time {
				w.now = w.now.Add(10 * time.Second) // so nobody is too fast
				return w.now
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		s.opt.Pace.PerMinute, s.opt.Pace.Burst = 1e6, 1e6
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "group", FS: (*Service)(nil).Migrations()})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(want errs.Kind, err error) {
	w.t.Helper()
	if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != want {
		w.t.Fatalf("the error is %v, want the kind %v", err, want)
	}
}

func as(p id.ID) access.Viewer { return access.Viewer{User: p} }

// make makes a group of kim, and more people come in with an invite.
func (w *world) make(t Template, people ...id.ID) id.ID {
	w.t.Helper()
	g, err := w.Create(w.ctx, as(kim), Draft{Name: "Algebra", Template: t})
	w.ok(err)
	for _, p := range people {
		w.in(g.ID, p)
	}
	return g.ID
}

func (w *world) in(g, p id.ID) {
	w.t.Helper()
	l, err := w.Invite(w.ctx, as(kim), g, Pass{})
	w.ok(err)
	in, err := w.Join(w.ctx, as(p), g, Entry{Code: l.Code})
	w.ok(err)
	if !in {
		w.t.Fatalf("%v is not in", p)
	}
}

// people checks the members, as "kim! lan+ minh:Teacher". ! is the owner and + a co-owner.
func (w *world) people(p, g id.ID, want string) {
	w.t.Helper()
	list, next, err := w.Members(w.ctx, as(p), g, 0)
	w.ok(err)
	var got []string
	for _, m := range list {
		s := m.Handle
		if m.Owner {
			s += "!"
		}
		if m.Co {
			s += "+"
		}
		for _, r := range m.Roles {
			s += ":" + r.Name
		}
		got = append(got, s)
	}
	if s := strings.Join(got, " "); s != want || next != 0 {
		w.t.Fatalf("the members are %q and next is %v, want %q", s, next, want)
	}
	if x, err := w.Get(w.ctx, as(p), g); err != nil || x.Members != len(list) {
		w.t.Fatalf("the group counts %d members: %v", x.Members, err)
	}
}

func (w *world) role(g id.ID, name string) id.ID {
	w.t.Helper()
	all, err := w.Roles(w.ctx, as(kim), g)
	w.ok(err)
	i := slices.IndexFunc(all, func(r Role) bool { return r.Name == name })
	if i < 0 {
		w.t.Fatalf("there is no role %q in %v", name, all)
	}
	return all[i].ID
}

func TestCreate(t *testing.T) {
	each(t, func(w *world) {
		g, err := w.Create(w.ctx, as(kim), Draft{Name: "  Line\n\u202e friends ", About: "We draw\tlines"})
		w.ok(err)
		if g.Name != "Line friends" || g.About != "We draw lines" || g.Door != Hidden || g.Template != Circle || !g.Mine || !g.Runs || !g.Member || g.Owner.Handle != "kim" || g.Members != 1 || g.Rights != All {
			t.Errorf("the group is %+v", g)
		}
		w.people(kim, g.ID, "kim!")

		class, err := w.Create(w.ctx, as(kim), Draft{Name: "Class", Template: Class, Names: map[string]string{"Teacher": "Giáo viên"}})
		w.ok(err)
		roles, err := w.Roles(w.ctx, as(kim), class.ID)
		w.ok(err)
		if len(roles) != 2 || roles[0].Name != "Giáo viên" || roles[0].Rights != All || roles[1].Name != "Assistant" || roles[1].Rights.Has(ManageRoles) || class.Door != Listed {
			t.Errorf("the roles of the class are %+v", roles)
		}

		for _, d := range []Draft{{Name: " \u202e"}, {Name: strings.Repeat("ă", MaxName+1)}, {Name: "x", About: strings.Repeat("a", MaxAbout+1)}, {Name: "x", Template: "guild"}} {
			_, err := w.Create(w.ctx, as(kim), d)
			w.kind(errs.Invalid, err)
		}
		_, err = w.Create(w.ctx, access.Viewer{}, Draft{Name: "x"})
		w.kind(errs.SignIn, err)
		w.stop = lan
		_, err = w.Create(w.ctx, as(lan), Draft{Name: "x"})
		w.kind(errs.Denied, err)
		for range MaxOwned - 2 {
			_, err := w.Create(w.ctx, as(kim), Draft{Name: "x"})
			w.ok(err)
		}
		_, err = w.Create(w.ctx, as(kim), Draft{Name: "x"})
		w.kind(errs.Conflict, err)
	})
}

// TestDoors checks who sees a group and what happens when a person wants to be in it.
func TestDoors(t *testing.T) {
	each(t, func(w *world) {
		circle, class, club := w.make(Circle), w.make(Class), w.make(Community)

		_, err := w.Get(w.ctx, as(lan), circle)
		w.kind(errs.NotFound, err)
		_, err = w.Join(w.ctx, as(lan), circle, Entry{})
		w.kind(errs.NotFound, err)
		_, err = w.Join(w.ctx, as(lan), circle, Entry{Code: "nothing"})
		w.kind(errs.NotFound, err)

		g, err := w.Get(w.ctx, access.Viewer{}, class)
		w.ok(err)
		if g.Reads() || g.Member || g.Rights != 0 {
			t.Errorf("a visitor sees %+v", g)
		}
		_, _, err = w.Members(w.ctx, as(lan), class, 0)
		w.kind(errs.Denied, err)
		_, err = w.Join(w.ctx, access.Viewer{}, class, Entry{})
		w.kind(errs.SignIn, err)

		in, err := w.Join(w.ctx, as(lan), class, Entry{Words: "I am in room\n 5"})
		w.ok(err)
		if g, err = w.Get(w.ctx, as(lan), class); err != nil || in || !g.Asked || g.Waiting != 0 {
			t.Errorf("a person who asked sees %+v, %v", g, err)
		}
		_, err = w.Join(w.ctx, as(lan), class, Entry{}) // a second time changes nothing
		w.ok(err)
		_, err = w.Join(w.ctx, as(minh), class, Entry{})
		w.ok(err)
		w.ok(w.Leave(w.ctx, as(minh), class))
		asks, _, err := w.Asks(w.ctx, as(kim), class, 0)
		w.ok(err)
		if g, err = w.Get(w.ctx, as(kim), class); err != nil || g.Waiting != 1 || len(asks) != 1 || asks[0].Handle != "lan" || asks[0].Words != "I am in room 5" {
			t.Errorf("%d wait: %+v, %v", g.Waiting, asks, err)
		}
		mine, asked, err := w.Mine(w.ctx, as(lan))
		if err != nil || len(mine) != 0 || len(asked) != 1 || asked[0].ID != class {
			t.Errorf("lan has %v and asked %v, %v", mine, asked, err)
		}
		w.kind(errs.Denied, w.Answer(w.ctx, as(lan), class, lan, true))
		w.ok(w.Answer(w.ctx, as(kim), class, lan, true))
		w.kind(errs.NotFound, w.Answer(w.ctx, as(kim), class, lan, true))
		w.people(lan, class, "kim! lan")
		_, err = w.Join(w.ctx, as(minh), class, Entry{})
		w.ok(err)
		w.ok(w.Answer(w.ctx, as(kim), class, minh, false))
		w.people(lan, class, "kim! lan")

		if g, err = w.Get(w.ctx, as(minh), club); err != nil || !g.Reads() {
			t.Errorf("minh cannot read the open group: %+v, %v", g, err)
		}
		in, err = w.Join(w.ctx, as(minh), club, Entry{})
		w.ok(err)
		again, err := w.Join(w.ctx, as(minh), club, Entry{})
		if err != nil || !in || !again {
			t.Errorf("in is %v and then %v, %v", in, again, err)
		}
		w.people(minh, club, "kim! minh")

		p, err := w.Public(w.ctx, as(minh), 0)
		if err != nil || len(p.Groups) != 1 || p.Groups[0].ID != class || p.Next != 0 {
			t.Errorf("minh finds %+v, %v", p, err)
		}
		spaces, err := w.Spaces(w.ctx, lan)
		if err != nil || !slices.Equal(spaces, []id.ID{class}) {
			t.Errorf("the spaces of lan are %v, %v", spaces, err)
		}
	})
}

func TestRules(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Community, lan)
		rules, door := " Be kind.\r\n\r\nNo solutions. \n", Hidden
		_, err := w.Change(w.ctx, as(lan), g, Change{Rules: &rules})
		w.kind(errs.Denied, err)
		x, err := w.Change(w.ctx, as(kim), g, Change{Rules: &rules})
		w.ok(err)
		if x.Rules != "Be kind.\n\nNo solutions." || x.Name != "Algebra" || x.Door != Open {
			t.Errorf("the group is %+v", x)
		}
		_, err = w.Join(w.ctx, as(minh), g, Entry{})
		w.kind(errs.Invalid, err)
		_, err = w.Join(w.ctx, as(minh), g, Entry{Agree: true})
		w.ok(err)
		_, err = w.Change(w.ctx, as(kim), g, Change{Door: &door})
		w.ok(err)
		_, err = w.Get(w.ctx, as(thu), g)
		w.kind(errs.NotFound, err)
		door = "ajar"
		_, err = w.Change(w.ctx, as(kim), g, Change{Door: &door})
		w.kind(errs.Invalid, err)
		empty := " "
		_, err = w.Change(w.ctx, as(kim), g, Change{Name: &empty})
		w.kind(errs.Invalid, err)
	})
}

func TestInvites(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Class, lan)
		_, err := w.Invite(w.ctx, as(lan), g, Pass{})
		w.kind(errs.Denied, err)
		for _, p := range []Pass{{Uses: -1}, {Uses: MaxUses + 1}, {Days: -1}, {Days: MaxDays + 1}} {
			_, err := w.Invite(w.ctx, as(kim), g, p)
			w.kind(errs.Invalid, err)
		}
		_, err = w.Invite(w.ctx, as(kim), g, Pass{Role: 99})
		w.kind(errs.NotFound, err)

		l, err := w.Invite(w.ctx, as(kim), g, Pass{Days: 1, Role: w.role(g, "Assistant")})
		w.ok(err)
		i, err := w.Look(w.ctx, access.Viewer{}, strings.ToUpper(l.Code)+" ")
		if err != nil || i.Group.ID != g || i.By.Handle != "kim" || i.Link != l {
			t.Errorf("the invite is %+v, %v", i, err)
		}
		other := w.make(Circle)
		_, err = w.Join(w.ctx, as(minh), other, Entry{Code: l.Code}) // an invite of another group
		w.kind(errs.NotFound, err)
		_, err = w.Join(w.ctx, as(lan), g, Entry{Code: l.Code}) // a member does not use it up
		w.ok(err)
		_, err = w.Join(w.ctx, as(minh), g, Entry{Code: l.Code})
		w.ok(err)
		w.people(minh, g, "kim! lan minh:Assistant")
		_, err = w.Join(w.ctx, as(thu), g, Entry{Code: l.Code}) // it was for one person
		w.kind(errs.NotFound, err)

		if l, err = w.Invite(w.ctx, as(kim), g, Pass{Uses: 5, Days: 2}); err != nil {
			t.Fatal(err)
		}
		all, err := w.Invites(w.ctx, as(kim), g)
		if err != nil || len(all) != 1 || all[0] != l {
			t.Errorf("the invites are %+v, want %+v, %v", all, l, err)
		}
		w.kind(errs.NotFound, w.EndInvite(w.ctx, as(minh), g, l.Code))
		w.now = w.now.AddDate(0, 0, 2)
		_, err = w.Look(w.ctx, as(thu), l.Code)
		w.kind(errs.NotFound, err)
		if l, err = w.Invite(w.ctx, as(kim), g, Pass{}); err != nil {
			t.Fatal(err)
		}
		w.ok(w.EndInvite(w.ctx, as(kim), g, l.Code))
		_, err = w.Look(w.ctx, as(thu), l.Code)
		w.kind(errs.NotFound, err)
	})
}

// TestOwn checks that the button for an invite does not make a new one each time.
func TestOwn(t *testing.T) {
	each(t, func(w *world) {
		g, p := w.make(Circle, lan), Pass{Uses: 3, Days: 7}
		own := func(who id.ID) Link {
			t.Helper()
			l, err := w.Own(w.ctx, as(who), g, p)
			w.ok(err)
			return l
		}
		first := own(kim)
		if first.Uses != 3 || own(kim) != first {
			t.Errorf("the second invite is not the first one: %+v", first)
		}
		if l := own(lan); l.Code == first.Code || l.Author != lan {
			t.Errorf("lan has the invite of kim: %+v", l)
		}
		for _, who := range []id.ID{minh, thu} {
			_, err := w.Join(w.ctx, as(who), g, Entry{Code: first.Code})
			w.ok(err)
		}
		second := own(kim) // the first one is for one more person only
		if second.Code == first.Code {
			t.Error("kim still has the first invite")
		}
		w.now = w.now.AddDate(0, 0, 6).Add(time.Hour)
		if l := own(kim); l.Code == second.Code {
			t.Error("kim has an invite that ends in less than a day")
		}
		_, err := w.Own(w.ctx, as(crowd), g, p)
		w.kind(errs.NotFound, err)
	})
}

// TestPlaces checks who can change whom.
func TestPlaces(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Class, lan, minh, thu)
		teacher, assistant := w.role(g, "Teacher"), w.role(g, "Assistant")
		give := func(by, p, role id.ID, has bool) error { return w.Give(w.ctx, as(by), g, p, role, has) }

		w.kind(errs.Denied, give(lan, lan, assistant, true))
		w.ok(give(kim, lan, teacher, true))
		w.ok(give(kim, lan, teacher, true)) // again
		w.ok(give(kim, kim, teacher, true))
		w.ok(give(kim, kim, teacher, false))
		w.kind(errs.NotFound, give(kim, crowd, teacher, true))
		w.kind(errs.NotFound, give(kim, minh, 99, true))
		w.kind(errs.Denied, give(lan, minh, teacher, true)) // not above the role
		w.kind(errs.Denied, give(lan, lan, teacher, false))
		w.kind(errs.Denied, give(lan, kim, assistant, true))
		w.ok(give(lan, minh, assistant, true))
		w.people(thu, g, "kim! lan:Teacher minh:Assistant thu")

		m, err := w.Member(w.ctx, as(lan), g, minh)
		if err != nil || !m.Under {
			t.Errorf("minh is not under lan: %+v, %v", m, err)
		}
		if m, err = w.Member(w.ctx, as(minh), g, lan); err != nil || m.Under {
			t.Errorf("lan is under minh: %+v, %v", m, err)
		}
		_, err = w.Member(w.ctx, as(minh), g, crowd)
		w.kind(errs.NotFound, err)

		w.kind(errs.Denied, w.Remove(w.ctx, as(minh), g, thu)) // without the right
		w.kind(errs.Denied, w.Remove(w.ctx, as(lan), g, kim))
		w.kind(errs.Denied, w.Remove(w.ctx, as(lan), g, lan))
		w.kind(errs.Denied, w.Remove(w.ctx, as(kim), g, kim))

		// A right that ends takes the invites with a role along.
		l, err := w.Invite(w.ctx, as(lan), g, Pass{Role: assistant})
		w.ok(err)
		w.ok(give(kim, lan, teacher, false))
		_, err = w.Look(w.ctx, as(crowd), l.Code)
		w.kind(errs.NotFound, err)
		w.ok(give(kim, lan, teacher, true))

		w.ok(w.Remove(w.ctx, as(lan), g, minh))
		w.kind(errs.NotFound, w.Remove(w.ctx, as(lan), g, minh))
		w.people(lan, g, "kim! lan:Teacher thu")
		outs, _, err := w.Outs(w.ctx, as(lan), g, 0)
		if err != nil || len(outs) != 1 || outs[0].Handle != "minh" {
			t.Errorf("the removed people are %+v, %v", outs, err)
		}
		_, _, err = w.Outs(w.ctx, as(thu), g, 0)
		w.kind(errs.Denied, err)
		if l, err = w.Invite(w.ctx, as(kim), g, Pass{}); err != nil {
			t.Fatal(err)
		}
		_, err = w.Join(w.ctx, as(minh), g, Entry{Code: l.Code})
		w.kind(errs.Denied, err)
		w.ok(w.Return(w.ctx, as(lan), g, minh))
		w.in(g, minh)
		w.people(lan, g, "kim! lan:Teacher thu minh") // without the role

		w.blocks = [][2]id.ID{{kim, crowd}}
		_, err = w.Join(w.ctx, as(crowd), g, Entry{Code: l.Code})
		w.kind(errs.Denied, err)
	})
}

func TestOwners(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Circle, lan, minh)
		w.kind(errs.Denied, w.Co(w.ctx, as(lan), g, lan, true))
		w.kind(errs.NotFound, w.Co(w.ctx, as(kim), g, thu, true))
		w.kind(errs.Conflict, w.Co(w.ctx, as(kim), g, kim, true))
		w.ok(w.Co(w.ctx, as(kim), g, lan, true))
		w.ok(w.Co(w.ctx, as(kim), g, minh, true))
		w.kind(errs.Denied, w.Remove(w.ctx, as(lan), g, minh)) // co-owners have the same place
		w.kind(errs.Denied, w.Co(w.ctx, as(lan), g, minh, false))
		w.ok(w.Co(w.ctx, as(kim), g, minh, false))
		name := "Lines"
		_, err := w.Change(w.ctx, as(lan), g, Change{Name: &name})
		w.ok(err)

		w.kind(errs.Conflict, w.Leave(w.ctx, as(kim), g))
		w.kind(errs.Denied, w.Hand(w.ctx, as(lan), g, lan))
		w.kind(errs.NotFound, w.Hand(w.ctx, as(kim), g, thu))
		w.ok(w.Hand(w.ctx, as(kim), g, minh))
		w.people(kim, g, "kim+ lan+ minh!")
		w.kind(errs.Denied, w.Delete(w.ctx, as(kim), g))
		w.ok(w.Remove(w.ctx, as(minh), g, lan))
		w.ok(w.Leave(w.ctx, as(kim), g))
		w.people(minh, g, "minh!")
		_, err = w.Get(w.ctx, as(kim), g)
		w.kind(errs.NotFound, err)

		w.ok(w.Delete(w.ctx, as(minh), g))
		w.empty()
	})
}

// empty checks that no row is left.
func (w *world) empty() {
	w.t.Helper()
	w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
		for _, t := range []string{"group_group", "group_member", "group_role", "group_member_role", "group_ask", "group_out", "group_invite", "group_audit", "group_channel", "group_rule"} {
			if n, err := tx.One[int]("SELECT COUNT(*) FROM " + t); err != nil || n != 0 {
				w.t.Errorf("%d rows are left in %s, %v", n, t, err)
			}
		}
		return nil
	}))
}

// TestErase checks who gets the groups of a person who goes.
func TestErase(t *testing.T) {
	each(t, func(w *world) {
		erase := func(p id.ID) {
			t.Helper()
			w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, p) }))
		}
		co, roles, plain := w.make(Circle, lan, minh, thu), w.make(Class, lan, minh), w.make(Circle, thu, lan)
		w.ok(w.Co(w.ctx, as(kim), co, minh, true))
		w.ok(w.Give(w.ctx, as(kim), roles, minh, w.role(roles, "Teacher"), true))
		w.make(Circle) // with nobody else

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, minh, z.Folder("group")))
		w.ok(z.Close("Test"))
		r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		w.ok(err)
		f, err := r.Open("group/groups.json")
		w.ok(err)
		b, err := io.ReadAll(f)
		w.ok(err)
		if s := string(b); !strings.Contains(s, `"Teacher"`) || strings.Count(s, `"joined"`) != 2 || strings.Contains(s, `"lan"`) {
			t.Errorf("the export is %s", s)
		}

		erase(kim)
		w.people(lan, co, "lan minh! thu")
		w.people(lan, roles, "lan minh!:Teacher")
		w.people(lan, plain, "thu! lan")
		erase(minh)
		erase(thu)
		erase(lan)
		w.empty()
	})
}

func TestModerate(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Community, lan)
		o := ref.Of(ref.Group, g)
		card, text, err := w.Copy(w.ctx, o)
		if err != nil || card.Title != "Algebra" || card.Subtitle != "@kim" || card.URL != URL(g) || text != "Algebra" {
			t.Errorf("the copy is %+v %q, %v", card, text, err)
		}
		_, _, err = w.Copy(w.ctx, ref.Of(ref.Group, id.ID(99)))
		w.kind(errs.NotFound, err)

		l, err := w.Invite(w.ctx, as(kim), g, Pass{})
		w.ok(err)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Hide(tx, o, true) }))
		_, err = w.Get(w.ctx, as(minh), g)
		w.kind(errs.NotFound, err)
		_, err = w.Look(w.ctx, as(minh), l.Code)
		w.kind(errs.NotFound, err)
		_, err = w.Join(w.ctx, as(minh), g, Entry{Code: l.Code})
		w.kind(errs.NotFound, err)
		if x, err := w.Get(w.ctx, as(lan), g); err != nil || !x.Shut {
			t.Errorf("a member sees %+v, %v", x, err)
		}
		for p, want := range map[id.ID]int{lan: 1, minh: 0} {
			if cards, err := w.Resolve(w.ctx, as(p), []ref.Ref{o}); err != nil || len(cards) != want {
				t.Errorf("%v has the cards %v, %v", p, cards, err)
			}
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Hide(tx, o, false) }))
		if cards, err := w.Resolve(w.ctx, access.Viewer{}, []ref.Ref{o}); err != nil || len(cards) != 1 {
			t.Errorf("a visitor has the cards %v, %v", cards, err)
		}
	})
}

// TestPages checks the lists that are longer than one page.
func TestPages(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Community)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			for i := range id.ID(peopleOn + 5) {
				if err := w.put(tx, g, crowd+i, 0); err != nil {
					return err
				}
			}
			return nil
		}))
		var after id.ID
		var sizes []int
		seen := map[id.ID]bool{}
		for {
			list, next, err := w.Members(w.ctx, as(kim), g, after)
			w.ok(err)
			sizes = append(sizes, len(list))
			for _, m := range list {
				seen[m.ID] = true
			}
			if after = next; next == 0 {
				break
			}
		}
		if fmt.Sprint(sizes) != "[50 6]" || len(seen) != 56 {
			t.Errorf("the pages have %v members and %d are different", sizes, len(seen))
		}
	})
}

// TestEvents checks what the other features hear.
func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		bus := event.NewBus(w.d, nil)
		var got []string
		bus.On("test", nil, func(_ context.Context, e event.Event) error {
			got = append(got, fmt.Sprintf("%s %d>%d", strings.TrimPrefix(e.Kind, "group."), e.Actor, e.Author))
			return nil
		})
		g := w.make(Class)
		_, err := w.Join(w.ctx, as(lan), g, Entry{})
		w.ok(err)
		w.ok(w.Answer(w.ctx, as(kim), g, lan, true))
		w.ok(w.Co(w.ctx, as(kim), g, lan, true))
		w.ok(w.Remove(w.ctx, as(kim), g, lan))
		w.ok(w.Delete(w.ctx, as(kim), g))
		w.ok(bus.Drain(w.ctx))
		if s := strings.Join(got, ", "); s != "made 1>1, asked 2>2, accepted 1>2, joined 2>2, role 1>2, left 1>2, deleted 1>0" {
			t.Errorf("the events are %s", s)
		}
	})
}

// TestTogether checks who are in one group.
func TestTogether(t *testing.T) {
	each(t, func(w *world) {
		w.make(Community, lan)
		w.make(Community, minh)
		for _, x := range []struct {
			a, b id.ID
			want bool
		}{{kim, lan, true}, {lan, kim, true}, {minh, kim, true}, {lan, minh, false}, {lan, thu, false}} {
			yes, err := w.Together(w.ctx, x.a, x.b)
			w.ok(err)
			if yes != x.want {
				t.Errorf("%d and %d are together: %v", x.a, x.b, yes)
			}
		}
	})
}

func TestRights(t *testing.T) {
	if len(rightNames) != 20 || All.Names()[19] != "manage-roles" || len(All.Names()) != 20 {
		t.Errorf("the names are %v", All.Names())
	}
	r, err := ParseRights([]string{"write", "pin"})
	if err != nil || r != Write|Pin {
		t.Errorf("the rights are %v, %v", r, err)
	}
	b, err := r.MarshalJSON()
	if err != nil || string(b) != `["write","pin"]` {
		t.Errorf("the JSON is %s, %v", b, err)
	}
	var back Rights
	if err := back.UnmarshalJSON(b); err != nil || back != r {
		t.Errorf("the rights come back as %v, %v", back, err)
	}
	if err := back.UnmarshalJSON([]byte(`["fly"]`)); err == nil {
		t.Error("an unknown right is good")
	}
}

// roles checks the roles of a group, the highest one first, as "Teacher:invite,accept".
func (w *world) roles(g id.ID, want string) {
	w.t.Helper()
	all, err := w.Roles(w.ctx, as(kim), g)
	w.ok(err)
	var got []string
	for i, r := range all {
		if i > 0 && r.Place >= all[i-1].Place || r.Place <= 0 {
			w.t.Errorf("the place of %s is %d", r.Name, r.Place)
		}
		got = append(got, r.Name+":"+strings.Join(r.Rights.Names(), ","))
	}
	if s := strings.Join(got, " "); s != want {
		w.t.Fatalf("the roles are %q, want %q", s, want)
	}
}

func TestMakeRoles(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Circle, lan, minh, thu)
		add := func(by id.ID, name string, r Rights) Role {
			t := w.t
			t.Helper()
			x, err := w.MakeRole(w.ctx, as(by), g, NewRole{name, r})
			w.ok(err)
			return x
		}
		fails := func(kind errs.Kind, by, role id.ID, c RoleChange) {
			t := w.t
			t.Helper()
			_, err := w.ChangeRole(w.ctx, as(by), g, role, c)
			w.kind(kind, err)
		}
		host := add(kim, " Host ", ManageRoles|Accept|Invite)
		helper := add(kim, "Helper", Accept)
		w.roles(g, "Host:invite,accept,manage-roles Helper:accept")
		_, err := w.MakeRole(w.ctx, as(lan), g, NewRole{"x", 0})
		w.kind(errs.Denied, err)
		for _, name := range []string{"", "Host", strings.Repeat("x", MaxRoleName+1)} {
			_, err := w.MakeRole(w.ctx, as(kim), g, NewRole{name, 0})
			w.kind(errs.Invalid, err)
		}

		// A person with a role can change what is below it, and only with the rights that they have.
		w.ok(w.Give(w.ctx, as(kim), g, lan, host.ID, true))
		w.ok(w.Give(w.ctx, as(kim), g, minh, helper.ID, true))
		_, err = w.MakeRole(w.ctx, as(lan), g, NewRole{"Guard", Remove})
		w.kind(errs.Invalid, err)
		guest := add(lan, "Guest", Invite)
		more, name, none := Accept|Remove, "Friend", Rights(0)
		fails(errs.Invalid, lan, guest.ID, RoleChange{Rights: &more})
		fails(errs.Denied, lan, host.ID, RoleChange{Name: &name})
		fails(errs.Denied, minh, guest.ID, RoleChange{Name: &name})
		fails(errs.NotFound, lan, 99, RoleChange{Name: &name})
		fails(errs.Conflict, lan, helper.ID, RoleChange{Move: Up}) // the place of lan is there
		fails(errs.Conflict, lan, guest.ID, RoleChange{Move: Down})
		fails(errs.Invalid, lan, guest.ID, RoleChange{Move: "away"})
		r, err := w.ChangeRole(w.ctx, as(lan), g, guest.ID, RoleChange{Name: &name, Rights: &none, Move: Up})
		if err != nil || r.Place != 20 || r.Name != name {
			t.Errorf("the role is %+v, %v", r, err)
		}
		w.roles(g, "Host:invite,accept,manage-roles Friend: Helper:accept")
		all, err := w.Roles(w.ctx, as(thu), g)
		if err != nil || all[0].Members != 1 || all[1].Members != 0 {
			t.Errorf("the roles are %+v, %v", all, err)
		}

		// An invite with a role ends when the rights of its author change.
		l, err := w.Invite(w.ctx, as(lan), g, Pass{Role: helper.ID})
		w.ok(err)
		plain, err := w.Invite(w.ctx, as(lan), g, Pass{})
		w.ok(err)
		_, err = w.ChangeRole(w.ctx, as(lan), g, helper.ID, RoleChange{Rights: &none})
		w.ok(err)
		_, err = w.Look(w.ctx, as(crowd), l.Code)
		w.ok(err)
		_, err = w.ChangeRole(w.ctx, as(kim), g, host.ID, RoleChange{Move: Down})
		w.ok(err)
		_, err = w.Look(w.ctx, as(crowd), l.Code)
		w.kind(errs.NotFound, err)
		_, err = w.Look(w.ctx, as(crowd), plain.Code)
		w.ok(err)

		// The rights of all members.
		w.kind(errs.Denied, w.SetRights(w.ctx, as(minh), g, 0))
		w.kind(errs.Invalid, w.SetRights(w.ctx, as(kim), g, All))
		w.kind(errs.Invalid, w.SetRights(w.ctx, as(lan), g, Invite|Remove))
		w.ok(w.SetRights(w.ctx, as(kim), g, Accept))
		x, err := w.Get(w.ctx, as(thu), g)
		if err != nil || x.Rights != View|Accept || x.Everybody != x.Rights {
			t.Errorf("thu has %v of %v, %v", x.Rights.Names(), x.Everybody.Names(), err)
		}

		why := func(by, about id.ID, want string) {
			t := w.t
			t.Helper()
			all, err := w.Explain(w.ctx, as(by), g, about)
			w.ok(err)
			var got []string
			for _, r := range all {
				if r.Has != (r.From != Nothing) {
					t.Errorf("%s: %v from %s", r.Right, r.Has, r.From)
				}
				got = append(got, strings.TrimSuffix(fmt.Sprint(r.Right, "=", r.From, ":", strings.Join(r.Roles, "+")), ":"))
			}
			if s := strings.Join(got, " "); s != want {
				t.Errorf("the reasons are %q, want %q", s, want)
			}
		}
		why(thu, thu, "invite=nothing accept=members remove=nothing manage-roles=nothing")
		why(lan, lan, "invite=roles:Host accept=members remove=nothing manage-roles=roles:Host")
		why(lan, kim, "invite=owner accept=owner remove=owner manage-roles=owner")
		w.ok(w.Co(w.ctx, as(kim), g, minh, true))
		why(minh, minh, "invite=co-owner accept=co-owner remove=co-owner manage-roles=co-owner")
		_, err = w.Explain(w.ctx, as(thu), g, lan)
		w.kind(errs.Denied, err)
		_, err = w.Explain(w.ctx, as(kim), g, crowd)
		w.kind(errs.NotFound, err)

		w.kind(errs.Denied, w.DeleteRole(w.ctx, as(lan), g, host.ID))
		w.ok(w.DeleteRole(w.ctx, as(kim), g, host.ID))
		w.people(kim, g, "kim! lan minh+:Helper thu")

		_, _, err = w.Record(w.ctx, as(lan), g, 0)
		w.kind(errs.Denied, err)
		acts, next, err := w.Record(w.ctx, as(kim), g, 0)
		if err != nil || next != 0 {
			t.Fatal(next, err)
		}
		if a := acts[0]; a.What != "role_deleted" || a.Name != "Host" || a.Actor == nil || a.Actor.ID != kim || a.Person != nil {
			t.Errorf("the last act is %+v", a)
		}
		for _, a := range acts {
			if !slices.Contains(Acts(), a.What) {
				t.Errorf("the act %q is not in the list", a.What)
			}
		}
		for range MaxRoles - 2 {
			add(kim, fmt.Sprint("r", w.now.Unix()), 0)
		}
		_, err = w.MakeRole(w.ctx, as(kim), g, NewRole{"one more", 0})
		w.kind(errs.Conflict, err)
	})
}

// TestAble lists the people who can let others in.
func TestAble(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Class, lan, minh, thu)
		able := func(r Rights, want ...id.ID) {
			t.Helper()
			got, err := w.Able(w.ctx, g, r)
			w.ok(err)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%v can %v, want %v", got, r.Names(), want)
			}
		}
		able(Accept, kim)
		w.ok(w.Give(w.ctx, as(kim), g, lan, w.role(g, "Assistant"), true))
		w.ok(w.Give(w.ctx, as(kim), g, lan, w.role(g, "Teacher"), true))
		w.ok(w.Co(w.ctx, as(kim), g, minh, true))
		able(Accept, kim, lan, minh)
		able(View, kim, lan, minh) // each member has it, and that does not count
		w.ok(w.Leave(w.ctx, as(lan), g))
		able(Accept|ManageRoles, kim, minh)
		if got, err := w.Able(w.ctx, 999, Accept); err != nil || len(got) != 0 {
			t.Errorf("a group that is not there has %v, %v", got, err)
		}
	})
}

func TestGoal(t *testing.T) {
	each(t, func(w *world) {
		g := w.make(Class, lan, minh)
		chapter := ref.Ref{Kind: ref.Section, Key: "math/L1/01-lines"}
		today := day.Of(w.now)
		goal := func(p id.ID, thing ref.Ref, until day.Day, shows bool, people ...id.ID) {
			t.Helper()
			got, err := w.Goal(w.ctx, as(p), g)
			w.ok(err)
			var who []id.ID
			for _, x := range got.People {
				who = append(who, x.ID)
			}
			if got.Thing != thing || got.Until != until || got.Shows != shows || got.Me.ID != p || !slices.Equal(who, people) {
				t.Errorf("the goal is %+v", got)
			}
		}
		goal(kim, ref.Ref{}, 0, false)

		aim := Aim{ref.Ref{Kind: ref.Section, Key: "math/L1/02-two-lines"}, today + 7}
		w.kind(errs.Denied, w.SetGoal(w.ctx, as(lan), g, aim)) // a student
		w.kind(errs.NotFound, w.SetGoal(w.ctx, as(thu), g, Aim{Thing: ref.Ref{Kind: ref.Concept, Key: "math/line"}}))
		w.kind(errs.SignIn, w.SetGoal(w.ctx, access.Viewer{}, g, aim))
		w.kind(errs.Invalid, w.SetGoal(w.ctx, as(kim), g, Aim{}))
		w.kind(errs.Invalid, w.SetGoal(w.ctx, as(kim), g, Aim{aim.Thing, today - 1}))
		w.kind(errs.Invalid, w.SetGoal(w.ctx, as(kim), g, Aim{aim.Thing, today + MaxAhead + 1}))
		w.ok(w.SetGoal(w.ctx, as(kim), g, aim))
		goal(lan, chapter, today+7, false)

		// The list of groups has the goals, and some members in the order of their names.
		other := w.make(Circle, thu)
		whole, err := w.Get(w.ctx, as(kim), g)
		w.ok(err)
		reading := func(person access.Viewer, want ...Sight) {
			t.Helper()
			got, err := w.Sights(w.ctx, person)
			if w.ok(err); !slices.Equal(got, want) {
				t.Errorf("the goals are %+v and not %+v", got, want)
			}
		}
		sight := Sight{Aim: Aim{chapter, today + 7}, Group: g, Name: whole.Name}
		reading(as(kim), sight)
		reading(as(thu)) // their group has no goal
		w.ok(w.ShowPlace(w.ctx, as(kim), g, true))
		sight.Shows = true
		reading(as(kim), sight)
		w.ok(w.ShowPlace(w.ctx, as(kim), g, false))
		faces := func(person access.Viewer, g id.ID, want ...string) {
			t.Helper()
			all, err := w.Faces(w.ctx, person, []id.ID{g, other})
			w.ok(err)
			var got []string
			for _, x := range all[g] {
				got = append(got, x.Handle)
			}
			if !slices.Equal(got, want) {
				t.Errorf("the members are %v and not %v", got, want)
			}
		}
		faces(as(kim), g, "kim", "lan", "minh")
		faces(as(thu), other, "kim", "thu")
		faces(as(thu), g) // they are not in it
		_, err = w.Faces(w.ctx, access.Viewer{}, []id.ID{g})
		w.kind(errs.SignIn, err)
		_, err = w.Sights(w.ctx, access.Viewer{})
		w.kind(errs.SignIn, err)

		w.ok(w.SetGoal(w.ctx, as(kim), g, Aim{Thing: chapter}))
		goal(lan, chapter, 0, false)

		// Nobody is shown who did not say so, and a person who is not in the group sees nothing.
		w.ok(w.ShowPlace(w.ctx, as(minh), g, true))
		w.ok(w.ShowPlace(w.ctx, as(lan), g, true))
		goal(kim, chapter, 0, false, lan, minh)
		goal(lan, chapter, 0, true, lan, minh)
		_, err = w.Goal(w.ctx, as(thu), g)
		w.kind(errs.Denied, err)
		w.kind(errs.Denied, w.ShowPlace(w.ctx, as(thu), g, true))
		w.ok(w.ShowPlace(w.ctx, as(minh), g, false))
		goal(minh, chapter, 0, false, lan)

		// Who leaves and comes back must say it again.
		w.ok(w.Leave(w.ctx, as(lan), g))
		w.in(g, lan)
		goal(lan, chapter, 0, false)

		w.kind(errs.Denied, w.EndGoal(w.ctx, as(lan), g))
		w.ok(w.EndGoal(w.ctx, as(kim), g))
		goal(lan, ref.Ref{}, 0, false)

		w.ok(w.SetGoal(w.ctx, as(kim), g, aim))
		w.ok(w.Delete(w.ctx, as(kim), g))
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT COUNT(*) FROM group_goal")
			if n != 0 {
				t.Error("the goal of a deleted group stays")
			}
			return err
		}))
	})
}
