// Package groupweb has the pages of groups.
package groupweb

import (
	"cmp"
	"context"
	"embed"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// Find returns the person with a handle, as account.Service.Find does. It is necessary.
	Find func(ctx context.Context, handle string) (id.ID, error)

	// URL is the address of the site, for the links of the invites. When it is empty, the address of the request is used.
	URL string

	// Report shows the link to the form that tells the moderators about a group.
	Report bool

	// Places returns the pages of some channels. A channel without one is not in the list on the page of its group. Without this function there is no list.
	Places func(ctx context.Context, v access.Viewer, channels []group.Channel) (map[id.ID]Place, error)

	// Settings has the address of the page where a member sets a kind of channel for themselves, by the name of the kind.
	Settings map[string]string

	// Hooks returns the address of the page with the webhooks of a channel, or nothing for a kind of channel that has none. Only a person who can manage the channel sees the link.
	Hooks func(c group.Channel) string

	// News returns what is new in a group, for a member on its page. It gets the members only when the group has at most 50. Without this function the page has the members and the channels.
	News func(r *http.Request, people []id.ID, channels []group.Channel) (News, error)

	// Reading has the books for the goal of a group. Without it a group has no goal.
	Reading Reading

	// Room returns the address where the members talk about the chapter of the goal. It gets the channels that the viewer sees, and returns nothing when none of them is for it.
	Room func(channels []group.Channel) string

	// Study returns an area for a member with what the group can do together now, as roomweb.Web.Line does. Without it there is none.
	Study func(r *http.Request, group id.ID) (template.HTML, error)

	// Now returns a line with the people who learn at the same time in a group at this moment, as roomweb.Web.Now does, or nothing. Without it the lists of groups do not say it.
	Now func(r *http.Request, group id.ID) (template.HTML, error)

	// Sheet returns the address of the sheet with which a person sends an invite to others, and the preview of the invite on other networks, as shareweb.Web.Invite does. Without it the page of the invites has only their addresses.
	Sheet func(r *http.Request, code string) (string, *ui.Preview, error)

	// SignUp is the page where a visitor makes an account, or empty when not everybody can. It gets the address of the invite in "next".
	SignUp string
}

// News has parts of other features for the page of a group. Each part in the middle is an area, and each part at the side is a section.
type News struct{ Main, Side template.HTML }

// Place is the page of a channel.
type Place struct {
	URL  string
	News int // things in the channel that the viewer did not read
}

// Web is the feature with the pages.
type Web struct {
	s   *group.Service
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *group.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Find == nil {
		return nil, errs.New(errs.Internal, "groupweb: the options need Find")
	}
	web, err := u.Web("group", files, ui.Link{URL: "/groups", Key: "g p", Word: "groups", Icon: "groups", Order: 31, Group: "people", Writes: true, Also: []string{"/join", "/channels"}},
		ui.Link{URL: "/groups/new", Word: "group", Icon: "groups", Order: 86, New: true})
	if err != nil {
		return nil, err
	}
	need := []string{"role_teacher", "role_assistant", "role_moderator"}
	for _, r := range s.Used().Names() {
		need = append(need, "right_"+r)
	}
	for _, what := range group.Acts() {
		need = append(need, "did_"+what)
		if strings.HasPrefix(what, "channel_") {
			need = append(need, "did_"+what+"_closed")
		}
	}
	if err := web.Need(need...); err != nil {
		return nil, err
	}
	return &Web{s, web, opt}, nil
}

