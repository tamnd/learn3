// Package accountweb has the pages of accounts: sign up, sign in, the page of a person, and the settings.
package accountweb

import (
	"cmp"
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed assets pages words
var files embed.FS

// Parts has HTML for the page of a person. Each part can be empty.
type Parts struct {
	Numbers template.HTML // below the name
	Main    template.HTML // below the first area
	Side    template.HTML
}

// Options has what the pages need from the app.
type Options struct {
	// Cards fills the references in the text of a profile. Give it App.Cards.
	Cards ref.Lookup

	// Scopes returns what an API token can be allowed to do. Give it App.Scopes.
	Scopes func() []string

	// Export says that accountapi has the route for all data of a person.
	Export bool

	// Links is the page with the links that the person shared, as "/share/links". Without it, the settings do not lead there.
	Links string

	// Networks is the page with the accounts of the person on other networks, as "/settings/networks". Without it, the settings do not lead there.
	Networks string

	// Lists says that the site has the page /people/{handle}/lists, as listweb does.
	Lists bool

	// Feed says that the site has a feed for each person with the address /@{handle}/atom.xml, as blogweb does.
	Feed bool

	// Message is the address of a form for a message, to which the page of a person adds the handle, as "/direct/new?to=". Without it there is no button for it.
	Message string

	// Report says that the site has the page /report for a person, and /moderation/closed for a person whose account a moderator closed, as moderateweb does.
	Report bool

	// Person returns what other features have for the page of a person, as the posts of the person. The address of the page can have parameters for it.
	Person func(r *http.Request, person access.Person) (Parts, error)

	// Single is for a site of one person without a sign-in, see accountapi.Options.Single. Then there are only the profile and the API tokens in the settings, and no pages for a password, for invites or for other people.
	Single bool

	// Home is where a person goes after the sign-in, "/" when empty.
	Home string

	// Arrive returns where a new person goes, who came from the address next. It can let them into the group of an invite. Without it they go to next.
	Arrive func(ctx context.Context, person access.Viewer, next string) (string, error)
}

// Web is the feature with the pages.
type Web struct {
	s   *account.Service
	api *accountapi.API
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *account.Service, api *accountapi.API, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("account", files, ui.Link{URL: "/settings", Word: "settings", Icon: "settings", Order: 90, Menu: true})
	if err != nil {
		return nil, err
	}
	if opt.Home == "" {
		opt.Home = "/"
	}
	if opt.Scopes == nil {
		opt.Scopes = func() []string { return nil }
	}
	return &Web{s, api, u, web, opt}, nil
}

// Name returns "account.web".
func (a *Web) Name() string { return "account.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /{handle}", a.person)
	m.Page("GET /settings", a.profilePage, httpx.Member())
	m.Page("POST /settings", a.profile)
	if a.s.Pictures() {
		m.Page("POST /settings/picture", a.setPicture, httpx.Cost(3), httpx.MaxBody(blob.MaxPicture+1<<20))
		m.Page("POST /settings/picture/remove", a.removePicture)
	}
	m.Page("GET /settings/tokens", a.tokensPage, httpx.Member())
	m.Page("POST /settings/tokens", a.token)
	m.Page("POST /settings/tokens/{id}/end", a.endToken)
	if a.opt.Single {
		return
	}

	m.Page("GET /signin", a.signInPage)
	m.Page("POST /signin", a.signIn, httpx.Open(), httpx.Cost(5))
	m.Page("POST /signout", a.signOut)
	if a.s.HasKeys() {
		m.Page("POST /signin/key", a.signInKey, httpx.Open(), httpx.Cost(5))
		m.Page("GET /settings/keys", a.keyPage, httpx.Member())
		m.Page("POST /settings/keys", a.askNewKey, httpx.Cost(5))
		m.Page("POST /settings/keys/done", a.addKey)
		m.Page("POST /settings/keys/{id}/end", a.endKey)
	}
	if a.s.HasMail() {
		m.Page("GET /signin/mail", a.askLinkPage)
		m.Page("POST /signin/mail", a.askLink, httpx.Open(), httpx.Cost(20))
		m.Page("GET "+account.LinkPath+"{code}", a.linkPage)
		m.Page("POST "+account.LinkPath+"{code}", a.useLink, httpx.Open(), httpx.Cost(10))
		m.Page("GET /settings/mail", a.mailPage, httpx.Member())
		m.Page("POST /settings/mail", a.setAddress, httpx.Cost(20))
	}
	m.Page("GET /signup", a.signUpPage)
	m.Page("GET /invite/{code}", a.signUpPage)
	m.Page("POST /signup", a.signUp, httpx.Open(), httpx.Cost(10))

	m.Page("POST /people/{handle}", a.tie)
	m.Page("GET /settings/people", a.peoplePage, httpx.Member())
	m.Page("GET /settings/security", a.securityPage, httpx.Member())
	m.Page("POST /settings/password", a.password, httpx.Cost(5))
	m.Page("POST /settings/sessions/{id}/end", a.endSession)
	m.Page("GET /settings/invites", a.invitesPage, httpx.Member())
	m.Page("POST /settings/invites", a.invite)
	m.Page("POST /settings/invites/{code}/end", a.endInvite)
	m.Page("GET /settings/leave", a.leavePage, httpx.Member())
	m.Page("POST /settings/leave", a.leave, httpx.Cost(5))
}

