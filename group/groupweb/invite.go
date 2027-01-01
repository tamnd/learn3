package groupweb

import (
	"net/http"
	"net/url"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// open is the invite that a person gets with one press, without a form.
var open = group.Pass{Uses: 10, Days: 7}

// send makes an invite, or takes the one that the viewer has, and shows the sheet for it.
func (a *Web) send(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	l, err := a.s.Own(r.Context(), viewer(r), x, open)
	if err != nil {
		return err
	}
	return a.sheet(w, r, l)
}

// sheet leads to the sheet for sharing an invite, or to the page with the addresses on a site without one.
func (a *Web) sheet(w http.ResponseWriter, r *http.Request, l group.Link) error {
	if a.opt.Sheet == nil {
		return to(w, r, group.URL(l.Group)+"/invites?done=made")
	}
	address, _, err := a.opt.Sheet(r, l.Code)
	if err != nil {
		return err
	}
	return to(w, r, address)
}

// invited is the page of a person who opens an invite.
type invited struct {
	group.Invitation
	Reads   bool // the group has a goal, and a book has it
	Chapter Chapter
	SignUp  string // where a visitor makes an account and comes in
	sheet   string
	preview *ui.Preview
}

// Sharing returns the sheet for a member, and the preview of the invite.
func (d invited) Sharing() (string, *ui.Preview) { return d.sheet, d.preview }

// URL is the address of the group.
func (d invited) URL() string { return group.URL(d.Group.ID) }

func (a *Web) look(r *http.Request) (d invited, err error) {
	if d.Invitation, err = a.s.Look(r.Context(), viewer(r), r.PathValue("code")); err != nil {
		return d, err
	}
	if a.opt.Reading != nil && !d.Aim.Thing.IsZero() {
		if d.Chapter, d.Reads, err = a.opt.Reading.Chapter(r, d.Aim.Thing); err != nil {
			return d, err
		}
	}
	if a.opt.Sheet != nil {
		if d.sheet, d.preview, err = a.opt.Sheet(r, d.Link.Code); err != nil {
			return d, err
		}
		if !d.Group.Member {
			d.sheet = ""
		}
	}
	if a.opt.SignUp != "" && !viewer(r).SignedIn() {
		d.SignUp = a.opt.SignUp + "?" + url.Values{"next": {r.URL.Path}}.Encode()
	}
	return d, nil
}

func (a *Web) lookPage(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("X-Robots-Tag", "noindex") // only the people who get the address know the page
	d, err := a.look(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "invited", d)
}

// use lets the viewer into the group of an invite.
func (a *Web) use(w http.ResponseWriter, r *http.Request) error {
	d, err := a.look(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if _, err := a.s.Join(r.Context(), viewer(r), d.Group.ID, group.Entry{Code: d.Link.Code, Agree: f.Has("agree")}); err != nil {
		return a.web.Fail(w, r, "invited", d, err)
	}
	return to(w, r, group.URL(d.Group.ID))
}

// friend is the page where a person starts to read a chapter with one friend.
type friend struct {
	aims
	One   *Chapter // the chapter, when the address has it
	Title string   // the name of the group
}

// Friend is the address of the form that makes a circle of two for a chapter.
func Friend(chapter ref.Ref) string {
	return "/groups/friend?" + url.Values{"chapter": {chapter.String()}}.Encode()
}

func (a *Web) friendPage(w http.ResponseWriter, r *http.Request) error {
	q, d := r.URL.Query(), friend{}
	thing, _ := ref.Parse(q.Get("chapter"))
	book, _ := ref.Parse(q.Get("book"))
	if err := a.choices(r, &d, thing, book); err != nil {
		return err
	}
	return a.web.Show(w, r, "friend", d)
}

// choices fills the page with a chapter, with the chapters of a book, or with all books.
func (a *Web) choices(r *http.Request, d *friend, chapter, book ref.Ref) error {
	if chapter.IsZero() {
		if err := a.offers(r, &d.aims, book); err != nil {
			return err
		}
	} else {
		c, ok, err := a.opt.Reading.Chapter(r, chapter)
		if err != nil {
			return err
		}
		if !ok {
			return errPage
		}
		d.One, d.Chosen, d.Thing = &c, &c.Book, c.Thing
	}
	if d.Chosen != nil && d.Title == "" {
		d.Title = d.Chosen.Cover.Plain
		if long := []rune(d.Title); len(long) > group.MaxName {
			d.Title = string(long[:group.MaxName])
		}
	}
	return nil
}

// friend makes the group, sets its goal, and shows the sheet with an invite for one person.
func (a *Web) friend(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	ctx, v := r.Context(), viewer(r)
	d := friend{Title: f.Get("name")}
	d.Show = f.Has("show")
	thing, _ := ref.Parse(f.Get("thing"))
	fail := func(wrong error) error {
		chapter, _ := ref.Parse(f.Get("chapter"))
		book, _ := ref.Parse(f.Get("book"))
		if err := a.choices(r, &d, chapter, book); err != nil {
			return err
		}
		d.Thing = thing
		return a.web.Fail(w, r, "friend", d, wrong)
	}
	// The group must not stay without a goal, so the chapter comes first.
	c, ok, err := a.opt.Reading.Chapter(r, thing)
	if err != nil {
		return err
	}
	if !ok {
		return fail(errs.Field("thing", "choose a chapter"))
	}
	g, err := a.s.Create(ctx, v, group.Draft{Name: d.Title, Template: group.Circle, Names: a.firstNames(r)})
	if err != nil {
		return fail(err)
	}
	if err := a.s.SetGoal(ctx, v, g.ID, group.Aim{Thing: c.Thing}); err != nil {
		return err
	}
	if d.Show {
		if err := a.s.ShowPlace(ctx, v, g.ID, true); err != nil {
			return err
		}
	}
	l, err := a.s.Invite(ctx, v, g.ID, group.Pass{Uses: 1, Days: 7})
	if err != nil {
		return err
	}
	return a.sheet(w, r, l)
}
