// Package accountapi has the JSON routes of accounts, and the function that finds out who sends a request.
package accountapi

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens. The routes for the account itself have none, so a token can never change how a person signs in.
const (
	Read  = "people:read"
	Write = "people:write"
)

// Options has what the routes need from the app.
type Options struct {
	// Insecure sends the cookie over plain HTTP. It is for a test on your own computer.
	Insecure bool

	// Cards fills the references in the text of a profile. Give it App.Cards.
	Cards ref.Lookup

	// Single is for one person on their own computer. Each request without the header Authorization has the rights of the only account, see account.Service.Sole. Then the server answers only programs on the same computer that use a name of this computer, as localhost or 127.0.0.1. A page of another site cannot get in with a name of its own that leads here.
	Single bool

	// Export writes all data of a person. Give it App.Export. Without it, the route does not exist.
	Export func(ctx context.Context, person id.ID, w io.Writer) error
}

// API is the feature with the routes.
type API struct {
	s   *account.Service
	opt Options
}

// New returns the routes for a service.
func New(s *account.Service, opt Options) *API { return &API{s, opt} }

// Name returns "account.api".
func (a *API) Name() string { return "account.api" }

func (a *API) cookie() string {
	if a.opt.Insecure {
		return "learn3"
	}
	return "__Host-learn3"
}