func me(r *http.Request) id.ID { return access.From(r.Context()).User }

func device(r *http.Request) account.Device { return accountapi.Device(r.Context(), r.UserAgent()) }

// done goes back to a page after a form, and tells it what the form did.
func done(w http.ResponseWriter, r *http.Request, to, what string) error {
	if what != "" {
		to += "?done=" + what
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}

// form reads the fields. A field that is not there is empty.
func form(r *http.Request) (url.Values, error) {
	if err := r.ParseForm(); err != nil {
		return nil, errs.Wrap(errs.Invalid, err, "this form is broken")
	}
	return r.PostForm, nil
}

type signInData struct {
	Handle, Next string
	Home         string
	Closed       bool // a moderator closed the account, and the person can write to them
	Keys         bool // the site has passkeys
	Mail         bool // the site sends links by mail
}

func (a *Web) signInData(next string) signInData {
	return signInData{Home: a.opt.Home, Next: ui.Local(next, a.opt.Home), Keys: a.s.HasKeys(), Mail: a.s.HasMail()}
}

func (a *Web) signInPage(w http.ResponseWriter, r *http.Request) error {
	d := a.signInData(r.URL.Query().Get("next"))
	if access.From(r.Context()).SignedIn() {
		return done(w, r, d.Next, "")
	}
	return a.web.Show(w, r, "signin", d)
}

func (a *Web) signIn(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	d := a.signInData(f.Get("next"))
	d.Handle = f.Get("handle")
	token, err := a.s.SignIn(r.Context(), strings.TrimPrefix(d.Handle, "@"), f.Get("password"), device(r))
	if err != nil {
		d.Closed = a.opt.Report && errs.KindOf(err) == errs.Denied
		return a.web.Fail(w, r, "signin", d, err)
	}
	a.api.SignedIn(w, token)
	return done(w, r, d.Next, "")
}

// signInKey takes what the script of the page got from the browser.
func (a *Web) signInKey(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	d := a.signInData(f.Get("next"))
	token, err := a.s.SignInKey(r.Context(), []byte(f.Get("credential")), device(r))
	if err != nil {
		d.Closed = a.opt.Report && errs.KindOf(err) == errs.Denied
		return a.web.Fail(w, r, "signin", d, err)
	}
	a.api.SignedIn(w, token)
	return done(w, r, d.Next, "")
}

func (a *Web) signOut(w http.ResponseWriter, r *http.Request) error {
	if err := a.s.EndSession(r.Context(), me(r), access.From(r.Context()).Session); err != nil {
		return err
	}
	a.api.SignedOut(w)
	return done(w, r, "/", "")
}

type signUpData struct {
	Mode               account.SignUpMode
	Handle, Name, Year string
	Invite, Next       string
}

func (a *Web) signUpPage(w http.ResponseWriter, r *http.Request) error {
	next := ui.Local(r.URL.Query().Get("next"), "")
	if access.From(r.Context()).SignedIn() {
		return done(w, r, cmp.Or(next, a.opt.Home), "")
	}
	return a.web.Show(w, r, "signup", signUpData{Mode: a.s.Mode(), Invite: r.PathValue("code"), Next: next})
}

func (a *Web) signUp(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	d := signUpData{a.s.Mode(), f.Get("handle"), f.Get("name"), f.Get("year"), f.Get("invite"), ui.Local(f.Get("next"), "")}
	year, _ := strconv.Atoi(strings.TrimSpace(d.Year)) // zero is not a year of birth, so the service refuses it
	user, token, err := a.s.SignUp(r.Context(), account.SignUpReq{
		Handle: strings.TrimPrefix(d.Handle, "@"), Name: d.Name, Password: f.Get("password"), Lang: a.u.Lang(r), Invite: d.Invite, Year: year,
	}, device(r))
	if err != nil {
		return a.web.Fail(w, r, "signup", d, err)
	}
	a.api.SignedIn(w, token)
	next := cmp.Or(d.Next, a.opt.Home)
	if d.Next != "" && a.opt.Arrive != nil {
		// The person has the account now, so an error must not hide it.
		if at, err := a.opt.Arrive(r.Context(), access.Viewer{User: user.ID, Lang: a.u.Lang(r)}, next); err == nil {
			next = at
		}
	}
	return done(w, r, next, "")
}

type personData struct {
	account.Profile
	Lists  bool
	Report bool
	Feed   string // the address of the feed
	Parts  Parts

	Message string // the address of the form for a message to the person, or empty
}

// Shows returns the person for the preview of a link to the page.
func (d personData) Shows() ref.Ref { return ref.Of(ref.User, d.ID) }

// person shows the page of a person at /@kim.
func (a *Web) person(w http.ResponseWriter, r *http.Request) error {
	handle, ok := strings.CutPrefix(r.PathValue("handle"), "@")
	if !ok {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	p, err := a.s.Profile(r.Context(), me(r), handle)
	if err != nil {
		return err
	}
	if p.Handle != handle {
		return done(w, r, "/@"+p.Handle, "") // the address of a person is written in one way
	}
	if err := doc.Finish(r.Context(), a.opt.Cards, doc.View{Word: a.u.Word(r)}, &p.HTML); err != nil {
		return err
	}
	d := personData{Profile: p, Lists: a.opt.Lists, Report: a.opt.Report}
	if a.opt.Feed {
		d.Feed = "/@" + p.Handle + "/atom.xml"
	}
	if a.opt.Message != "" && !p.Me && !p.Blocked && me(r) != 0 {
		d.Message = a.opt.Message + url.QueryEscape(p.Handle)
	}
	if a.opt.Person != nil && !p.Blocked {
		if d.Parts, err = a.opt.Person(r, p.Person); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "person", d)
}

// tie changes what is between the viewer and a person. The button of the form names the action.
func (a *Web) tie(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	do := map[string]func(ctx context.Context, me, other id.ID) error{
		"follow": func(ctx context.Context, me, other id.ID) error {
			_, err := a.s.Follow(ctx, me, other)
			return err
		},
		"unfollow": a.s.Unfollow, "accept": a.s.Accept, "remove": a.s.RemoveFollower,
		"mute": a.s.Mute, "unmute": a.s.Unmute, "block": a.s.Block, "unblock": a.s.Unblock,
	}[f.Get("do")]
	if do == nil {
		return errs.New(errs.Invalid, "this form is broken")
	}
	handle := r.PathValue("handle")
	other, err := a.s.Find(r.Context(), handle)
	if err != nil {
		return err
	}
	if err := do(r.Context(), me(r), other); err != nil {
		return err
	}
	return done(w, r, ui.Local(f.Get("back"), "/@"+url.PathEscape(handle)), "")
}

type profileData struct {
	Handle, Name, Bio, Zone string
	Approves                bool
	Person                  access.Person
	Pictures                bool   // the site takes pictures
	Links                   string // the page with the shared links, or empty
	Networks                string // the page with the accounts on other networks, or empty
	Places                  []account.Place
	Mastodon                string
	Here                    string // what a page on another site links to for its proof, or empty
}

// Blank is true when there is a place for one more page.
func (d profileData) Blank() bool { return len(d.Places) < account.MaxPlaces }

// Host is the name of this site for the settings of Mastodon.
func (d profileData) Host() string {
	u, err := url.Parse(d.Here)
	if err != nil {
		return ""
	}
	return u.Host
}

func (a *Web) profileData(r *http.Request) (profileData, error) {
	p, err := a.s.ProfileOf(r.Context(), me(r), me(r))
	return profileData{p.Handle, p.Name, p.Bio, access.From(r.Context()).Zone, p.Approves, p.Person, a.s.Pictures(), a.opt.Links, a.opt.Networks, p.Links, p.Mastodon, a.s.Here(p.Handle)}, err
}

func (a *Web) profilePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.profileData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "profile", d)
}

