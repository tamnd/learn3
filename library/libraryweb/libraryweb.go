// Package libraryweb has the reader: the pages of the subjects, the volumes and the sections.
package libraryweb

import (
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// Write is the address of the form for a new post, as "/posts/new". The page of a theorem, an exercise or a concept adds the parameter "about" with the reference. Without it, there is no link.
	Write string

	// Posts returns the posts about a thing as HTML. The address of the request can have the parameter "before". Without it, the pages have no posts.
	Posts func(r *http.Request, about ref.Ref) (template.HTML, error)

	// Note is the address of the form for a new note, as "/notes/new". The page of a theorem, an exercise or a concept adds the parameter "ref" with the reference. Without it, there is no link.
	Note string

	// Notes returns the notes of the viewer on a page as HTML. The page is about one thing, and a section shows others, as its theorems. Without it, the pages have no notes.
	Notes func(r *http.Request, page ref.Ref, others ...ref.Ref) (template.HTML, error)

	// Path is the address of the form for a path to a goal, as "/paths/new". The page of a concept or a book adds the parameter "goal" with the reference. Without it, there is no link.
	Path string

	// Practice returns the place where the viewer works on an exercise, as HTML. It gets the hint and the solution, each empty when there is none, and shows them at the right moment. The page of an exercise has it in the place of the hint and the solution. An empty result, as for a visitor, leaves them as they are.
	Practice func(r *http.Request, exercise ref.Ref, hint, solution template.HTML) (template.HTML, error)

	// Tries returns the words of the link from an exercise in the text to its page, as "Try it" or "Solved". An exercise without words, as for a visitor, has the links to its hint and its solution.
	Tries func(r *http.Request, exercises ...ref.Ref) (map[ref.Ref]string, error)

	// Finish returns the place at the end of a section where the viewer says that they read it, and what comes after that, as HTML. The first result is a line for the top of the page, as what the viewer wrote about the section. Both are empty for a visitor.
	Finish func(r *http.Request, end End) (top, html template.HTML, err error)

	// Untried says which exercises the viewer did not solve yet. The end of a section has a button to one of them. It is empty for a visitor.
	Untried func(r *http.Request, exercises ...ref.Ref) (map[ref.Ref]bool, error)

	// Finished says which sections the viewer read. A table of contents marks these.
	Finished func(r *http.Request, sections ...ref.Ref) (map[ref.Ref]bool, error)

	// Tiles says how far the viewer is with sections: 1 for a section that they read, 2 for one that they practised, and 3 for one that they know. A section with nothing is absent, and for a visitor the result is empty. The page of a book shows them. Without it, there are no tiles.
	Tiles func(r *http.Request, sections ...Part) (map[ref.Ref]int, error)

	// Learner says what the viewer read and met. The pages show how far each book is, and which books the viewer can read now. Without it, they are the same for all people.
	Learner func(r *http.Request) (Learner, error)

	// Want returns the button to put a thing on the list of what the viewer wants to learn, as HTML, and for a book the lines for its menu. Begun says that the viewer reads it already, and end that they read all of it. Both are empty for a visitor. Without it, there is no such list.
	Want func(r *http.Request, thing ref.Ref, begun, end bool) (button, more template.HTML, err error)

	// Learned says which books the viewer learned. A page about their reading leaves these out.
	Learned func(r *http.Request) (map[ref.Ref]bool, error)

	// State returns what the viewer knows of a concept, as HTML for its page. It is empty for a visitor.
	State func(r *http.Request, concept ref.Ref) (template.HTML, error)

	// Card returns the place where the viewer makes a card from a concept, a theorem or an exercise, as HTML for its page. It is empty for a visitor, and for a thing that cannot be a card.
	Card func(r *http.Request, thing ref.Ref) (template.HTML, error)

	// Follow returns the button to follow a concept, as HTML for its page. It is empty for a visitor. Without it, nobody can follow a concept there.
	Follow func(r *http.Request, concept ref.Ref) (template.HTML, error)

	// Tell returns the address where a viewer who read all of a book shares that. Without it, there is no button.
	Tell func(book ref.Ref) string

	// Articles returns a section with the articles that explain a concept as HTML, empty when there are none. Without it, the page of a concept has no articles.
	Articles func(r *http.Request, concept ref.Ref) (template.HTML, error)

	// Close returns a section with the texts about the concepts next to a concept, as HTML, empty when there are none. The page of a concept shows it. Without it, there is no such section.
	Close func(r *http.Request, concept ref.Ref, near []ref.Ref) (template.HTML, error)

	// Questions returns a section with the questions about a thing and the link to ask one, as HTML. For a section of a book it has the questions about the things in the section too. Without it, the pages have no questions.
	Questions func(r *http.Request, about ref.Ref) (template.HTML, error)

	// Talks returns the link to the talk about each prompt of a page with exercises, from the number of the prompt. The page shows it below the prompt. Without it, the prompts have no links.
	Talks func(r *http.Request, page ref.Ref) (func(n int) (template.HTML, error), error)

	// Errors returns the link to report an error in a section, a theorem or an exercise, as HTML for the end of its page. The language is the one of the text on the page. Without it, there is no link.
	Errors func(r *http.Request, about ref.Ref, lang string) (template.HTML, error)
}

