// Package reactweb shows the reactions below a text, takes new ones, and has the page of the people who reacted.
package reactweb

import (
	"embed"
	"html/template"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Web is the feature with the pages.
type Web struct {
	s   *react.Service
	web *ui.Web
}

// New reads the files of the pages.
func New(s *react.Service, u *ui.UI) (*Web, error) {
	web, err := u.Web("react", files)
	if err != nil {
		return nil, err
	}
	return &Web{s, web}, nil
}

// Name returns "react.web".
func (a *Web) Name() string { return "react.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("POST /react", a.change)
	m.Page("GET /reactions", a.who)
}

// row is the dot of the template with the reactions to one thing.
type row struct {
	ui.Thing
	Member  bool
	Helpful bool // the viewer can say that it helped
	Set     []react.Count
	Counts  []react.Count // the emoji that somebody gave
	Helped  react.Count
	Well    react.Count
	Praise  bool // the viewer can say that it is well done
}

// React shows the reactions to things. It is a ui.Reactor for the pages of other features.
func (a *Web) React(r *http.Request, things []ui.Thing) (map[ref.Ref]template.HTML, error) {
	v := access.From(r.Context())
	refs := make([]ref.Ref, len(things))
	for i, t := range things {
		refs[i] = t.Ref
	}
	all, err := a.s.Counts(r.Context(), v, refs...)
	if err != nil {
		return nil, err
	}
	out := make(map[ref.Ref]template.HTML, len(things))
	for _, t := range things {
		d := row{Thing: t, Member: v.SignedIn(), Helpful: t.Helps && v.SignedIn() && t.Author != v.User}
		d.Praise = v.SignedIn() && t.Author != v.User && react.Mark(t.Ref, t.Helps) == react.Well
		if d.Member {
			for _, what := range a.s.Emoji() {
				d.Set = append(d.Set, react.Count{What: what})
			}
		}
		for _, c := range all[t.Ref] {
			if c.What == react.Helped {
				d.Helped = c
				continue
			}
			if c.What == react.Well {
				d.Well = c
				continue
			}
			d.Counts = append(d.Counts, c)
			for i := range d.Set {
				if d.Set[i].What == c.What {
					d.Set[i] = c
				}
			}
		}
		if !d.Member && d.Counts == nil && d.Helped.N == 0 && d.Well.N == 0 {
			continue
		}
		if out[t.Ref], err = a.web.Part(r, "react", d); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// object reads the reference of a thing. A broken one is a thing that does not exist.
func object(s string) (ref.Ref, error) {
	o, err := ref.Parse(s)
	if err != nil {
		return o, errs.New(errs.NotFound, "this page does not exist")
	}
	return o, nil
}

// change adds or removes a reaction. The script of the page asks for the new row only.
func (a *Web) change(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	o, err := object(f.Get("object"))
	if err != nil {
		return err
	}
	v := access.From(r.Context())
	if what := f.Get("remove"); what != "" {
		err = a.s.Remove(r.Context(), v, o, what)
	} else {
		err = a.s.Add(r.Context(), v, o, f.Get("add"))
	}
	if err != nil {
		return err
	}
	c, err := a.s.Thing(r.Context(), v, o)
	if err != nil {
		return err
	}
	back := ui.Local(f.Get("back"), c.URL)
	if r.Header.Get("X-Part") == "" {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return nil
	}
	rows, err := a.React(r, []ui.Thing{{Ref: o, Author: c.Author, Helps: c.Helps, Back: back}})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err = w.Write([]byte(rows[o]))
	return err
}

type who struct {
	Card   ref.Card
	Helped string // the names of the marks, to show them as icons
	Well   string
	People []react.Who
}

func (a *Web) who(w http.ResponseWriter, r *http.Request) error {
	o, err := object(r.URL.Query().Get("object"))
	if err != nil {
		return err
	}
	v, d := access.From(r.Context()), who{Helped: react.Helped, Well: react.Well}
	if d.Card, err = a.s.Thing(r.Context(), v, o); err != nil {
		return err
	}
	if d.People, err = a.s.Who(r.Context(), v, o); err != nil {
		return err
	}
	return a.web.Show(w, r, "who", d)
}