// Name returns "group.web".
func (a *Web) Name() string { return "group.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /groups", a.groups)
	m.Page("GET /groups/new", a.newPage, httpx.Member())
	m.Page("POST /groups", a.create)
	m.Page("GET /groups/{id}", a.group)
	m.Page("POST /groups/{id}/join", a.join)
	m.Page("GET /groups/{id}/edit", a.editPage, httpx.Member())
	m.Page("POST /groups/{id}/edit", a.edit)
	if a.opt.Reading != nil {
		m.Page("GET /groups/{id}/goal", a.goalPage, httpx.Member())
		m.Page("POST /groups/{id}/goal", a.setGoal)
		m.Page("POST /groups/{id}/place", a.setPlace)
		m.Page("GET /groups/friend", a.friendPage, httpx.Member())
		m.Page("POST /groups/friend", a.friend)
	}
	m.Page("GET /groups/{id}/members", a.members, httpx.Member())
	m.Page("POST /groups/{id}/members", a.act)
	m.Page("GET /groups/{id}/members/{handle}", a.member, httpx.Member())
	m.Page("GET /groups/{id}/members/{handle}/owner", a.handPage, httpx.Member())
	m.Page("GET /groups/{id}/roles", a.roles, httpx.Member())
	m.Page("POST /groups/{id}/roles", a.role)
	m.Page("GET /groups/{id}/roles/new", a.rolePage, httpx.Member())
	m.Page("GET /groups/{id}/roles/{role}", a.rolePage, httpx.Member())
	m.Page("POST /groups/{id}/roles/{role}", a.role)
	m.Page("GET /groups/{id}/channels/new", a.newChannel, httpx.Member())
	m.Page("POST /groups/{id}/channels", a.makeChannel)
	m.Page("GET /channels/{id}", a.enter)
	m.Page("GET /channels/{id}/about", a.aboutChannel)
	m.Page("GET /channels/{id}/edit", a.editChannel, httpx.Member())
	m.Page("POST /channels/{id}/edit", a.changeChannel)
	m.Page("GET /channels/{id}/delete", a.sureChannel, httpx.Member())
	m.Page("POST /channels/{id}/delete", a.deleteChannel)
	m.Page("GET /channels/{id}/rights", a.rights, httpx.Member())
	m.Page("POST /channels/{id}/rights", a.setSight)
	m.Page("GET /channels/{id}/rights/{who}", a.rulePage, httpx.Member())
	m.Page("POST /channels/{id}/rights/{who}", a.setRule)
	m.Page("GET /groups/{id}/record", a.record, httpx.Member())
	m.Page("GET /groups/{id}/invites", a.invites, httpx.Member())
	m.Page("POST /groups/{id}/invites", a.invite)
	m.Page("POST /groups/{id}/invites/share", a.send)
	m.Page("GET /groups/{id}/leave", a.sure("leave"), httpx.Member())
	m.Page("POST /groups/{id}/leave", a.leave)
	m.Page("GET /groups/{id}/delete", a.sure("delete"), httpx.Member())
	m.Page("POST /groups/{id}/delete", a.delete)
	m.Page("GET /join/{code}", a.lookPage)
	m.Page("POST /join/{code}", a.use)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

var errPage = errs.New(errs.NotFound, "this page does not exist")

// number reads the id in the address. A broken one is a page that does not exist.
func number(r *http.Request) (id.ID, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return 0, errPage
	}
	return x, nil
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

type groupsData struct {
	Mine          []mine
	Asked, Public []group.Group
	Next          id.ID
	Later         bool // not the first page of the public groups
	Books         bool // a person can read a chapter with a friend
}

// mine is a group of the viewer in the list.
type mine struct {
	group.Group
	ui.Faces
	Reads *reads        // what its people read together, or nil
	New   bool          // it has something that the viewer did not read
	Now   template.HTML // who learns there at this moment, or nothing
}

// reads is the chapter of a goal and its last day.
type reads struct {
	Chapter
	when
}

const (
	maxNews  = 30 // the largest number of groups for which the list says what is new, because each one needs some questions to the database
	maxToday = 3  // the groups on the page of the day
)

// aims returns what the groups of the viewer read, or nothing on a site without books.
func (a *Web) aims(r *http.Request) (map[id.ID]group.Aim, error) {
	if a.opt.Reading == nil {
		return nil, nil
	}
	list, err := a.s.Sights(r.Context(), viewer(r))
	out := make(map[id.ID]group.Aim, len(list))
	for _, x := range list {
		out[x.Group] = x.Aim
	}
	return out, err
}

