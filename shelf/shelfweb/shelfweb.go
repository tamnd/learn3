// Package shelfweb has the pages of the shelves of groups.
package shelfweb

import (
	"cmp"
	"context"
	"embed"
	"html/template"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/shelf"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// URL returns the address of a shelf.
func URL(channel id.ID) string { return "/shelf/" + channel.String() }

// PutURL returns the address of the form that puts a thing on a shelf.
func PutURL(thing ref.Ref) string { return "/shelf/put?thing=" + thing.String() }

// Options connects the pages with other features.
type Options struct {
	// Own returns the newest notes and articles of the viewer, for the form on the page of a shelf. It is necessary.
	Own func(ctx context.Context, v access.Viewer) ([]ref.Card, error)

	// Card returns the card of a thing that the viewer can put on a shelf. The card is empty for all other things. It is necessary.
	Card func(ctx context.Context, v access.Viewer, thing ref.Ref) (ref.Card, error)

	// Opened says which exercises the viewer finished. A hidden text with the solution of such an exercise is open.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)

	// Comments returns the comments under a note on a shelf and the form for a new one, as HTML. Without it, there are no comments.
	Comments func(r *http.Request, entry ref.Ref) (template.HTML, error)

	// Aside returns the address of the page about a channel. Without it, there is no link.
	Aside func(channel id.ID) string

	// Report says that the site has the page /report, as moderateweb does.
	Report bool
}

// Web is the feature with the pages.
type Web struct {
	s   *shelf.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *shelf.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Own == nil || opt.Card == nil {
		return nil, errs.New(errs.Internal, "shelfweb: the options need Own and Card")
	}
	web, err := u.Web("shelf", files)
	return &Web{s, u, web, opt}, err
}

// Name returns "shelf.web".
func (a *Web) Name() string { return "shelf.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member := httpx.Member()
	m.Page("GET /shelf/{id}", a.list)
	m.Page("GET /shelf/{id}/add", a.addPage, member)
	m.Page("POST /shelf/{id}", a.add, member)
	m.Page("GET /shelf/put", a.putPage, member)
	m.Page("POST /shelf/put", a.put, member)
	m.Page("GET /shelved/{id}", a.read)
	m.Page("POST /shelved/{id}/take", a.take, member)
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

// head is the shelf that a page belongs to.
type head struct{ shelf.Shelf }

// URL returns the page of the shelf.
func (h head) URL() string { return URL(h.ID) }

// PartOf returns the page of the group.
func (h head) PartOf() string { return h.Group.URL }

type listData struct {
	head
	Aside   string
	Entries []shelf.Entry
	Before  bool // the page is not the first one
	Next    string
}

func (a *Web) list(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	before, _ := id.Parse(r.URL.Query().Get("before")) // a broken one is the first page
	p, err := a.s.List(r.Context(), viewer(r), x, before)
	if err != nil {
		return err
	}
	d := listData{head: head{p.Shelf}, Entries: p.Entries, Before: before != 0}
	if a.opt.Aside != nil {
		d.Aside = a.opt.Aside(x)
	}
	if p.Next != 0 {
		d.Next = d.URL() + "?before=" + p.Next.String()
	}
	return a.web.Show(w, r, "shelf", d)
}

type addData struct {
	head
	Things []ref.Card
}

func (a *Web) adding(r *http.Request) (d addData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	if d.Shelf, err = a.s.Shelf(r.Context(), viewer(r), x); err != nil {
		return d, err
	}
	d.Things, err = a.opt.Own(r.Context(), viewer(r))
	return d, err
}

func (a *Web) addPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.adding(r)
	if err != nil {
		return err
	}
	if !d.Rights.Write {
		return to(w, r, d.URL())
	}
	return a.web.Show(w, r, "add", d)
}

func (a *Web) add(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	thing, _ := ref.Parse(f.Get("thing")) // a broken one is not a thing of the viewer
	if _, wrong := a.s.Put(r.Context(), viewer(r), x, thing); wrong != nil {
		d, err := a.adding(r)
		if err != nil {
			return err
		}
		return a.web.Fail(w, r, "add", d, wrong)
	}
	return to(w, r, URL(x)+"?done=put")
}

type putData struct {
	Thing   ref.Card
	Shelves []shelf.Shelf // the ones where the thing is not
	Chosen  id.ID
}

func (a *Web) putting(r *http.Request, thing string) (d putData, err error) {
	x, err := ref.Parse(thing)
	if err == nil {
		d.Thing, err = a.opt.Card(r.Context(), viewer(r), x)
	}
	if errs.KindOf(err) == errs.NotFound || d.Thing.Ref.IsZero() {
		return d, errs.New(errs.NotFound, "this page does not exist")
	}
	if err != nil {
		return d, err
	}
	if d.Shelves, err = a.s.Open(r.Context(), viewer(r)); err != nil || len(d.Shelves) == 0 {
		return d, err
	}
	d.Chosen = d.Shelves[0].ID
	return d, nil
}

func (a *Web) putPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.putting(r, r.URL.Query().Get("thing"))
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "put", d)
}

