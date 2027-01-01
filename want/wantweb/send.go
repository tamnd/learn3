package wantweb

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
	"github.com/tamnd/learn3/want"
)

// Send returns the address of the page that sends a thing to a friend.
func Send(thing ref.Ref) string { return page + "/send?thing=" + url.QueryEscape(thing.String()) }

// gift is a thing that other people sent to the viewer.
type gift struct {
	want.Offer
	Card  ref.Card
	Cover *ui.Cover
	More  int // the people after the first two
}

func (a *Web) offers(r *http.Request) ([]gift, error) {
	list, err := a.s.Offers(r.Context(), viewer(r))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	things := make([]ref.Ref, len(list))
	for i, o := range list {
		things[i] = o.Object
	}
	cards, err := a.opt.Cards(r.Context(), things)
	if err != nil {
		return nil, err
	}
	covers, err := a.opt.Covers(r, things)
	out := make([]gift, len(list))
	for i, o := range list {
		out[i] = gift{Offer: o, Card: cards[o.Object], More: max(0, len(o.From)-2)}
		if c, ok := covers[o.Object]; ok {
			c.Part = 0
			out[i].Cover = &c
		}
	}
	return out, err
}

type sendData struct {
	Card   ref.Card
	Cover  *ui.Cover
	People []friend
	To     string // the user name in the field
	Done   bool
}

type friend struct {
	access.Person
	Sent bool // this person got the thing from the viewer
}

func (a *Web) send(w http.ResponseWriter, r *http.Request) error {
	d, err := a.friends(r, r.URL.Query().Get("thing"))
	if err != nil {
		return err
	}
	d.Done = r.URL.Query().Has("done")
	return a.web.Show(w, r, "send", d)
}

// friends finds what the page shows about a thing.
func (a *Web) friends(r *http.Request, name string) (d sendData, err error) {
	gone := errs.New(errs.NotFound, "this address leads to nothing")
	thing, err := ref.Parse(name)
	if err != nil {
		return d, gone
	}
	cards, err := a.opt.Cards(r.Context(), []ref.Ref{thing})
	if err != nil {
		return d, err
	}
	if d.Card = cards[thing]; d.Card.URL == "" {
		return d, gone
	}
	covers, err := a.opt.Covers(r, []ref.Ref{thing})
	if err != nil {
		return d, err
	}
	if c, ok := covers[thing]; ok {
		c.Part = 0
		d.Cover = &c
	}
	people, err := a.opt.Friends(r)
	if err != nil {
		return d, err
	}
	had, err := a.s.Sent(r.Context(), viewer(r), thing)
	for _, p := range people {
		d.People = append(d.People, friend{p, slices.Contains(had, p.ID)})
	}
	return d, err
}

func (a *Web) sent(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.friends(r, f.Get("thing"))
	if err != nil {
		return err
	}
	// A button next to a person has its own name, because the browser sends the field with each button.
	to := f.Get("person")
	if to == "" {
		to = f.Get("to")
		d.To = to
	}
	if err := a.s.SendTo(r.Context(), viewer(r), d.Card.Ref, to); err != nil {
		return a.web.Fail(w, r, "send", d, err)
	}
	http.Redirect(w, r, Send(d.Card.Ref)+"&done", http.StatusSeeOther)
	return nil
}