// mine returns the groups of the viewer with what the list shows of them.
func (a *Web) mine(r *http.Request, groups []group.Group, aims map[id.ID]group.Aim) ([]mine, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	ctx, v := r.Context(), viewer(r)
	all := make([]id.ID, len(groups))
	for i, g := range groups {
		all[i] = g.ID
	}
	faces, err := a.s.Faces(ctx, v, all)
	if err != nil {
		return nil, err
	}
	out := make([]mine, len(groups))
	for i, g := range groups {
		m := mine{Group: g, Faces: ui.Faces{People: faces[g.ID], More: max(0, g.Members-len(faces[g.ID]))}}
		if aim, ok := aims[g.ID]; ok {
			c, ok, err := a.opt.Reading.Chapter(r, aim.Thing)
			if err != nil {
				return nil, err
			}
			if ok {
				m.Reads = &reads{c, until(aim.Until, today(v))}
			}
		}
		if len(groups) <= maxNews {
			if err := a.happens(r, &m); err != nil {
				return nil, err
			}
		}
		out[i] = m
	}
	return out, nil
}

// happens adds what is new in a group, and who learns there now.
func (a *Web) happens(r *http.Request, m *mine) (err error) {
	if a.opt.Now != nil {
		if m.Now, err = a.opt.Now(r, m.ID); err != nil {
			return err
		}
	}
	if a.opt.Places == nil {
		return nil
	}
	channels, err := a.s.Channels(r.Context(), viewer(r), m.ID)
	if err != nil {
		return err
	}
	places, err := a.opt.Places(r.Context(), viewer(r), channels)
	for _, p := range places {
		m.New = m.New || p.News > 0
	}
	return err
}

// Today returns an area with the groups of the viewer for the page of their day: first the ones that read a chapter, and then the ones where something happens. It is empty when there is no such group.
func (a *Web) Today(r *http.Request) (template.HTML, error) {
	in, _, err := a.s.Mine(r.Context(), viewer(r))
	if err != nil || len(in) == 0 {
		return "", err
	}
	aims, err := a.aims(r)
	if err != nil {
		return "", err
	}
	now := today(viewer(r))
	for g, aim := range aims {
		if aim.Until != 0 && aim.Until < now {
			delete(aims, g) // it is over, so it is not for this day
		}
	}
	// The goal with the nearest day is first, and a goal without a day is after the ones with a day.
	rank := func(g group.Group) int {
		aim, ok := aims[g.ID]
		switch {
		case !ok:
			return math.MaxInt
		case aim.Until == 0:
			return math.MaxInt - 1
		}
		return int(aim.Until)
	}
	slices.SortStableFunc(in, func(a, b group.Group) int { return cmp.Compare(rank(a), rank(b)) })
	list, err := a.mine(r, in[:min(len(in), maxToday)], aims)
	if err != nil {
		return "", err
	}
	list = slices.DeleteFunc(list, func(m mine) bool { return m.Reads == nil && !m.New && m.Now == "" })
	if len(list) == 0 {
		return "", nil
	}
	return a.web.Part(r, "today", list)
}

func (a *Web) groups(w http.ResponseWriter, r *http.Request) (err error) {
	v, d := viewer(r), groupsData{}
	before, _ := id.Parse(r.URL.Query().Get("before"))
	d.Later, d.Books = before != 0, a.opt.Reading != nil && v.SignedIn()
	if v.SignedIn() && !d.Later {
		in, asked, err := a.s.Mine(r.Context(), v)
		if err != nil {
			return err
		}
		aims, err := a.aims(r)
		if err != nil {
			return err
		}
		if d.Mine, err = a.mine(r, in, aims); err != nil {
			return err
		}
		d.Asked = asked
	}
	p, err := a.s.Public(r.Context(), v, before)
	if err != nil {
		return err
	}
	// A group that the viewer asked is in the list above.
	d.Public, d.Next = slices.DeleteFunc(p.Groups, func(g group.Group) bool { return g.Asked && !d.Later }), p.Next
	return a.web.Show(w, r, "groups", d)
}