func (a *Web) put(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.putting(r, f.Get("thing"))
	if err != nil {
		return err
	}
	x, _ := id.Parse(f.Get("shelf")) // no shelf has the id zero
	d.Chosen = cmp.Or(x, d.Chosen)
	if _, err := a.s.Put(r.Context(), viewer(r), x, d.Thing.Ref); err != nil {
		return a.web.Fail(w, r, "put", d, err)
	}
	return to(w, r, URL(x)+"?done=put")
}

type readData struct {
	head
	shelf.Entry
	Text     shelf.Text
	Report   string // the address of the form for a report
	Comments template.HTML
}

// URL returns the page of the shelf.
func (d readData) URL() string { return d.head.URL() }

func (a *Web) read(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	e, on, err := a.s.Get(r.Context(), viewer(r), x)
	if err != nil {
		return err
	}
	if e.Thing.Kind != ref.Note {
		return to(w, r, e.URL)
	}
	d := readData{head: head{on}, Entry: e}
	if d.Entry, _, d.Text, err = a.s.Read(r.Context(), viewer(r), doc.View{Word: a.u.Word(r), Opened: a.opt.Opened}, x); err != nil {
		return err
	}
	// The author gave the note to a group, so a search engine must not keep it.
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	about := ref.Of(ref.Entry, x)
	if a.opt.Report && viewer(r).SignedIn() && viewer(r).User != d.Text.Author.ID {
		d.Report = "/report?object=" + about.String() + "&back=" + e.URL
	}
	if a.opt.Comments != nil {
		if d.Comments, err = a.opt.Comments(r, about); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "read", d)
}

func (a *Web) take(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	e, on, err := a.s.Get(r.Context(), viewer(r), x)
	if err != nil && errs.KindOf(err) != errs.NotFound {
		return err
	}
	if err := a.s.Take(r.Context(), viewer(r), x); err != nil {
		return err
	}
	// The page of the note comes back to itself. A person who cannot see the shelf has only this one.
	if back := f.Get("back"); back != "" || on.ID == 0 {
		return to(w, r, ui.Local(back, "/notes"))
	}
	return to(w, r, URL(e.Shelf)+"?done=take")
}

// Of returns the shelves where the viewer put a thing, and a link to the form for another one. It is empty for a person who has no shelf.
func (a *Web) Of(r *http.Request, thing ref.Ref) (template.HTML, error) {
	list, err := a.s.Of(r.Context(), viewer(r), thing)
	if err != nil {
		return "", err
	}
	open, err := a.s.Open(r.Context(), viewer(r))
	if err != nil || len(list)+len(open) == 0 {
		return "", err
	}
	d := struct {
		List      []shelf.Placed
		Put, Back string
	}{List: list, Back: r.URL.Path}
	if len(open) > 0 {
		d.Put = PutURL(thing)
	}
	return a.web.Part(r, "of", d)
}
