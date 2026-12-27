package accountweb

import (
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/errs"
)

type askLinkData struct{ Address string }

func (a *Web) askLinkPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "asklink", askLinkData{})
}

func (a *Web) askLink(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	d := askLinkData{f.Get("address")}
	if err := a.s.AskLink(r.Context(), d.Address, a.u.Lang(r)); err != nil {
		return a.web.Fail(w, r, "asklink", d, err)
	}
	return done(w, r, "/signin/mail", "sent")
}

// linkPage is the page that a letter opens. It changes nothing, because some mail servers open the links of a letter before the person does.
func (a *Web) linkPage(w http.ResponseWriter, r *http.Request) error {
	l, err := a.s.Link(r.Context(), r.PathValue("code"))
	if err != nil {
		return a.badLink(w, r, err)
	}
	return a.web.Show(w, r, "link", linkData{l, r.PathValue("code")})
}

type linkData struct {
	account.Link
	Code string
}

// badLink shows the form for a new link when the old one does not work.
func (a *Web) badLink(w http.ResponseWriter, r *http.Request, err error) error {
	if errs.KindOf(err) != errs.Conflict {
		return err
	}
	return a.web.Fail(w, r, "asklink", askLinkData{}, err)
}

func (a *Web) useLink(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	d := linkData{Code: r.PathValue("code")}
	if d.Link, err = a.s.Link(r.Context(), d.Code); err != nil {
		return a.badLink(w, r, err)
	}
	if d.Address != "" {
		if err := a.s.Confirm(r.Context(), d.Code, a.u.Lang(r)); err != nil {
			return a.web.Fail(w, r, "link", d, err)
		}
		to := "/signin"
		if access.From(r.Context()).SignedIn() {
			to = "/settings/security"
		}
		return done(w, r, to, "mail")
	}
	password := f.Get("password")
	if f.Has("password") && password == "" {
		err = errs.Field("password", "write the new password")
	}
	var token string
	if err == nil {
		token, err = a.s.SignInLink(r.Context(), d.Code, password, device(r))
	}
	if errs.KindOf(err) == errs.Denied {
		s := a.signInData("")
		s.Closed = a.opt.Report
		return a.web.Fail(w, r, "signin", s, err)
	}
	if err != nil {
		return a.web.Fail(w, r, "link", d, err)
	}
	a.api.SignedIn(w, token)
	return done(w, r, a.opt.Home, "")
}

type mailData struct {
	Now     string // the address of the account
	Address string // what the person wrote
}

func (a *Web) mailPage(w http.ResponseWriter, r *http.Request) error {
	now, err := a.s.Address(r.Context(), me(r))
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "mail", mailData{Now: now})
}

// setAddress has two buttons. One sends a link to a new address, and the other removes the address.
func (a *Web) setAddress(w http.ResponseWriter, r *http.Request) error {
	f, err := form(r)
	if err != nil {
		return err
	}
	d := mailData{Address: f.Get("address")}
	if d.Now, err = a.s.Address(r.Context(), me(r)); err != nil {
		return err
	}
	if f.Get("do") == "remove" {
		if err := a.s.RemoveAddress(r.Context(), me(r), f.Get("old"), a.u.Lang(r), device(r)); err != nil {
			return a.web.Fail(w, r, "mail", d, err)
		}
		return done(w, r, "/settings/security", "mail_gone")
	}
	if err := a.s.SetAddress(r.Context(), me(r), d.Address, f.Get("old"), a.u.Lang(r), device(r)); err != nil {
		return a.web.Fail(w, r, "mail", d, err)
	}
	return done(w, r, "/settings/security", "mail_sent")
}