// Part is a section with the concepts that it defines.
type Part struct {
	Section  ref.Ref
	Concepts []ref.Ref
}

// End is a section at its end, with its place in the book.
type End struct {
	Part
	Number  string // as "6.3", or empty
	Chapter string // the number of the chapter
	Steps   []Part // the numbered sections of the chapter
	Read    int    // how many of them the viewer read
	Tiles   string // one for each of them, for the template function "tiles"
	Minutes int    // the time to read the section
}

// Learner is what the pages must know about the viewer.
type Learner struct {
	Read  []ref.Ref        // the sections that they read, the newest one first
	Knows map[ref.Ref]bool // the concepts that they met, or know better
}

// Web is the feature with the pages.
type Web struct {
	s   *library.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages. Each subject of the service gets its own address, as /math.
func New(s *library.Service, u *ui.UI, opt Options) (*Web, error) {
	link := ui.Link{URL: "/library", Key: "g l", Word: "library", Icon: "library", Order: 10, Group: "learn"}
	for _, subject := range s.Subjects() {
		link.Also = append(link.Also, "/"+subject)
	}
	web, err := u.Web("library", files, link)
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "library.web".
func (a *Web) Name() string { return "library.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /library", a.library)
	// Two patterns take the place of one with {ref...}, so that another package can have addresses of two words, as /{handle}/{name}.
	m.Page("GET /ref/{ref}", a.ref)
	m.Page("GET /ref/{ref}/{more...}", a.ref)
	for _, subject := range a.s.Subjects() {
		m.Page("GET /"+subject, a.with(subject, a.subject))
		m.Page("GET /"+subject+"/{path}", a.with(subject, a.read))
		m.Page("GET /"+subject+"/{path}/{more...}", a.with(subject, a.read))
		m.Page("GET /"+subject+"/item/{label}", a.with(subject, a.item))
		m.Page("GET /"+subject+"/figures/{name}", a.figure, httpx.Cost(0))
	}
}

// rest returns the end of an address that starts with the word of that name.
func rest(r *http.Request, name string) string {
	first, more := r.PathValue(name), r.PathValue("more")
	if more == "" {
		return first
	}
	return first + "/" + more
}

// forms are the addresses of the forms for a post, for a note and for a path about something. They are empty for a visitor, who cannot write.
type forms struct{ Post, Note, Path string }

func (a *Web) forms(r *http.Request, about ref.Ref) (f forms) {
	if !access.From(r.Context()).SignedIn() {
		return f
	}
	if a.opt.Write != "" {
		f.Post = a.opt.Write + "?about=" + url.QueryEscape(about.String())
	}
	if a.opt.Note != "" {
		f.Note = a.opt.Note + "?ref=" + url.QueryEscape(about.String())
	}
	if a.opt.Path != "" && (about.Kind == ref.Concept || about.Kind == ref.Volume) {
		f.Path = a.opt.Path + "?goal=" + url.QueryEscape(about.String())
	}
	return f
}

func (a *Web) notes(r *http.Request, page ref.Ref, others ...ref.Ref) (template.HTML, error) {
	if a.opt.Notes == nil {
		return "", nil
	}
	return a.opt.Notes(r, page, others...)
}

func (a *Web) questions(r *http.Request, about ref.Ref) (template.HTML, error) {
	if a.opt.Questions == nil {
		return "", nil
	}
	return a.opt.Questions(r, about)
}

func (a *Web) errors(r *http.Request, about ref.Ref, lang string) (template.HTML, error) {
	if a.opt.Errors == nil {
		return "", nil
	}
	return a.opt.Errors(r, about, lang)
}

// talk has the notes of the viewer, and the articles, questions and posts about something, for the end of its page.
type talk struct {
	Notes     template.HTML
	Articles  template.HTML
	Questions template.HTML
	Close     template.HTML // about the concepts next to this one
	Posts     template.HTML
	Older     bool // this is not the first page, so it shows only the posts
}

func (a *Web) talk(r *http.Request, about ref.Ref) (t talk, err error) {
	if !r.URL.Query().Has("before") {
		if t.Notes, err = a.notes(r, about); err != nil {
			return t, err
		}
		if a.opt.Articles != nil && about.Kind == ref.Concept {
			if t.Articles, err = a.opt.Articles(r, about); err != nil {
				return t, err
			}
		}
		if t.Questions, err = a.questions(r, about); err != nil {
			return t, err
		}
	}
	if a.opt.Posts == nil {
		return t, nil
	}
	t.Older = r.URL.Query().Has("before")
	t.Posts, err = a.opt.Posts(r, about)
	t.Posts = template.HTML(strings.TrimSpace(string(t.Posts))) //nolint:gosec // it is the HTML of the other feature
	return t, err
}

// book is an edition for one request.
type book struct {
	*library.Edition
	a    *Web
	lang string
}

// with finds the current edition of a subject.
func (a *Web) with(subject string, page func(w http.ResponseWriter, r *http.Request, b *book) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		e, err := a.s.Current(r.Context(), subject)
		if err != nil {
			return err
		}
		return page(w, r, &book{e, a, a.u.Lang(r)})
	}
}

