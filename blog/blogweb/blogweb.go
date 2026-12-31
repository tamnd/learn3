// Package blogweb has the pages of articles: the lists, an article for its readers, the editor that saves by itself, and the page that publishes.
package blogweb

import (
	"context"
	"embed"
	"encoding/json/v2"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Options are the parts that a host can give. All can be empty.
type Options struct {
	// URL is the address of the site. Search engines, other sites and feed readers get it with an article.
	URL string

	// React shows the reactions below an article. Without it there are none.
	React ui.Reactor

	// Write is the address of the form for a post, as "/posts/new". Below an article is then a link to write a post about it.
	Write string

	// Begin returns the first text of a new article from another thing, as a note of the viewer. The address of the form names the thing in "from". Without it, a new article is empty.
	Begin func(r *http.Request, from string) (title, text string, err error)

	// Opened says which exercises the viewer finished. A hidden text with the solution of such an exercise is open.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)

	// Comments returns the comments under an article and the form for a new one, as HTML. Without it, an article has no comments.
	Comments func(r *http.Request, article ref.Ref) (template.HTML, error)

	// Shelve returns the address of the form that puts an article on the shelf of a group. Without it, there is no link.
	Shelve func(article ref.Ref) string

	// Report says that the site has the page /report, as moderateweb does.
	Report bool
}

// Web is the feature with the pages.
type Web struct {
	s   *blog.Service
	opt Options
	u   *ui.UI
	web *ui.Web
}

// New reads the files of the pages.
func New(s *blog.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("blog", files, ui.Link{URL: "/articles", Key: "g p", Word: "articles", Icon: "articles", Order: 33, Group: "people", Writes: true}, ui.Link{URL: "/articles/new", Word: "article", Icon: "articles", Order: 84, New: true})
	if err != nil {
		return nil, err
	}
	return &Web{s, opt, u, web}, nil
}

// Name returns "blog.web".
func (a *Web) Name() string { return "blog.web" }

// maxBody has place for an article of the largest size: a form sends some characters as nine.
const maxBody = 9*blog.MaxText + 1<<16

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member, large := httpx.Member(), httpx.MaxBody(maxBody)
	m.Page("GET /articles", a.all)
	m.Page("GET /articles/"+atomFile, a.mainFeed)
	m.Page("GET /articles/"+jsonFile, a.mainFeed)
	m.Page("GET /articles/followed", a.followed, member)
	m.Page("GET /articles/mine", a.mine, member)
	m.Page("GET /articles/new", a.newPage, member)
	m.Page("POST /articles", a.create, large)
	m.Page("POST /articles/preview", a.preview, large)
	m.Page("GET /articles/{id}", a.draft)
	m.Page("POST /articles/{id}", a.save, large)
	m.Page("GET /articles/{id}/edit", a.editPage, member)
	m.Page("GET /articles/{id}/publish", a.publishPage, member)
	m.Page("POST /articles/{id}/publish", a.publish)
	m.Page("POST /articles/{id}/unpublish", a.unpublish)
	m.Page("GET /articles/{id}/delete", a.deletePage, member)
	m.Page("POST /articles/{id}/delete", a.delete)
	m.Page("GET /series/{id}", a.arrangePage, member)
	m.Page("POST /series/{id}", a.arrange)
	m.Page("GET /{handle}/{slug}", a.article)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

func (a *Web) view(r *http.Request) doc.View {
	return doc.View{Word: a.u.Word(r), Opened: a.opt.Opened}
}

func missing() error { return errs.New(errs.NotFound, "this page does not exist") }

// number reads an id from an address. A broken one is a page that does not exist.
func number(s string) (id.ID, error) {
	if s == "" {
		return 0, nil
	}
	x, err := id.Parse(s)
	if err != nil {
		return 0, missing()
	}
	return x, nil
}

func address(x id.ID) string { return "/articles/" + x.String() }

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// own returns the article of the address as its author works on it.
func (a *Web) own(r *http.Request) (blog.Draft, error) {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return blog.Draft{}, err
	}
	return a.s.Get(r.Context(), viewer(r), x)
}

