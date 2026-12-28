package groupweb

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

func channelURL(channel id.ID) string { return "/channels/" + channel.String() }

// AboutChannel is the address of the page about a channel. It tells who can see the channel and what the viewer can do in it.
func AboutChannel(channel id.ID) string { return channelURL(channel) + "/about" }

var errRight = errs.New(errs.Denied, "you do not have the right to do this in the group")

// channelData is what all pages of one channel have.
type channelData struct {
	groupData
	Channel group.Channel
	Why     []reason // what the viewer or another member can do in the channel

	Settings string // the page where the viewer sets this kind of channel for themselves
	Hooks    string // the page with the webhooks
}

func (d channelData) At() string { return channelURL(d.Channel.ID) }

// MayChange reports whether the viewer can change the words and the place of the channel.
func (d channelData) MayChange() bool { return d.Member && d.Rights.Has(group.ManageChannels) }

// oneChannel returns the channel in the address, for a viewer who has some rights in the group.
func (a *Web) oneChannel(r *http.Request, need group.Rights) (d channelData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	if d.Channel, err = a.s.Channel(r.Context(), viewer(r), x); err != nil {
		return d, err
	}
	if d.Group, err = a.s.Get(r.Context(), viewer(r), d.Channel.Group); err != nil {
		return d, err
	}
	if d.Member {
		d.Settings = a.opt.Settings[d.Channel.Kind]
	}
	if a.opt.Hooks != nil && d.MayChange() {
		d.Hooks = a.opt.Hooks(d.Channel)
	}
	if need != 0 && (!d.Member || !d.Rights.Has(need)) {
		err = errRight
	}
	return d, err
}

// enter leads to the page with the things in the channel. A kind without a page has only the page about the channel.
func (a *Web) enter(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneChannel(r, 0)
	if err != nil {
		return err
	}
	if a.opt.Places != nil {
		places, err := a.opt.Places(r.Context(), viewer(r), []group.Channel{d.Channel})
		if err != nil {
			return err
		}
		if p, ok := places[d.Channel.ID]; ok {
			return to(w, r, p.URL)
		}
	}
	return to(w, r, AboutChannel(d.Channel.ID))
}

func (a *Web) aboutChannel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneChannel(r, 0)
	if err != nil {
		return err
	}
	if v := viewer(r); d.Member {
		all, err := a.s.ExplainIn(r.Context(), v, d.Channel.ID, v.User)
		if err != nil {
			return err
		}
		d.Why = reasons(all)
	}
	return a.web.Show(w, r, "channel", d)
}

// makes reports whether the viewer can make a channel that has a page.
func (a *Web) makes(d groupData) bool {
	return d.Member && d.Rights.Has(group.ManageChannels) && a.opt.Places != nil && a.s.HasChannels()
}

// sight is the part of a form that says who can see a channel.
type sight struct {
	Some  bool // only some roles, and not all members
	Roles []place
}

// Sight returns the part itself, for the template of the form.
func (s sight) Sight() sight { return s }

// sees returns the answer that the rules of a channel give now. A box is closed when the viewer cannot change the role.
func (a *Web) sees(r *http.Request, d groupData, rules []group.Rule) (s sight, err error) {
	ctx, v := r.Context(), viewer(r)
	roles, err := a.s.Roles(ctx, v, d.ID)
	if err != nil {
		return s, err
	}
	me, err := a.s.Member(ctx, v, d.ID, v.User)
	if err != nil {
		return s, err
	}
	s.Some = ruleOf(rules, group.Rule{}).Deny.Has(group.View)
	for _, x := range roles {
		has := ruleOf(rules, group.Rule{Role: x.ID}).Allow.Has(group.View)
		s.Roles = append(s.Roles, place{x, has, reaches(d.Group, me, x) || !has && same(me, x)})
	}
	return s, nil
}

// reaches reports whether a role is below the viewer.
func reaches(g group.Group, me group.Member, x group.Role) bool {
	return g.Runs || len(me.Roles) > 0 && x.Place < me.Roles[0].Place
}

// same reports whether a role is as high as the viewer. The viewer can give something to it, and cannot take something away.
func same(me group.Member, x group.Role) bool {
	return len(me.Roles) > 0 && x.Place == me.Roles[0].Place
}