// form is a new group, or the change of one.
type form struct {
	Group     *group.Group // the one that changes
	Name      string
	About     string
	Rules     string
	Door      group.Door
	Template  group.Template
	Templates []group.Template
	Doors     []group.Door
}

func read(f url.Values) form {
	return form{
		Name: f.Get("name"), About: f.Get("about"), Rules: f.Get("rules"), Door: group.Door(f.Get("door")), Template: group.Template(f.Get("template")),
		Templates: group.Templates(), Doors: group.Doors(),
	}
}

func (a *Web) newPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "form", read(url.Values{"template": {string(group.Circle)}}))
}

func (a *Web) create(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := read(f)
	g, err := a.s.Create(r.Context(), viewer(r), group.Draft{Name: d.Name, About: d.About, Template: d.Template, Names: a.firstNames(r)})
	if err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	return to(w, r, group.URL(g.ID))
}

// firstNames has the names of the first channels and roles in the language of the viewer.
func (a *Web) firstNames(r *http.Request) map[string]string {
	return map[string]string{
		"Teacher": a.web.Word(r, "role_teacher"), "Assistant": a.web.Word(r, "role_assistant"), "Moderator": a.web.Word(r, "role_moderator"),
		"Plan": a.web.Word(r, "first_plan"), "Talk": a.web.Word(r, "first_talk"), "Notes": a.web.Word(r, "first_notes"),
		"Announcements": a.web.Word(r, "first_announcements"), "Questions": a.web.Word(r, "first_questions"), "Off topic": a.web.Word(r, "first_off_topic"),
	}
}

type groupData struct {
	group.Group
	People []group.Member // the first members, for a member
	More   bool           // there are more members
	Report bool
	Words  string // of a person who asks to join
	Parts  []part // the channels, when the tabs do not have all of them
	Makes  bool   // the viewer can make a channel
	News   News
	Goal   *goal
	Study  template.HTML
	Sends  bool // the site has a sheet for an invite
}

// part is a heading with its channels. The first one has no name.
type part struct {
	Name     string
	Channels []channel
}

type channel struct {
	group.Channel
	Place
}

func (d groupData) URL() string { return group.URL(d.ID) }

// Goes reports whether the page has a section for the viewer to read next. It is then the first thing to do there.
func (d groupData) Goes() bool { return d.Goal != nil && d.Goal.Next != nil }

// Any reports whether the viewer has something to do with the other members.
func (d groupData) Any() bool { return d.Rights&(group.Remove|group.ManageRoles) != 0 }

func (d groupData) MayInvite() bool { return d.Rights.Has(group.Invite) }

func (d groupData) MayAccept() bool { return d.Rights.Has(group.Accept) }

func (d groupData) MayRemove() bool { return d.Rights.Has(group.Remove) }

// MayRoles reports whether the viewer can change roles.
func (d groupData) MayRoles() bool { return d.Rights.Has(group.ManageRoles) }

// Sorts reports whether the viewer sees more than one list of people.
func (d groupData) Sorts() bool { return d.MayAccept() || d.MayRemove() }

func (a *Web) one(r *http.Request) (d groupData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	d.Sends = a.opt.Sheet != nil
	d.Group, err = a.s.Get(r.Context(), viewer(r), x)
	return d, err
}

func (a *Web) group(w http.ResponseWriter, r *http.Request) error {
	d, err := a.full(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "group", d)
}

const firstMembers = 12