// SignedIn writes the cookie of a new session.
func (a *API) SignedIn(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: a.cookie(), Value: token, Path: "/", MaxAge: 60 * 24 * 60 * 60, Secure: !a.opt.Insecure, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// SignedOut deletes the cookie.
func (a *API) SignedOut(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: a.cookie(), Path: "/", MaxAge: -1, Secure: !a.opt.Insecure, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// Session returns the token of the session in a request, or an empty string.
func (a *API) Session(r *http.Request) string {
	if t, ok := bearer(r); ok {
		return t
	}
	if c, err := r.Cookie(a.cookie()); err == nil {
		return c.Value
	}
	return ""
}

func bearer(r *http.Request) (string, bool) {
	kind, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.TrimSpace(token), strings.EqualFold(kind, "Bearer")
}

// Authenticate is for httpx.Options. It takes the cookie of the site, or a session or an API token in the header Authorization. A cookie that is too old makes a visitor, so that the person can still read public pages. A wrong header is an error, because a program must know it.
func (a *API) Authenticate(r *http.Request) (access.Viewer, error) {
	if a.opt.Single && !here(r) {
		return access.Viewer{}, errs.New(errs.Denied, "this site is only for the person at this computer")
	}
	token, header := bearer(r)
	if header {
		if strings.HasPrefix(token, account.TokenPrefix) {
			return a.s.OpenToken(r.Context(), token)
		}
		return a.s.Open(r.Context(), token)
	}
	if a.opt.Single {
		return a.s.Sole(r.Context())
	}
	token = a.Session(r)
	if token == "" {
		return access.Viewer{}, nil
	}
	v, err := a.s.Open(r.Context(), token)
	if errs.KindOf(err) == errs.SignIn {
		return access.Viewer{}, nil
	}
	return v, err
}

// here says that a request comes from a program on this computer, and that it asks for a name of this computer. A request that came through a proxy is not from here.
func here(r *http.Request) bool {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !from.Addr().Unmap().IsLoopback() || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" {
		return false
	}
	name := r.Host
	if h, _, err := net.SplitHostPort(name); err == nil {
		name = h
	}
	if strings.EqualFold(name, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(strings.Trim(name, "[]"))
	return err == nil && ip.Unmap().IsLoopback()
}

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	made := httpx.Status(http.StatusCreated)
	m.JSON[signUpReq, session]("POST /api/v1/account/signup", a.signUp, httpx.Open(), httpx.Cost(10), made, httpx.Summary("Make an account and a session"))
	m.JSON[signInReq, session]("POST /api/v1/account/signin", a.signIn, httpx.Open(), httpx.Cost(5), made, httpx.Summary("Start a session"))
	m.JSON[httpx.None, httpx.None]("POST /api/v1/account/signout", a.signOut, httpx.Summary("End this session"))
	m.JSON[passwordReq, httpx.None]("POST /api/v1/account/password", a.password, httpx.Cost(5), httpx.Summary("Change the password and end all other sessions"))
	m.JSON[leaveReq, left]("POST /api/v1/account/leave", a.leave, httpx.Cost(5), httpx.Summary("Leave. A sign-in in the next 14 days brings the account back"))

	m.JSON[httpx.None, me]("GET /api/v1/account", a.me, httpx.Member(), httpx.Scope(Read), httpx.Summary("The profile and the numbers of the person who asks"))
	m.JSON[account.Edit, me]("PATCH /api/v1/account", a.edit, httpx.Summary("Change the profile"))
	if a.s.Pictures() {
		m.JSON[pictureReq, me]("PUT /api/v1/account/picture", a.setPicture, httpx.Cost(3), httpx.MaxBody(blob.MaxPicture+1), httpx.Summary("Set the picture of the profile. The server keeps the middle of it, as a square"))
		m.JSON[httpx.None, me]("DELETE /api/v1/account/picture", a.removePicture, httpx.Summary("Take the picture of the profile away"))
		m.Page("GET "+account.PicturePath+"{id}", a.picture, httpx.Scope(Read), httpx.Cost(0))
	}
	m.JSON[httpx.None, httpx.List[account.Session]]("GET /api/v1/account/sessions", a.sessions, httpx.Member(), httpx.Summary("The browsers and programs with a session"))
	m.JSON[idReq, httpx.None]("DELETE /api/v1/account/sessions/{id}", a.endSession, httpx.Summary("End a session"))
	if a.s.HasKeys() {
		m.JSON[httpx.None, keyOptions]("POST /api/v1/account/signin/key/options", a.askKey, httpx.Open(), httpx.Cost(5), httpx.Summary("What a browser needs for a sign-in with a passkey"))
		m.JSON[signInKeyReq, session]("POST /api/v1/account/signin/key", a.signInKey, httpx.Open(), httpx.Cost(5), made, httpx.Summary("Start a session with a passkey"))
		m.JSON[httpx.None, httpx.List[account.Key]]("GET /api/v1/account/keys", a.keys, httpx.Member(), httpx.Summary("The passkeys"))
		m.JSON[askNewKeyReq, keyOptions]("POST /api/v1/account/keys/options", a.askNewKey, httpx.Cost(5), httpx.Summary("What a browser needs to make a passkey"))
		m.JSON[addKeyReq, account.Key]("POST /api/v1/account/keys", a.addKey, made, httpx.Summary("Add the passkey that a browser made"))
		m.JSON[idReq, httpx.None]("DELETE /api/v1/account/keys/{id}", a.endKey, httpx.Summary("Remove a passkey"))
	}
	if a.s.HasMail() {
		m.JSON[askLinkReq, httpx.None]("POST /api/v1/account/signin/mail", a.askLink, httpx.Open(), httpx.Cost(20), httpx.Summary("Send a link for the sign-in to a mail address. The answer is the same when no account has the address"))
		m.JSON[signInLinkReq, session]("POST /api/v1/account/signin/link", a.signInLink, httpx.Open(), httpx.Cost(10), made, httpx.Summary("Start a session with the code of a link, and set a new password when there is one"))
		m.JSON[httpx.None, address]("GET /api/v1/account/mail", a.address, httpx.Member(), httpx.Summary("The mail address, or an empty text"))
		m.JSON[setAddressReq, httpx.None]("POST /api/v1/account/mail", a.setAddress, httpx.Cost(20), httpx.Summary("Send a link to a new mail address. The account has the address after the person confirms it"))
		m.JSON[confirmReq, httpx.None]("POST /api/v1/account/mail/confirm", a.confirm, httpx.Open(), httpx.Cost(5), httpx.Summary("Confirm a mail address with the code of a link"))
		m.JSON[removeAddressReq, httpx.None]("POST /api/v1/account/mail/remove", a.removeAddress, httpx.Cost(5), httpx.Summary("Remove the mail address"))
	}
	m.JSON[httpx.None, httpx.List[account.Token]]("GET /api/v1/account/tokens", a.tokens, httpx.Member(), httpx.Summary("The API tokens"))
	m.JSON[tokenReq, newToken]("POST /api/v1/account/tokens", a.newToken, made, httpx.Summary("Make an API token. The answer is the only place that shows it"))
	m.JSON[idReq, httpx.None]("DELETE /api/v1/account/tokens/{id}", a.endToken, httpx.Summary("Take an API token away"))
	m.JSON[httpx.None, httpx.List[account.InviteLink]]("GET /api/v1/account/invites", a.invites, httpx.Member(), httpx.Summary("The invites that somebody can still use"))
	m.JSON[inviteReq, account.InviteLink]("POST /api/v1/account/invites", a.newInvite, made, httpx.Summary("Make an invite"))
	m.JSON[codeReq, httpx.None]("DELETE /api/v1/account/invites/{code}", a.endInvite, httpx.Summary("End an invite"))
	if a.opt.Export != nil {
		m.Page("GET /api/v1/account/export", a.export, httpx.Member(), httpx.Cost(30), httpx.Summary("A zip file with all data of the person"))
	}

	m.JSON[listReq, httpx.List[access.Person]]("GET /api/v1/account/people/{list}", a.people, httpx.Member(), httpx.Scope(Read), httpx.Summary("A list of the person: following, asked, followers, waiting, muted or blocked"))
	m.JSON[handleReq, httpx.None]("PUT /api/v1/account/people/followers/{handle}", a.tie(a.s.Accept), httpx.Scope(Write), httpx.Summary("Accept a person who asked to follow"))
	m.JSON[handleReq, httpx.None]("DELETE /api/v1/account/people/followers/{handle}", a.tie(a.s.RemoveFollower), httpx.Scope(Write), httpx.Summary("Refuse or remove a follower"))
	m.JSON[handleReq, following]("PUT /api/v1/account/people/following/{handle}", a.follow, httpx.Scope(Write), httpx.Summary("Follow a person, or ask to"))
	m.JSON[handleReq, httpx.None]("DELETE /api/v1/account/people/following/{handle}", a.tie(a.s.Unfollow), httpx.Scope(Write), httpx.Summary("Do not follow a person any more"))
	m.JSON[handleReq, httpx.None]("PUT /api/v1/account/people/muted/{handle}", a.tie(a.s.Mute), httpx.Scope(Write), httpx.Summary("Hide the texts of a person"))
	m.JSON[handleReq, httpx.None]("DELETE /api/v1/account/people/muted/{handle}", a.tie(a.s.Unmute), httpx.Scope(Write), httpx.Summary("End a mute"))
	m.JSON[handleReq, httpx.None]("PUT /api/v1/account/people/blocked/{handle}", a.tie(a.s.Block), httpx.Scope(Write), httpx.Summary("Hide two people from each other"))
	m.JSON[handleReq, httpx.None]("DELETE /api/v1/account/people/blocked/{handle}", a.tie(a.s.Unblock), httpx.Scope(Write), httpx.Summary("End a block"))
	m.JSON[handleReq, account.Profile]("GET /api/v1/people/{handle}", a.profile, httpx.Scope(Read), httpx.Summary("The profile of a person"))
}

type session struct {
	Token string `json:"token"`
}

// Device returns where a request comes from.
func Device(ctx context.Context, userAgent string) account.Device {
	return account.Device{Address: httpx.Client(ctx).String(), Name: deviceName(userAgent)}
}

// deviceName finds the browser and the system in the text that a browser sends. The order matters, because most browsers name others too.
func deviceName(ua string) string {
	pick := func(list ...[2]string) string {
		for _, p := range list {
			if strings.Contains(ua, p[0]) {
				return p[1]
			}
		}
		return ""
	}
	browser := pick([2]string{"Edg", "Edge"}, [2]string{"OPR/", "Opera"}, [2]string{"Firefox/", "Firefox"}, [2]string{"FxiOS/", "Firefox"}, [2]string{"CriOS/", "Chrome"}, [2]string{"Chrome/", "Chrome"}, [2]string{"Safari/", "Safari"})
	system := pick([2]string{"iPhone", "iPhone"}, [2]string{"iPad", "iPad"}, [2]string{"Android", "Android"}, [2]string{"CrOS", "ChromeOS"}, [2]string{"Windows", "Windows"}, [2]string{"Mac OS X", "macOS"}, [2]string{"Linux", "Linux"})
	switch {
	case browser != "" && system != "":
		return browser + ", " + system
	case browser+system != "":
		return browser + system
	}
	name, _, _ := strings.Cut(ua, " ")
	return name
}

type signUpReq struct {
	account.SignUpReq
	Agent string `header:"User-Agent" json:"-"`
}

func (a *API) signUp(ctx context.Context, r signUpReq) (session, error) {
	_, token, err := a.s.SignUp(ctx, r.SignUpReq, Device(ctx, r.Agent))
	return session{token}, err
}

type signInReq struct {
	Handle   string `json:"handle"`
	Password string `json:"password"`
	Agent    string `header:"User-Agent" json:"-"`
}

func (a *API) signIn(ctx context.Context, r signInReq) (session, error) {
	token, err := a.s.SignIn(ctx, r.Handle, r.Password, Device(ctx, r.Agent))
	return session{token}, err
}

func (a *API) signOut(ctx context.Context, _ httpx.None) (httpx.None, error) {
	v := access.From(ctx)
	return httpx.None{}, a.s.EndSession(ctx, v.User, v.Session)
}

type passwordReq struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func (a *API) password(ctx context.Context, r passwordReq) (httpx.None, error) {
	v := access.From(ctx)
	return httpx.None{}, a.s.SetPassword(ctx, v.User, v.Session, r.Old, r.New, Device(ctx, ""))
}

type leaveReq struct {
	Password string `json:"password"`
}

type left struct {
	Until time.Time `json:"until"`
}

func (a *API) leave(ctx context.Context, r leaveReq) (left, error) {
	until, err := a.s.Leave(ctx, access.From(ctx).User, r.Password, Device(ctx, ""))
	return left{until}, err
}

type me struct {
	account.Profile
	Counts account.Counts `json:"counts"`
}

func (a *API) me(ctx context.Context, _ httpx.None) (m me, err error) {
	user := access.From(ctx).User
	if m.Profile, err = a.s.ProfileOf(ctx, user, user); err != nil {
		return m, err
	}
	if m.Counts, err = a.s.Counts(ctx, user); err != nil {
		return m, err
	}
	return m, doc.Finish(ctx, a.opt.Cards, doc.View{}, &m.HTML)
}

func (a *API) edit(ctx context.Context, e account.Edit) (me, error) {
	if err := a.s.Edit(ctx, access.From(ctx).User, e); err != nil {
		return me{}, err
	}
	return a.me(ctx, httpx.None{})
}

type pictureReq struct {
	Body io.Reader `body:"image/*" json:"-"`
}

func (a *API) setPicture(ctx context.Context, r pictureReq) (me, error) {
	if err := a.s.SetPicture(ctx, access.From(ctx), r.Body); err != nil {
		return me{}, err
	}
	return a.me(ctx, httpx.None{})
}

func (a *API) removePicture(ctx context.Context, _ httpx.None) (me, error) {
	if err := a.s.RemovePicture(ctx, access.From(ctx).User); err != nil {
		return me{}, err
	}
	return a.me(ctx, httpx.None{})
}

// picture sends the picture of a person.
func (a *API) picture(w http.ResponseWriter, r *http.Request) error {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.Wrap(errs.NotFound, err, "this picture does not exist, or you cannot see it")
	}
	c, err := a.s.Picture(r.Context(), access.From(r.Context()), x)
	if err != nil {
		return err
	}
	defer c.Close()
	return httpx.File(w, r, c, c.Kind, c.Tag)
}