// Name is a title for a page: as HTML, and as text for a place without HTML.
type Name struct {
	HTML  template.HTML
	Plain string
}

func (b *book) name(t pack.Text) Name {
	text := b.Text(t, b.lang)
	return Name{template.HTML(b.a.s.Title(text)), b.a.s.Plain(text)} //nolint:gosec // Title escapes all but its own formulas
}

func (b *book) url(path string) string { return "/" + b.Info.Subject + "/" + path }

// Link is a line of a table of contents.
type Link struct {
	URL    string
	Number string
	Name   Name
	Here   bool
	Done   bool // the viewer read it
	Tile   int  // how far the viewer is, from 1 to 3
	Step   bool // it has a number, so the pages with tiles show one
}

func (b *book) volume(v *pack.Volume) Link {
	return Link{URL: b.url(v.Code), Number: v.Code, Name: b.name(v.Title)}
}

func (b *book) section(s *pack.Section, here string) Link {
	return Link{URL: b.url(s.Path), Number: s.Number, Name: b.name(s.Title), Here: s.Path == here}
}

// Rights says whose text it is, at the end of each page.
type Rights struct {
	pack.License
	Edition string
}

func (b *book) rights() Rights { return Rights{b.Info.License, b.Info.Edition} }

func (a *Web) library(w http.ResponseWriter, r *http.Request) error {
	type subject struct {
		URL    string
		Name   Name
		Counts pack.Counts
	}
	var list []subject
	for _, s := range a.s.Subjects() {
		e, err := a.s.Current(r.Context(), s)
		if errs.KindOf(err) == errs.NotFound {
			continue
		}
		if err != nil {
			return err
		}
		list = append(list, subject{"/" + s, (&book{e, a, a.u.Lang(r)}).name(e.Info.Title), e.Info.Counts})
	}
	if len(list) == 1 {
		http.Redirect(w, r, list[0].URL, http.StatusSeeOther)
		return nil
	}
	return a.web.Show(w, r, "library", list)
}

// read shows what an address in a subject means now: a volume, a section, or an old name of one.
func (a *Web) read(w http.ResponseWriter, r *http.Request, b *book) error {
	path := rest(r, "path")
	if v := b.Volume(path); v != nil {
		return a.volume(w, r, b, v)
	}
	if p, ok := b.Section(path); ok && p.Section.Path == path {
		return a.section(w, r, b, p)
	}
	if id, ok := strings.CutPrefix(path, "concepts/"); ok {
		return a.concept(w, r, b, id)
	}
	if name, ok := strings.CutPrefix(path, "map/"); ok {
		return a.mapOf(w, r, b, name)
	}
	kind := ref.Section
	if !strings.Contains(path, "/") {
		kind = ref.Volume
	}
	return a.lead(w, r, ref.Ref{Kind: kind, Key: b.Info.Subject + "/" + strings.TrimSuffix(path, "/")})
}

// prompts puts the link to the talk below each prompt.
func (a *Web) prompts(r *http.Request, page ref.Ref, text string) (string, error) {
	if a.opt.Talks == nil {
		return text, nil
	}
	link, err := a.opt.Talks(r, page)
	if err != nil {
		return "", err
	}
	return library.Prompts(text, func(n int, _ string) string {
		part, wrong := link(n)
		if err == nil {
			err = wrong
		}
		return string(part)
	}), err
}

func (a *Web) ref(w http.ResponseWriter, r *http.Request) error {
	to, err := ref.Parse(rest(r, "ref"))
	if err != nil {
		return errs.Wrap(errs.NotFound, err, "this address leads to nothing")
	}
	return a.lead(w, r, to)
}

type goneData struct {
	Title, Edition string
	Subject        string
}

// lead sends the browser to the place of a reference. For something that is gone it shows the title that it had.
func (a *Web) lead(w http.ResponseWriter, r *http.Request, to ref.Ref) error {
	found, err := a.s.Find(r.Context(), []ref.Ref{to}, a.u.Lang(r))
	if err != nil {
		return err
	}
	f, ok := found[to]
	switch {
	case !ok:
		return errs.New(errs.NotFound, "this address leads to nothing")
	case f.Gone != "":
		return a.web.ShowAs(w, r, http.StatusGone, "gone", goneData{f.Title, f.Gone, "/" + to.Subject()})
	}
	// The next edition can move it, so a browser must not keep this answer.
	w.Header().Set("Cache-Control", "no-cache")
	http.Redirect(w, r, f.URL, http.StatusFound)
	return nil
}

// figure sends a figure. Its name is the hash of its content, so a browser can keep it for a year. The policy stops a script in it, if one should ever come through the check of the pack.
func (a *Web) figure(w http.ResponseWriter, r *http.Request) error {
	b, kind, err := a.s.Figure(r.Context(), r.PathValue("name"))
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; font-src data:; sandbox")
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(b) // an error here means that the client left
	return nil
}
