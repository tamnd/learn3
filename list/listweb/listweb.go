// Package listweb has the pages of lists of people.
package listweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/list"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// Find returns the person with a handle, as account.Service.Find does. It is necessary.
	Find func(ctx context.Context, handle string) (id.ID, error)

	// Posts returns the timeline of some people as HTML, as postweb.Web.By does. Without it, the page of a list has the people and no posts.
	Posts func(r *http.Request, people []id.ID) (template.HTML, error)
}

// Web is the feature with the pages.
type Web struct {
	s      *list.Service
	web    *ui.Web
	people access.People
	opt    Options
}

// New reads the files of the pages.
func New(s *list.Service, people access.People, u *ui.UI, opt Options) (*Web, error) {
	if opt.Find == nil {
		return nil, errs.New(errs.Internal, "listweb: the options need Find")
	}
	web, err := u.Web("list", files, ui.Link{URL: "/lists", Word: "lists", Icon: "lists", Order: 30, Menu: true, Member: true})
	if err != nil {
		return nil, err
	}
	return &Web{s, web, people, opt}, nil
}

// Name returns "list.web".
func (a *Web) Name() string { return "list.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /lists", a.lists, httpx.Member())
	m.Page("GET /lists/new", a.newPage, httpx.Member())
	m.Page("POST /lists", a.create)
	m.Page("GET /lists/{id}", a.list)
	m.Page("POST /lists/{id}/follow", a.follow)
	m.Page("GET /lists/{id}/people", a.members)
	m.Page("POST /lists/{id}/people", a.change)
	m.Page("GET /lists/{id}/edit", a.editPage, httpx.Member())
	m.Page("POST /lists/{id}/edit", a.edit)
	m.Page("GET /lists/{id}/delete", a.sure("delete"), httpx.Member())
	m.Page("POST /lists/{id}/delete", a.delete)
	m.Page("GET /lists/{id}/leave", a.sure("leave"), httpx.Member())
	m.Page("POST /lists/{id}/leave", a.leave)
	m.Page("GET /people/{handle}/lists", a.person)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// number reads the id in the address. A broken one is a page that does not exist.
func number(r *http.Request) (id.ID, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

func address(l id.ID) string { return "/lists/" + l.String() }

type listsData struct{ Mine, Followed, With []list.List }

func (a *Web) lists(w http.ResponseWriter, r *http.Request) (err error) {
	ctx, v, d := r.Context(), viewer(r), listsData{}
	if d.Mine, err = a.s.Of(ctx, v, v.User); err != nil {
		return err
	}
	if d.Followed, err = a.s.Followed(ctx, v); err != nil {
		return err
	}
	if d.With, err = a.s.With(ctx, v); err != nil {
		return err
	}
	return a.web.Show(w, r, "lists", d)
}

type listData struct {
	list.List
	People []access.Person // without a timeline
	Posts  template.HTML
	Before bool
}

// Shows returns the list for the preview of a link to the page.
func (d listData) Shows() ref.Ref { return ref.Of(ref.List, d.ID) }

func (a *Web) list(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	d := listData{Before: r.URL.Query().Has("before")}
	if d.List, err = a.s.Get(r.Context(), viewer(r), x); err != nil {
		return err
	}
	if a.opt.Posts == nil {
		d.People, err = a.s.People(r.Context(), viewer(r), x)
	} else {
		var people []id.ID
		if people, err = a.s.Members(r.Context(), viewer(r), x); err == nil {
			d.Posts, err = a.opt.Posts(r, people)
			d.Posts = template.HTML(strings.TrimSpace(string(d.Posts))) //nolint:gosec // it is the HTML of the other feature
		}
	}
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "list", d)
}

func (a *Web) follow(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if f.Get("do") == "unfollow" {
		err = a.s.Unfollow(r.Context(), viewer(r), x)
	} else {
		err = a.s.Follow(r.Context(), viewer(r), x)
	}
	if err != nil {
		return err
	}
	return to(w, r, ui.Local(f.Get("back"), address(x)))
}

// form is a new list, or the change of one.
type form struct {
	List   *list.List // the one that changes
	Name   string
	About  string
	Public bool
	Person string // the user name of a person for the new list
}

func read(f url.Values) form {
	return form{Name: f.Get("name"), About: f.Get("about"), Public: f.Get("who") == "public", Person: f.Get("person")}
}

func (a *Web) newPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "form", form{Person: r.URL.Query().Get("person")})
}