type idReq struct {
	ID id.ID `path:"id" json:"-"`
}

func (a *API) sessions(ctx context.Context, _ httpx.None) (l httpx.List[account.Session], err error) {
	v := access.From(ctx)
	l.Items, err = a.s.Sessions(ctx, v.User, v.Session)
	return l, err
}

func (a *API) endSession(ctx context.Context, r idReq) (httpx.None, error) {
	return httpx.None{}, a.s.EndSession(ctx, access.From(ctx).User, r.ID)
}

// keyOptions is for navigator.credentials in a browser, in the form that PublicKeyCredential.parseCreationOptionsFromJSON and parseRequestOptionsFromJSON read.
type keyOptions struct {
	Options jsontext.Value `json:"options"`
}

func (a *API) askKey(ctx context.Context, _ httpx.None) (keyOptions, error) {
	o, err := a.s.AskKey(ctx)
	return keyOptions{o}, err
}

type signInKeyReq struct {
	Credential jsontext.Value `json:"credential"` // the PublicKeyCredential
	Agent      string         `header:"User-Agent" json:"-"`
}

func (a *API) signInKey(ctx context.Context, r signInKeyReq) (session, error) {
	token, err := a.s.SignInKey(ctx, r.Credential, Device(ctx, r.Agent))
	return session{token}, err
}