func (a *Web) full(r *http.Request) (d groupData, err error) {
	if d, err = a.one(r); err != nil {
		return d, err
	}
	d.Report = a.opt.Report && viewer(r).SignedIn() && !d.Mine
	d.Makes = a.makes(d)
	list, err := a.channels(r, d.Group)
	if err != nil {
		return d, err
	}
	if len(list) >= maxTabs || slices.ContainsFunc(list, func(c channel) bool { return c.Heading != "" }) {
		d.Parts = parts(list)
	}
	if !d.Member {
		return d, nil
	}
	if d.People, _, err = a.s.Members(r.Context(), viewer(r), d.ID, 0); err != nil {
		return d, err
	}
	channels := make([]group.Channel, len(list))
	for i, c := range list {
		channels[i] = c.Channel
	}
	if a.opt.News != nil {
		var people []id.ID
		if len(d.People) == d.Members {
			for _, m := range d.People {
				people = append(people, m.ID)
			}
		}
		if d.News, err = a.opt.News(r, people, channels); err != nil {
			return d, err
		}
	}
	if d.Goal, err = a.goal(r, d, channels); err != nil {
		return d, err
	}
	if a.opt.Study != nil {
		if d.Study, err = a.opt.Study(r, d.ID); err != nil {
			return d, err
		}
	}
	if d.More = d.Members > firstMembers; d.More {
		d.People = d.People[:min(len(d.People), firstMembers)]
	}
	return d, nil
}

// channels returns the channels of a group that have a page.
func (a *Web) channels(r *http.Request, g group.Group) (out []channel, err error) {
	if a.opt.Places == nil || !g.Reads() {
		return nil, nil
	}
	list, err := a.s.Channels(r.Context(), viewer(r), g.ID)
	if err != nil {
		return nil, err
	}
	places, err := a.opt.Places(r.Context(), viewer(r), list)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if p, ok := places[c.ID]; ok {
			out = append(out, channel{c, p})
		}
	}
	return out, nil
}

func parts(list []channel) (out []part) {
	for _, c := range list {
		if len(out) == 0 || out[len(out)-1].Name != c.Heading {
			out = append(out, part{Name: c.Heading})
		}
		last := &out[len(out)-1]
		last.Channels = append(last.Channels, c)
	}
	return out
}

// maxTabs is the most tabs above the pages of a group, with the one of the group. A person finds the other channels in the list on the page of the group.
const maxTabs = 8

// Tabs returns the page of a group and the pages of its channels as tabs, when the request is for one of them and the address is the one of the group. It fits in ui.Options.
func (a *Web) Tabs(r *http.Request, address string) ([]ui.NavItem, error) {
	name, ok := strings.CutPrefix(address, "/groups/")
	x, _ := id.Parse(name) // zero for a name that is not an id
	if !ok || x == 0 {
		return nil, nil
	}
	g, err := a.s.Get(r.Context(), viewer(r), x)
	if errs.KindOf(err) == errs.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	list, err := a.channels(r, g)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	tabs := []ui.NavItem{{URL: address, Text: a.web.Word(r, "front")}}
	for _, c := range list[:min(len(list), maxTabs-1)] {
		tabs = append(tabs, ui.NavItem{URL: c.URL, Text: c.Name, Count: c.News})
	}
	for i, t := range tabs {
		if r.URL.Path == t.URL || r.URL.Path == t.URL+"/all" {
			tabs[i].Here = true
			return tabs, nil
		}
	}
	return nil, nil
}

func (a *Web) join(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	e := group.Entry{Words: f.Get("words"), Agree: f.Has("agree")}
	if _, err := a.s.Join(r.Context(), viewer(r), x, e); err != nil {
		d, broken := a.full(r)
		if broken != nil {
			return broken
		}
		d.Words = e.Words
		return a.web.Fail(w, r, "group", d, err)
	}
	return to(w, r, group.URL(x))
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.runs(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "form", d)
}

// runs returns the form for a person who may change the group.
func (a *Web) runs(r *http.Request) (form, error) {
	d, err := a.one(r)
	if err == nil && !d.Runs {
		err = errs.New(errs.Denied, "only the owner of the group can do this")
	}
	g := d.Group
	return form{Group: &g, Name: g.Name, About: g.About, Rules: g.Rules, Door: g.Door, Doors: group.Doors()}, err
}