// ruleOf returns the rule for the same role or person, or an empty one for them.
func ruleOf(rules []group.Rule, who group.Rule) group.Rule {
	for _, r := range rules {
		if r.Role == who.Role && r.Person == who.Person {
			return r
		}
	}
	return group.Rule{Role: who.Role, Person: who.Person}
}

// choose reads the form into the sight and returns the rules that change. The choice of the roles stays when all members can see the channel.
func (s *sight) choose(f url.Values, rules []group.Rule) (out []group.Rule) {
	s.Some = f.Get("sees") == "some"
	every := ruleOf(rules, group.Rule{})
	every.Deny &^= group.View
	if s.Some {
		every.Allow &^= group.View
		every.Deny |= group.View
	}
	out = append(out, every)
	for i := range s.Roles {
		x := &s.Roles[i]
		if !x.Can || !s.Some {
			continue
		}
		x.Has = slices.Contains(f["role"], x.ID.String())
		o := ruleOf(rules, group.Rule{Role: x.ID})
		o.Allow &^= group.View
		if x.Has {
			o.Allow |= group.View
			o.Deny &^= group.View
		}
		out = append(out, o)
	}
	return out
}

// channelForm is a new channel, or the change of one.
type channelForm struct {
	channelData
	sight
	Label    string // the name in the form
	Kind     string
	Kinds    []group.Kind // the ones to choose from. A channel keeps its kind
	Words    string
	Heading  string
	Headings []string // the ones that the group has
	Up, Down bool     // the channel can move
}

// channelForm fills the parts that do not come from the channel itself.
func (a *Web) channelForm(r *http.Request, d channelData) (f channelForm, err error) {
	f = channelForm{channelData: d, Label: d.Channel.Name, Words: d.Channel.About, Heading: d.Channel.Heading}
	list, err := a.s.Channels(r.Context(), viewer(r), d.ID)
	if err != nil {
		return f, err
	}
	for i, c := range list {
		if c.Heading != "" && !slices.Contains(f.Headings, c.Heading) {
			f.Headings = append(f.Headings, c.Heading)
		}
		if c.ID == d.Channel.ID {
			f.Up = i > 0 && list[i-1].Heading == c.Heading
			f.Down = i+1 < len(list) && list[i+1].Heading == c.Heading
		}
	}
	if d.Channel.ID == 0 && d.MayRoles() {
		f.sight, err = a.sees(r, d.groupData, nil)
	}
	return f, err
}

func (f *channelForm) read(v url.Values) {
	f.Label, f.Words, f.Heading = v.Get("name"), v.Get("about"), v.Get("heading")
}

func (a *Web) blankChannel(r *http.Request) (f channelForm, err error) {
	g, err := a.one(r)
	if err == nil && !a.makes(g) {
		err = errRight
	}
	if err != nil {
		return f, err
	}
	if f, err = a.channelForm(r, channelData{groupData: g}); err != nil {
		return f, err
	}
	f.Kinds = a.s.Offers()
	f.Kind = f.Kinds[0].Name
	return f, nil
}

func (a *Web) newChannel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.blankChannel(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "channel_form", d)
}

func (a *Web) makeChannel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.blankChannel(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d.read(f)
	d.Kind = cmp.Or(f.Get("kind"), d.Kind)
	n := group.NewChannel{Name: d.Label, About: d.Words, Heading: d.Heading, Kind: d.Kind}
	if rules := d.choose(f, nil); d.Some {
		n.Rules = rules
	}
	c, err := a.s.MakeChannel(r.Context(), viewer(r), d.ID, n)
	if err != nil {
		return a.web.Fail(w, r, "channel_form", d, err)
	}
	return to(w, r, channelURL(c.ID))
}

func (a *Web) formOf(r *http.Request) (f channelForm, err error) {
	d, err := a.oneChannel(r, group.ManageChannels)
	if err != nil {
		return f, err
	}
	return a.channelForm(r, d)
}

func (a *Web) editChannel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.formOf(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "channel_form", d)
}