type askLinkReq struct {
	Address string `json:"address"`
	Lang    string `header:"Accept-Language" json:"-"`
}

func (a *API) askLink(ctx context.Context, r askLinkReq) (httpx.None, error) {
	return httpx.None{}, a.s.AskLink(ctx, r.Address, r.Lang)
}

type signInLinkReq struct {
	Code     string `json:"code"`
	Password string `json:"password,omitzero"` // a new password. It also ends all other sessions, the tokens and the passkeys
	Agent    string `header:"User-Agent" json:"-"`
}

func (a *API) signInLink(ctx context.Context, r signInLinkReq) (session, error) {
	token, err := a.s.SignInLink(ctx, r.Code, r.Password, Device(ctx, r.Agent))
	return session{token}, err
}

type address struct {
	Address string `json:"address"`
}

func (a *API) address(ctx context.Context, _ httpx.None) (address, error) {
	to, err := a.s.Address(ctx, access.From(ctx).User)
	return address{to}, err
}

type setAddressReq struct {
	Address  string `json:"address"`
	Password string `json:"password"`
	Lang     string `header:"Accept-Language" json:"-"`
}

func (a *API) setAddress(ctx context.Context, r setAddressReq) (httpx.None, error) {
	return httpx.None{}, a.s.SetAddress(ctx, access.From(ctx).User, r.Address, r.Password, r.Lang, Device(ctx, ""))
}