func (a *Web) edit(w http.ResponseWriter, r *http.Request) error {
	old, err := a.runs(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := read(f)
	d.Group = old.Group
	if _, err := a.s.Change(r.Context(), viewer(r), d.Group.ID, group.Change{Name: &d.Name, About: &d.About, Rules: &d.Rules, Door: &d.Door}); err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	return to(w, r, group.URL(d.Group.ID))
}

type membersData struct {
	groupData
	Side string // members, waiting or removed
	Asks []group.Ask
	Outs []group.Out
	Next id.ID
}

func (a *Web) members(w http.ResponseWriter, r *http.Request) error {
	g, err := a.one(r)
	if err != nil {
		return err
	}
	ctx, v, d := r.Context(), viewer(r), membersData{groupData: g, Side: r.URL.Query().Get("list")}
	page, _ := id.Parse(r.URL.Query().Get("page"))
	switch d.Side {
	case "waiting":
		d.Asks, d.Next, err = a.s.Asks(ctx, v, g.ID, page)
	case "removed":
		d.Outs, d.Next, err = a.s.Outs(ctx, v, g.ID, page)
	default:
		d.Side = "members"
		d.People, d.Next, err = a.s.Members(ctx, v, g.ID, page)
	}
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "members", d)
}

// act does something with a member, or with a person who waits or was removed. The button of the form names it.
func (a *Web) act(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	ctx, v := r.Context(), viewer(r)
	person, err := a.opt.Find(ctx, f.Get("handle"))
	if err != nil {
		return err
	}
	people := group.URL(x) + "/members"
	back := people
	switch do := f.Get("do"); do {
	case "accept", "refuse":
		back += "?list=waiting"
		err = a.s.Answer(ctx, v, x, person, do == "accept")
	case "return":
		back += "?list=removed"
		err = a.s.Return(ctx, v, x, person)
	case "remove":
		err = a.s.Remove(ctx, v, x, person)
	case "co", "not_co":
		back += "/" + url.PathEscape(f.Get("handle"))
		err = a.s.Co(ctx, v, x, person, do == "co")
	case "give", "take":
		back += "/" + url.PathEscape(f.Get("handle"))
		role, broken := id.Parse(f.Get("role"))
		if broken != nil {
			return errPage
		}
		err = a.s.Give(ctx, v, x, person, role, do == "give")
	case "owner":
		err = a.s.Hand(ctx, v, x, person)
	default:
		err = errPage
	}
	if err != nil {
		return err
	}
	return to(w, r, back)
}

// place is a role with the answer whether the member has it and whether the viewer can change this.
type place struct {
	group.Role
	Has, Can bool
}

type memberData struct {
	groupData
	Person group.Member
	Places []place
	Remove bool // the viewer can remove the person
	Why    []reason
}

type reason struct {
	group.Reason
	By string // the names of the roles
}

func (a *Web) personIn(r *http.Request) (d memberData, err error) {
	if d.groupData, err = a.one(r); err != nil {
		return d, err
	}
	ctx, v := r.Context(), viewer(r)
	person, err := a.opt.Find(ctx, r.PathValue("handle"))
	if err != nil {
		return d, err
	}
	d.Person, err = a.s.Member(ctx, v, d.ID, person)
	return d, err
}

func reasons(all []group.Reason) (out []reason) {
	for _, x := range all {
		out = append(out, reason{x, strings.Join(x.Roles, ", ")})
	}
	return out
}

func (a *Web) member(w http.ResponseWriter, r *http.Request) error {
	d, err := a.personIn(r)
	if err != nil {
		return err
	}
	ctx, v := r.Context(), viewer(r)
	d.Remove = d.Person.Under && d.Rights.Has(group.Remove)
	if d.MayRoles() || d.Person.ID == v.User {
		all, err := a.s.Explain(ctx, v, d.ID, d.Person.ID)
		if err != nil {
			return err
		}
		d.Why = reasons(all)
	}
	if d.MayRoles() {
		roles, err := a.s.Roles(ctx, v, d.ID)
		if err != nil {
			return err
		}
		me, err := a.s.Member(ctx, v, d.ID, v.User)
		if err != nil {
			return err
		}
		change := d.Person.Under || d.Runs && d.Person.ID == v.User
		for _, x := range roles {
			d.Places = append(d.Places, place{x, slices.ContainsFunc(d.Person.Roles, func(o group.Role) bool { return o.ID == x.ID }), change && below(d.Group, me, x)})
		}
	}
	return a.web.Show(w, r, "member", d)
}

