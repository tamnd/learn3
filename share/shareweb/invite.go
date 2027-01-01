package shareweb

import (
	"html"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/poster"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// Invite is an address that lets people into a group. The sheet makes its words and its picture.
type Invite struct {
	Code   string
	Group  ref.Card
	By     access.Person
	People int  // in the group
	Member bool // the viewer is one of them

	// The chapter that the group reads, or empty.
	Look                  cover.Look
	Number, Chapter, Book string

	Uses int       // how many people can still come in with it
	Ends time.Time // in the location of the viewer
}

func (a *Web) inviteRoutes(m *httpx.Mux) {
	m.Page("GET /join/{code}/share", a.inviteSheet)
	m.Page("GET /join/{code}/{picture}", a.invitePicture)
}

func joins(code string) string { return "/join/" + code }

// Invite returns the address of the sheet for an invite, and the preview of the invite on other networks.
func (a *Web) Invite(r *http.Request, code string) (string, *ui.Preview, error) {
	i, err := a.opt.Invites(r, code)
	if err != nil {
		return "", nil, err
	}
	title, err := a.says(r, "invite_title", i)
	if err != nil {
		return "", nil, err
	}
	text, err := a.says(r, "invite_says", i)
	page := httpx.Site(r, a.opt.URL) + joins(i.Code)
	p := &ui.Preview{Title: title, Text: text, URL: page, Picture: page + "/" + string(poster.Wide) + ".png"}
	p.Width, p.Height = poster.Wide.Size()
	return joins(i.Code) + "/share", p, err
}

// says makes a text with a part of a page, in the language of the viewer.
func (a *Web) says(r *http.Request, name string, d any) (string, error) {
	h, err := a.web.Part(r, name, d)
	return html.UnescapeString(strings.TrimSpace(string(h))), err
}

func (a *Web) inviteSheet(w http.ResponseWriter, r *http.Request) error {
	i, err := a.opt.Invites(r, r.PathValue("code"))
	if err != nil {
		return err
	}
	q, page := r.URL.Query(), joins(i.Code)
	d := data{Form: page + "/share", URL: httpx.Site(r, a.opt.URL) + page, Public: true, Invite: &i}
	if d.Text = cut(strings.ReplaceAll(q.Get("text"), "\r\n", "\n")); !q.Has("text") {
		if d.Text, err = a.says(r, "invite_says", i); err != nil {
			return err
		}
	}
	d.pictures(page, q.Get("as"))
	if err := a.fill(r, &d, i.Group); err != nil {
		return err
	}
	return a.answer(w, r, "share", d)
}

func (a *Web) invitePicture(w http.ResponseWriter, r *http.Request) error {
	shape, err := shapeOf(r)
	if err != nil {
		return err
	}
	i, err := a.opt.Invites(r, r.PathValue("code"))
	if err != nil {
		return err
	}
	c := poster.Card{Look: i.Look, Title: i.Group.Title, Site: a.opt.Site}
	if i.Chapter != "" {
		c.Above, c.Title = i.Group.Title, i.Chapter
		if c.Under, err = a.says(r, "invite_under", i); err != nil {
			return err
		}
	} else if i.Look == (cover.Look{}) {
		c.Look = cover.Of(i.Group.Title, i.Group.Title)
	}
	var facts [2]string
	for n, part := range []string{"invite_by", "invite_people"} {
		if facts[n], err = a.says(r, part, i); err != nil {
			return err
		}
	}
	return a.send(w, r, drawn(c, facts[:]...), shape, "private, max-age=300")
}

// drawn leaves out the words that the font of the pictures does not have. When these are the large ones, another line takes their place.
func drawn(c poster.Card, facts ...string) poster.Card {
	c.Facts = strings.Join(slices.DeleteFunc(facts, func(s string) bool { return s == "" || !poster.Can(s) }), " · ")
	for _, s := range []*string{&c.Above, &c.Title, &c.Under, &c.Site} {
		if !poster.Can(*s) {
			*s = ""
		}
	}
	for _, s := range []*string{&c.Under, &c.Above, &c.Site} {
		if c.Title == "" {
			c.Title, *s = *s, ""
		}
	}
	return c
}