type confirmReq struct {
	Code string `json:"code"`
	Lang string `header:"Accept-Language" json:"-"`
}

func (a *API) confirm(ctx context.Context, r confirmReq) (httpx.None, error) {
	return httpx.None{}, a.s.Confirm(ctx, r.Code, r.Lang)
}

type removeAddressReq struct {
	Password string `json:"password"`
	Lang     string `header:"Accept-Language" json:"-"`
}

func (a *API) removeAddress(ctx context.Context, r removeAddressReq) (httpx.None, error) {
	return httpx.None{}, a.s.RemoveAddress(ctx, access.From(ctx).User, r.Password, r.Lang, Device(ctx, ""))
}

func (a *API) keys(ctx context.Context, _ httpx.None) (l httpx.List[account.Key], err error) {
	l.Items, err = a.s.Keys(ctx, access.From(ctx).User)
	return l, err
}

type askNewKeyReq struct {
	Password string `json:"password"`
}

func (a *API) askNewKey(ctx context.Context, r askNewKeyReq) (keyOptions, error) {
	o, err := a.s.AskNewKey(ctx, access.From(ctx).User, r.Password, Device(ctx, ""))
	return keyOptions{o}, err
}

type addKeyReq struct {
	Name       string         `json:"name,omitzero"` // the name of the browser when it is empty
	Credential jsontext.Value `json:"credential"`
	Agent      string         `header:"User-Agent" json:"-"`
}