func (a *Web) profile(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	d, err := a.profileData(r)
	if err != nil {
		return err
	}
	// A browser sends each new line of a text as two characters.
	d.Handle, d.Name, d.Bio, d.Zone, d.Approves = f.Get("handle"), f.Get("name"), strings.ReplaceAll(f.Get("bio"), "\r\n", "\n"), f.Get("zone"), f.Has("approves")
	e := account.Edit{Handle: &d.Handle, Name: &d.Name, Bio: &d.Bio, Zone: &d.Zone, Approves: &d.Approves}
	if f.Has("link") {
		links := f["link"]
		d.Places, d.Mastodon = nil, f.Get("mastodon")
		for _, x := range links {
			if x != "" {
				d.Places = append(d.Places, account.Place{URL: x})
			}
		}
		e.Links, e.Mastodon = &links, &d.Mastodon
	}
	if err := a.s.Edit(r.Context(), me(r), e); err != nil {
		return a.web.Fail(w, r, "profile", d, err)
	}
	return done(w, r, "/settings", "profile")
}

func (a *Web) setPicture(w http.ResponseWriter, r *http.Request) error {
	if _, err := httpx.Form(r); err != nil {
		return err
	}
	err := errs.Field("picture", "choose a picture first")
	if f, _, open := r.FormFile("picture"); open == nil {
		defer f.Close()
		err = a.s.SetPicture(r.Context(), access.From(r.Context()), f)
	}
	if err != nil {
		d, broken := a.profileData(r)
		if broken != nil {
			return broken
		}
		return a.web.Fail(w, r, "profile", d, err)
	}
	return done(w, r, "/settings", "picture")
}