// changeChannel saves the words of a channel, or moves it.
func (a *Web) changeChannel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.formOf(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	var change group.ChannelChange
	back := AboutChannel(d.Channel.ID)
	switch do := f.Get("do"); do {
	case "up", "down":
		change.Move = group.Move(do)
		back = group.URL(d.ID)
	default:
		d.read(f)
		change = group.ChannelChange{Name: &d.Label, About: &d.Words, Heading: &d.Heading}
	}
	if _, err := a.s.ChangeChannel(r.Context(), viewer(r), d.Channel.ID, change); err != nil {
		return a.web.Fail(w, r, "channel_form", d, err)
	}
	return to(w, r, back)
}

func (a *Web) sureChannel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneChannel(r, group.ManageChannels)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "channel_delete", d)
}

func (a *Web) deleteChannel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneChannel(r, group.ManageChannels)
	if err != nil {
		return err
	}
	if err := a.s.DeleteChannel(r.Context(), viewer(r), d.Channel.ID); err != nil {
		return err
	}
	return to(w, r, group.URL(d.ID))
}

// line is a role or a person in the list of the rules.
type line struct {
	Name   string
	Handle string // of a person
	URL    string // empty for a person who left
	Allow  string // the names of the rights
	Deny   string
}

type rightsData struct {
	channelData
	sight
	Lines  []line
	Asked  string // the handle in the form
	People []line
}

func (a *Web) rightsOf(r *http.Request) (d rightsData, rules []group.Rule, err error) {
	if d.channelData, err = a.oneChannel(r, group.ManageRoles); err != nil {
		return d, nil, err
	}
	ctx, v := r.Context(), viewer(r)
	if rules, err = a.s.Rules(ctx, v, d.Channel.ID); err != nil {
		return d, nil, err
	}
	if d.sight, err = a.sees(r, d.groupData, rules); err != nil {
		return d, nil, err
	}
	row := func(name, at string, x group.Rule) line {
		return line{Name: name, URL: d.At() + "/rights/" + at, Allow: a.names(r, x.Allow), Deny: a.names(r, x.Deny)}
	}
	d.Lines = append(d.Lines, row(a.web.Word(r, "all_members"), everybody, ruleOf(rules, group.Rule{})))
	for _, x := range d.Roles {
		d.Lines = append(d.Lines, row(x.Name, x.ID.String(), ruleOf(rules, group.Rule{Role: x.ID})))
	}
	people, err := a.s.Ruled(ctx, v, d.Channel.ID)
	for _, p := range people {
		x := row(p.Name, "@"+p.Handle, p.Rule)
		x.Handle = p.Handle
		if !p.Member {
			x.URL = ""
		}
		d.People = append(d.People, x)
	}
	return d, rules, err
}

// names returns the words for some rights.
func (a *Web) names(r *http.Request, some group.Rights) string {
	list := some.Names()
	for i, n := range list {
		list[i] = a.web.Word(r, "right_"+n)
	}
	return strings.Join(list, ", ")
}

func (a *Web) rights(w http.ResponseWriter, r *http.Request) error {
	d, _, err := a.rightsOf(r)
	if err != nil {
		return err
	}
	if d.Asked = strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("person")), "@"); d.Asked != "" {
		who, err := a.inGroup(r, d.ID, d.Asked)
		if err == nil {
			return to(w, r, d.At()+"/rights/@"+url.PathEscape(who.Handle))
		}
		if errs.KindOf(err) == errs.NotFound {
			err = errs.Field("person", "this person is not in the group")
		}
		return a.web.Fail(w, r, "rights", d, err)
	}
	return a.web.Show(w, r, "rights", d)
}