func (a *API) addKey(ctx context.Context, r addKeyReq) (account.Key, error) {
	return a.s.AddKey(ctx, access.From(ctx).User, r.Name, r.Credential, Device(ctx, r.Agent))
}

func (a *API) endKey(ctx context.Context, r idReq) (httpx.None, error) {
	return httpx.None{}, a.s.EndKey(ctx, access.From(ctx).User, r.ID)
}

func (a *API) tokens(ctx context.Context, _ httpx.None) (l httpx.List[account.Token], err error) {
	l.Items, err = a.s.Tokens(ctx, access.From(ctx).User)
	return l, err
}

type tokenReq struct {
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
	Days   int      `json:"days"`
}

type newToken struct {
	account.Token
	Secret string `json:"token"`
}

func (a *API) newToken(ctx context.Context, r tokenReq) (newToken, error) {
	t, secret, err := a.s.NewToken(ctx, access.From(ctx).User, r.Name, r.Scopes, r.Days)
	return newToken{t, secret}, err
}

func (a *API) endToken(ctx context.Context, r idReq) (httpx.None, error) {
	return httpx.None{}, a.s.EndToken(ctx, access.From(ctx).User, r.ID)
}

func (a *API) invites(ctx context.Context, _ httpx.None) (l httpx.List[account.InviteLink], err error) {
	l.Items, err = a.s.Invites(ctx, access.From(ctx).User)
	return l, err
}

type inviteReq struct {
	Uses int `json:"uses"`
}

func (a *API) newInvite(ctx context.Context, r inviteReq) (account.InviteLink, error) {
	return a.s.NewInvite(ctx, access.From(ctx).User, r.Uses)
}

type codeReq struct {
	Code string `path:"code" json:"-"`
}

func (a *API) endInvite(ctx context.Context, r codeReq) (httpx.None, error) {
	return httpx.None{}, a.s.EndInvite(ctx, access.From(ctx).User, r.Code)
}

// export makes the file in memory first, so that an error does not leave the person with half a file.
func (a *API) export(w http.ResponseWriter, r *http.Request) error {
	var b bytes.Buffer
	if err := a.opt.Export(r.Context(), access.From(r.Context()).User, &b); err != nil {
		return err
	}
	return httpx.Zip(w, "learn3.zip", b.Bytes())
}

type listReq struct {
	List   account.Side `path:"list" json:"-"`
	Before id.ID        `query:"before" json:"-"`
}

func (a *API) people(ctx context.Context, r listReq) (l httpx.List[access.Person], err error) {
	var next id.ID
	l.Items, next, err = a.s.List(ctx, access.From(ctx).User, r.List, r.Before)
	if next != 0 {
		l.Next = next.String()
	}
	return l, err
}

type handleReq struct {
	Handle string `path:"handle" json:"-"`
}

// tie makes a handler from an action of the person who asks on another person.
func (a *API) tie(do func(ctx context.Context, me, other id.ID) error) func(context.Context, handleReq) (httpx.None, error) {
	return func(ctx context.Context, r handleReq) (httpx.None, error) {
		other, err := a.s.Find(ctx, r.Handle)
		if err != nil {
			return httpx.None{}, err
		}
		return httpx.None{}, do(ctx, access.From(ctx).User, other)
	}
}

type following struct {
	Accepted bool `json:"accepted"` // false when the person must accept it first
}

func (a *API) follow(ctx context.Context, r handleReq) (f following, err error) {
	other, err := a.s.Find(ctx, r.Handle)
	if err == nil {
		f.Accepted, err = a.s.Follow(ctx, access.From(ctx).User, other)
	}
	return f, err
}

func (a *API) profile(ctx context.Context, r handleReq) (account.Profile, error) {
	p, err := a.s.Profile(ctx, access.From(ctx).User, r.Handle)
	if err != nil {
		return p, err
	}
	return p, doc.Finish(ctx, a.opt.Cards, doc.View{}, &p.HTML)
}