func (a *Web) removePicture(w http.ResponseWriter, r *http.Request) error {
	if err := a.s.RemovePicture(r.Context(), me(r)); err != nil {
		return err
	}
	return done(w, r, "/settings", "picture_gone")
}

type peopleData struct {
	Side   account.Side
	Sides  []account.Side
	Counts account.Counts
	People []access.Person
	Next   string
}

func (a *Web) peoplePage(w http.ResponseWriter, r *http.Request) error {
	d := peopleData{Side: account.Side(r.URL.Query().Get("list")), Sides: []account.Side{account.Follows, account.Followers, account.Waiting, account.Asked, account.Muted, account.Blocked}}
	if d.Side == "" {
		d.Side = account.Follows
	}
	var before, next id.ID
	if s := r.URL.Query().Get("before"); s != "" {
		var err error
		if before, err = id.Parse(s); err != nil {
			return errs.New(errs.NotFound, "this page does not exist")
		}
	}
	var err error
	if d.People, next, err = a.s.List(r.Context(), me(r), d.Side, before); err != nil {
		return err
	}
	if next != 0 {
		d.Next = next.String()
	}
	if d.Counts, err = a.s.Counts(r.Context(), me(r)); err != nil {
		return err
	}
	return a.web.Show(w, r, "people", d)
}

type securityData struct {
	Sessions []account.Session
	Keys     []account.Key
	HasKeys  bool
	Address  string // the mail address
	HasMail  bool
}

func (a *Web) security(r *http.Request) (d securityData, err error) {
	d.HasKeys, d.HasMail = a.s.HasKeys(), a.s.HasMail()
	if d.Address, err = a.s.Address(r.Context(), me(r)); err != nil {
		return d, err
	}
	if d.Sessions, err = a.s.Sessions(r.Context(), me(r), access.From(r.Context()).Session); err != nil {
		return d, err
	}
	d.Keys, err = a.s.Keys(r.Context(), me(r))
	return d, err
}

func (a *Web) securityPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.security(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "security", d)
}

func (a *Web) password(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	if err := a.s.SetPassword(r.Context(), me(r), access.From(r.Context()).Session, f.Get("old"), f.Get("password"), device(r)); err != nil {
		d, errList := a.security(r)
		if errList != nil {
			return errList
		}
		return a.web.Fail(w, r, "security", d, err)
	}
	return done(w, r, "/settings/security", "password")
}

