package chatweb

import (
	"net/http"

	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/chat/chatapi"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// HooksURL is the address of the page with the webhooks of a channel.
func HooksURL(channel id.ID) string { return URL(channel) + "/hooks" }

type hookData struct {
	head
	Hooks []chat.Hook
	Name  string // in the form
	New   string // the address of the webhook that the person made now. No other page has it
	Hook  *chat.Hook
}

// Full reports whether the channel cannot have more webhooks.
func (d hookData) Full() bool { return len(d.Hooks) >= chat.MaxHooks }

// Max is the largest number of characters in a name.
func (hookData) Max() int { return chat.MaxHook }

func (a *Web) hookData(r *http.Request) (d hookData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	if d.head, err = a.head(r, x); err != nil {
		return d, err
	}
	d.Hooks, err = a.s.Hooks(r.Context(), viewer(r), x)
	return d, err
}

func (a *Web) hooks(w http.ResponseWriter, r *http.Request) error {
	d, err := a.hookData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "hooks", d)
}

func (a *Web) newHook(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	_, secret, wrong := a.s.NewHook(r.Context(), viewer(r), x, f.Get("name"))
	d, err := a.hookData(r)
	if err != nil {
		return err
	}
	if wrong != nil {
		d.Name = f.Get("name")
		return a.web.Fail(w, r, "hooks", d, wrong)
	}
	// This answer is not a redirect, because the secret must not be in an address of the history or in the database.
	d.New = httpx.Site(r, a.opt.URL) + chatapi.HookPath + secret
	return a.web.Show(w, r, "hooks", d)
}

// oneHook returns the page data with the webhook in the address.
func (a *Web) oneHook(r *http.Request) (hookData, error) {
	d, err := a.hookData(r)
	if err != nil {
		return d, err
	}
	for i, h := range d.Hooks {
		if h.ID.String() == r.PathValue("hook") {
			d.Hook = &d.Hooks[i]
			return d, nil
		}
	}
	return d, errs.New(errs.NotFound, "this page does not exist")
}

func (a *Web) unhookPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneHook(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "unhook", d)
}

func (a *Web) unhook(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneHook(r)
	if err != nil {
		return err
	}
	if err := a.s.DeleteHook(r.Context(), viewer(r), d.Hook.ID); err != nil {
		return err
	}
	return to(w, r, HooksURL(d.Place.ID)+"?done=unhook")
}