func (a *Web) create(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, person := read(f), id.ID(0)
	if d.Person != "" {
		if person, err = a.find(r, "person", d.Person); err != nil {
			return a.web.Fail(w, r, "form", d, err)
		}
	}
	l, err := a.s.Create(r.Context(), viewer(r), list.Draft{Name: d.Name, About: d.About, Public: d.Public})
	if err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	if person == 0 {
		return to(w, r, address(l.ID)+"/people")
	}
	if err := a.s.Add(r.Context(), viewer(r), l.ID, person); err != nil {
		return err
	}
	return to(w, r, address(l.ID))
}

// mine returns a list of the viewer, for a page that only its owner can use.
func (a *Web) mine(r *http.Request) (list.List, error) {
	x, err := number(r)
	if err != nil {
		return list.List{}, err
	}
	l, err := a.s.Get(r.Context(), viewer(r), x)
	if err == nil && !l.Mine {
		err = errs.New(errs.Denied, "only the owner can change a list")
	}
	return l, err
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	l, err := a.mine(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "form", form{List: &l, Name: l.Name, About: l.About, Public: l.Public})
}

func (a *Web) edit(w http.ResponseWriter, r *http.Request) error {
	l, err := a.mine(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := read(f)
	d.List = &l
	if _, err := a.s.Edit(r.Context(), viewer(r), l.ID, list.Edit{Name: &d.Name, About: &d.About, Public: &d.Public}); err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	return to(w, r, address(l.ID))
}

type membersData struct {
	List   list.List
	People []access.Person
	Handle string
}

func (a *Web) membersOf(r *http.Request) (d membersData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	if d.List, err = a.s.Get(r.Context(), viewer(r), x); err != nil {
		return d, err
	}
	d.People, err = a.s.People(r.Context(), viewer(r), x)
	return d, err
}

func (a *Web) members(w http.ResponseWriter, r *http.Request) error {
	d, err := a.membersOf(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "people", d)
}

// find returns the person whose user name is in a field of a form. When there is none, the field is wrong, and the form stays.
func (a *Web) find(r *http.Request, field, handle string) (id.ID, error) {
	person, err := a.opt.Find(r.Context(), handle)
	if errs.KindOf(err) == errs.NotFound {
		err = errs.Field(field, "there is no person with this user name")
	}
	return person, err
}

// change adds a person to a list or takes them off. The button of the form names the action.
func (a *Web) change(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	do := a.s.Add
	if f.Get("do") == "remove" {
		do = a.s.Remove
	}
	handle := strings.TrimPrefix(strings.TrimSpace(f.Get("handle")), "@")
	person, err := a.find(r, "handle", handle)
	if err == nil {
		err = do(r.Context(), viewer(r), x, person)
	}
	if err != nil {
		d, broken := a.membersOf(r)
		if broken != nil {
			return broken
		}
		d.Handle = handle
		return a.web.Fail(w, r, "people", d, err)
	}
	return to(w, r, ui.Local(f.Get("back"), address(x)+"/people"))
}

// sure is the page before an action that nobody can take back.
func (a *Web) sure(page string) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		x, err := number(r)
		if err != nil {
			return err
		}
		l, err := a.s.Get(r.Context(), viewer(r), x)
		if err != nil {
			return err
		}
		if l.Mine != (page == "delete") {
			return errs.New(errs.NotFound, "this page does not exist")
		}
		return a.web.Show(w, r, page, l)
	}
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, "/lists")
}

func (a *Web) leave(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	if err := a.s.Remove(r.Context(), viewer(r), x, viewer(r).User); err != nil {
		return err
	}
	return to(w, r, address(x))
}

type personData struct {
	Person access.Person
	Me     bool
	Places []list.Place // the lists of the viewer
	Lists  []list.List  // the lists of the person that the viewer can see
}

// person shows the lists of a person, and lets the viewer put the person on their own ones.
func (a *Web) person(w http.ResponseWriter, r *http.Request) error {
	ctx, v := r.Context(), viewer(r)
	x, err := a.opt.Find(ctx, r.PathValue("handle"))
	if err != nil {
		return err
	}
	if v.SignedIn() && v.User != x {
		blocks, err := a.people.Blocks(ctx, v.User, x)
		if err != nil {
			return err
		}
		if blocks {
			return errs.New(errs.NotFound, "there is no person with this user name")
		}
	}
	people, err := a.people.People(ctx, []id.ID{x})
	if err != nil {
		return err
	}
	d := personData{Person: people[x], Me: v.SignedIn() && v.User == x}
	if v.SignedIn() && !d.Me {
		if d.Places, err = a.s.Places(ctx, v, x); err != nil {
			return err
		}
	}
	if d.Lists, err = a.s.Of(ctx, v, x); err != nil {
		return err
	}
	return a.web.Show(w, r, "person", d)
}