// draft shows the author the text of now. Anybody else goes to the public article.
func (a *Web) draft(w http.ResponseWriter, r *http.Request) error {
	d, err := a.own(r)
	if errs.KindOf(err) == errs.NotFound {
		x, _ := number(r.PathValue("id")) // a wrong one is zero, and no article has it
		p, err := a.s.Read(r.Context(), viewer(r), x)
		if err != nil {
			return err
		}
		return to(w, r, p.URL)
	}
	if err != nil {
		return err
	}
	html, err := a.s.Preview(r.Context(), viewer(r), a.view(r), d.Text)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "draft", struct {
		blog.Draft
		HTML string
	}{d, html})
}

// writing is the form for the text.
type writing struct {
	ID      id.ID // zero for a new article
	Title   string
	Text    string
	Version int
	Live    bool        // readers do not see the text of the form
	Other   *blog.Draft // the text from another device
}

// To is the address that takes the form.
func (d writing) To() string {
	if d.ID == 0 {
		return "/articles"
	}
	return address(d.ID)
}

func (a *Web) newPage(w http.ResponseWriter, r *http.Request) error {
	var d writing
	if from := r.URL.Query().Get("from"); from != "" && a.opt.Begin != nil {
		var err error
		if d.Title, d.Text, err = a.opt.Begin(r, from); errs.KindOf(err) == errs.NotFound {
			return missing()
		} else if err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "write", d)
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.own(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "write", writing{ID: d.ID, Title: d.Title, Text: d.Text, Version: d.Version, Live: d.State == blog.Published})
}

// lines is a text of a form. A browser sends each new line as two characters.
func lines(f url.Values, name string) string { return strings.ReplaceAll(f.Get(name), "\r\n", "\n") }

func read(r *http.Request) (d writing, err error) {
	f, err := httpx.Form(r)
	if err != nil {
		return d, err
	}
	d.Title, d.Text = f.Get("title"), lines(f, "text")
	d.Version, _ = strconv.Atoi(f.Get("version")) // zero is no version, and the service says so
	return d, nil
}

func (a *Web) create(w http.ResponseWriter, r *http.Request) error {
	d, err := read(r)
	if err != nil {
		return err
	}
	if strings.TrimSpace(d.Title+d.Text) == "" && r.Header.Get("X-Part") == "" {
		return to(w, r, "/articles/mine") // the person changed their mind
	}
	x, err := a.s.Create(r.Context(), viewer(r), blog.Change{Title: &d.Title, Text: &d.Text})
	return a.answer(w, r, d, x, err)
}

func (a *Web) save(w http.ResponseWriter, r *http.Request) error {
	d, err := read(r)
	if err != nil {
		return err
	}
	if d.ID, err = number(r.PathValue("id")); err != nil {
		return err
	}
	x, err := a.s.Save(r.Context(), viewer(r), d.ID, blog.Change{Version: d.Version, Title: &d.Title, Text: &d.Text})
	return a.answer(w, r, d, x, err)
}

// saved is the answer to the script of the editor.
type saved struct {
	ID      string `json:"id,omitzero"`
	Version int    `json:"version,omitzero"`
	Problem string `json:"problem,omitzero"` // why the text is not saved
}

func (a *Web) answer(w http.ResponseWriter, r *http.Request, d writing, x blog.Draft, err error) error {
	if r.Header.Get("X-Part") != "" {
		return a.tell(w, r, x, err)
	}
	if err == nil {
		return to(w, r, address(x.ID))
	}
	if errs.KindOf(err) == errs.Conflict {
		other, err := a.s.Get(r.Context(), viewer(r), d.ID)
		if err != nil {
			return err
		}
		// The page shows the other text, so the next save is about that one.
		d.Other, d.Version = &other, other.Version
	}
	return a.web.Fail(w, r, "write", d, err)
}

func (a *Web) tell(w http.ResponseWriter, r *http.Request, x blog.Draft, err error) error {
	status, out := http.StatusOK, saved{}
	if err != nil {
		text, ok := a.web.Message(r, err)
		if !ok {
			return err
		}
		httpx.Wait(w, err)
		status, out.Problem = httpx.StatusOf(err), text
	} else {
		out.ID, out.Version = x.ID.String(), x.Version
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.MarshalWrite(w, out)
}

// preview returns the HTML of a part of a text for the script of the editor.
func (a *Web) preview(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	html, err := a.s.Preview(r.Context(), viewer(r), a.view(r), lines(f, "text"))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err = w.Write([]byte(html))
	return err
}

func (a *Web) unpublish(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	if _, err := a.s.Unpublish(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, address(x))
}

func (a *Web) deletePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.own(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "delete", d)
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, "/articles/mine")
}