// setSight saves who can see the channel, or takes the rule of a person who left away.
func (a *Web) setSight(w http.ResponseWriter, r *http.Request) error {
	d, rules, err := a.rightsOf(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	var change []group.Rule
	if gone := f.Get("gone"); gone != "" {
		person, err := a.opt.Find(r.Context(), gone)
		if err != nil {
			return err
		}
		change = []group.Rule{{Person: person}}
	} else {
		change = d.choose(f, rules)
	}
	if err := a.s.SetRules(r.Context(), viewer(r), d.Channel.ID, change); err != nil {
		return a.web.Fail(w, r, "rights", d, err)
	}
	return to(w, r, d.At()+"/rights?done=saved")
}

// choice is one right in the form of a rule.
type choice struct {
	Name string
	Now  string // allow, deny or nothing
	Has  bool   // each member of the group has it
	Can  bool   // the viewer may change it
}

type ruleData struct {
	channelData
	Title   string
	All     bool
	Person  *group.Member
	Can     bool // the viewer may change something
	Rule    group.Rule
	Choices []choice
}

func (d ruleData) To() string {
	who := everybody
	switch {
	case d.Person != nil:
		who = "@" + d.Person.Handle
	case d.Rule.Role != 0:
		who = d.Rule.Role.String()
	}
	return d.At() + "/rights/" + who
}

func (a *Web) inGroup(r *http.Request, g id.ID, handle string) (group.Member, error) {
	person, err := a.opt.Find(r.Context(), handle)
	if err != nil {
		return group.Member{}, err
	}
	return a.s.Member(r.Context(), viewer(r), g, person)
}

// kind returns the rights that do something in the channel.
func (a *Web) kind(c group.Channel) (out group.Rights) {
	for _, k := range a.s.Offers() {
		if k.Name == c.Kind {
			out = k.Rights
		}
	}
	return out
}

func (d *ruleData) fill(shown group.Rights) {
	d.Choices = nil
	for _, r := range shown.Each() {
		c := choice{Name: r.Names()[0], Has: d.Everybody.Has(r), Can: d.Can && d.Channel.Rights.Has(r)}
		switch {
		case d.Rule.Allow.Has(r):
			c.Now = "allow"
		case d.Rule.Deny.Has(r):
			c.Now = "deny"
		}
		d.Choices = append(d.Choices, c)
	}
}

// oneRule returns the form for the role or the person in the address.
func (a *Web) oneRule(r *http.Request) (d ruleData, err error) {
	if d.channelData, err = a.oneChannel(r, group.ManageRoles); err != nil {
		return d, err
	}
	ctx, v, who := r.Context(), viewer(r), r.PathValue("who")
	me, err := a.s.Member(ctx, v, d.ID, v.User)
	if err != nil {
		return d, err
	}
	if handle, ok := strings.CutPrefix(who, "@"); ok {
		p, err := a.inGroup(r, d.ID, handle)
		if err != nil {
			return d, err
		}
		all, err := a.s.ExplainIn(ctx, v, d.Channel.ID, p.ID)
		if err != nil {
			return d, err
		}
		d.Person, d.Title, d.Rule.Person, d.Why = &p, p.Name, p.ID, reasons(all)
		d.Can = p.Under && !p.Co
	} else if who == everybody {
		d.All, d.Can, d.Title = true, true, a.web.Word(r, "all_members")
	} else {
		roles, err := a.s.Roles(ctx, v, d.ID)
		if err != nil {
			return d, err
		}
		i := slices.IndexFunc(roles, func(x group.Role) bool { return x.ID.String() == who })
		if i < 0 {
			return d, errPage
		}
		d.Rule.Role, d.Title = roles[i].ID, roles[i].Name
		d.Can = reaches(d.Group, me, roles[i]) || same(me, roles[i])
	}
	rules, err := a.s.Rules(ctx, v, d.Channel.ID)
	d.Rule = ruleOf(rules, d.Rule)
	d.fill(a.kind(d.Channel))
	return d, err
}

func (a *Web) rulePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneRule(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "rule", d)
}

func (a *Web) setRule(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneRule(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	// The page does not send the rights that the viewer cannot change, so they stay as they are.
	for _, x := range (a.kind(d.Channel) & d.Channel.Rights).Each() {
		name := x.Names()[0]
		if !f.Has(name) {
			continue
		}
		d.Rule.Allow &^= x
		d.Rule.Deny &^= x
		switch f.Get(name) {
		case "allow":
			d.Rule.Allow |= x
		case "deny":
			d.Rule.Deny |= x
		}
	}
	if err := a.s.SetRules(r.Context(), viewer(r), d.Channel.ID, []group.Rule{d.Rule}); err != nil {
		d.fill(a.kind(d.Channel))
		return a.web.Fail(w, r, "rule", d, err)
	}
	if d.Person != nil {
		return to(w, r, d.To()+"?done=saved")
	}
	return to(w, r, d.At()+"/rights?done=saved")
}