// below reports whether a role is one that the viewer can give. The service checks it again.
func below(g group.Group, me group.Member, x group.Role) bool {
	return g.Runs || len(me.Roles) > 0 && x.Place < me.Roles[0].Place && g.Rights.Has(x.Rights)
}

func (a *Web) handPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.personIn(r)
	if err == nil && (!d.Mine || d.Person.Owner) {
		err = errPage
	}
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "owner", d)
}

type invitesData struct {
	groupData
	Site  string
	List  []group.Link
	Roles []group.Role // that a new member can get
	Uses  string
	Days  int
	Role  id.ID
	Terms []int // the days that a person can choose
}

// RoleOf returns the name of the role that an invite gives.
func (d invitesData) RoleOf(l group.Link) string {
	for _, x := range d.Roles {
		if x.ID == l.Role {
			return x.Name
		}
	}
	return ""
}

func (a *Web) invitesOf(r *http.Request) (d invitesData, err error) {
	if d.groupData, err = a.one(r); err != nil {
		return d, err
	}
	ctx, v := r.Context(), viewer(r)
	d.Site, d.Uses, d.Days, d.Terms = httpx.Site(r, a.opt.URL), "10", 7, []int{1, 7, 30, group.MaxDays}
	if d.List, err = a.s.Invites(ctx, v, d.ID); err != nil || !d.MayRoles() {
		return d, err
	}
	me, err := a.s.Member(ctx, v, d.ID, v.User)
	if err != nil {
		return d, err
	}
	d.Roles, err = a.s.Roles(ctx, v, d.ID)
	d.Roles = slices.DeleteFunc(d.Roles, func(x group.Role) bool { return !below(d.Group, me, x) })
	return d, err
}

func (a *Web) invites(w http.ResponseWriter, r *http.Request) error {
	d, err := a.invitesOf(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "invites", d)
}

// invite makes an invite, or ends one.
func (a *Web) invite(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	at := group.URL(x) + "/invites"
	if code := f.Get("end"); code != "" {
		if err := a.s.EndInvite(r.Context(), viewer(r), x, code); err != nil {
			return err
		}
		return to(w, r, at+"?done=ended")
	}
	var p group.Pass
	var wrong error
	if p.Uses, err = strconv.Atoi(f.Get("uses")); err != nil || p.Uses < 1 {
		wrong = errs.Field("uses", "an invite is for 1 to %d people", group.MaxUses)
	}
	if p.Days, err = strconv.Atoi(f.Get("days")); err != nil || p.Days < 1 {
		wrong = errs.Field("days", "an invite works for 1 to %d days", group.MaxDays)
	}
	if role := f.Get("role"); role != "" {
		if p.Role, err = id.Parse(role); err != nil {
			return errPage
		}
	}
	if wrong == nil {
		_, wrong = a.s.Invite(r.Context(), viewer(r), x, p)
	}
	if wrong != nil {
		d, err := a.invitesOf(r)
		if err != nil {
			return err
		}
		d.Uses, d.Days, d.Role = f.Get("uses"), p.Days, p.Role
		return a.web.Fail(w, r, "invites", d, wrong)
	}
	return to(w, r, at+"?done=made")
}

// sure is the page before an action that nobody can take back.
func (a *Web) sure(page string) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		d, err := a.one(r)
		if err != nil {
			return err
		}
		if !d.Member || page == "delete" && !d.Mine {
			return errPage
		}
		return a.web.Show(w, r, page, d)
	}
}

func (a *Web) leave(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	if err := a.s.Leave(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, "/groups")
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, "/groups")
}