func (a *Web) endSession(w http.ResponseWriter, r *http.Request) error {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	if err := a.s.EndSession(r.Context(), me(r), x); err != nil {
		return err
	}
	return done(w, r, "/settings/security", "session")
}

// keyData is for the page that makes a passkey. It asks for the password first, and then it has the options for the browser.
type keyData struct{ Options string }

func (a *Web) keyPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "key", keyData{})
}

func (a *Web) askNewKey(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	options, err := a.s.AskNewKey(r.Context(), me(r), f.Get("old"), device(r))
	if err != nil {
		return a.web.Fail(w, r, "key", keyData{}, err)
	}
	return a.web.Show(w, r, "key", keyData{string(options)})
}

func (a *Web) addKey(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	if _, err := a.s.AddKey(r.Context(), me(r), f.Get("name"), []byte(f.Get("credential")), device(r)); err != nil {
		return a.web.Fail(w, r, "key", keyData{}, err)
	}
	return done(w, r, "/settings/security", "key")
}

func (a *Web) endKey(w http.ResponseWriter, r *http.Request) error {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	if err := a.s.EndKey(r.Context(), me(r), x); err != nil {
		return err
	}
	return done(w, r, "/settings/security", "key_end")
}

type inviteData struct {
	Site string
	List []account.InviteLink
}

func (a *Web) inviteList(r *http.Request) (d inviteData, err error) {
	d.Site = httpx.Site(r, a.s.URL())
	d.List, err = a.s.Invites(r.Context(), me(r))
	return d, err
}

func (a *Web) invitesPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.inviteList(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "invites", d)
}

func (a *Web) invite(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	uses, _ := strconv.Atoi(f.Get("uses")) // the service refuses zero
	if _, err := a.s.NewInvite(r.Context(), me(r), uses); err != nil {
		d, errList := a.inviteList(r)
		if errList != nil {
			return errList
		}
		return a.web.Fail(w, r, "invites", d, err)
	}
	return done(w, r, "/settings/invites", "invite")
}

func (a *Web) endInvite(w http.ResponseWriter, r *http.Request) error {
	if err := a.s.EndInvite(r.Context(), me(r), r.PathValue("code")); err != nil {
		return err
	}
	return done(w, r, "/settings/invites", "invite_end")
}

type tokenData struct {
	List   []account.Token
	Scopes []string
	Name   string
	New    string // the new token, which only this page shows
}

func (a *Web) tokenList(r *http.Request) (d tokenData, err error) {
	d.Scopes = a.opt.Scopes()
	d.List, err = a.s.Tokens(r.Context(), me(r))
	return d, err
}

func (a *Web) tokensPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.tokenList(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "tokens", d)
}

// token answers with the page itself and not with another address, because the token must not be in an address.
func (a *Web) token(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	days, _ := strconv.Atoi(f.Get("days")) // the service refuses zero
	_, secret, errNew := a.s.NewToken(r.Context(), me(r), f.Get("name"), f["scope"], days)
	d, err := a.tokenList(r)
	if err != nil {
		return err
	}
	if errNew != nil {
		d.Name = f.Get("name")
		return a.web.Fail(w, r, "tokens", d, errNew)
	}
	d.New = secret
	return a.web.Show(w, r, "tokens", d)
}

func (a *Web) endToken(w http.ResponseWriter, r *http.Request) error {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	if err := a.s.EndToken(r.Context(), me(r), x); err != nil {
		return err
	}
	return done(w, r, "/settings/tokens", "token_end")
}

type leaveData struct {
	Export bool
	Until  time.Time // the last day to come back, after the person left
}

func (a *Web) leavePage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "leave", leaveData{Export: a.opt.Export})
}

func (a *Web) leave(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	until, err := a.s.Leave(r.Context(), me(r), f.Get("password"), device(r))
	if err != nil {
		return a.web.Fail(w, r, "leave", leaveData{Export: a.opt.Export}, err)
	}
	a.api.SignedOut(w)
	// The rest of this answer is for a visitor.
	r = r.WithContext(access.With(r.Context(), access.Viewer{Lang: a.u.Lang(r)}))
	return a.web.Show(w, r, "left", leaveData{Until: until})
}
