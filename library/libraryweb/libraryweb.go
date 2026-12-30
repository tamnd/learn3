// Package libraryweb has the reader: the pages of the subjects, the volumes and the sections.
package libraryweb

import (
	"embed"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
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

	// Finish returns the place at the end of a section where the viewer says that they read it, as HTML. It is empty for a visitor.
	Finish func(r *http.Request, section ref.Ref) (template.HTML, error)

	// Finished says which sections the viewer read. A table of contents marks these.
	Finished func(r *http.Request, sections ...ref.Ref) (map[ref.Ref]bool, error)

	// State returns what the viewer knows of a concept, as HTML for its page. It is empty for a visitor.
	State func(r *http.Request, concept ref.Ref) (template.HTML, error)

	// Card returns the place where the viewer makes a card from a concept, a theorem or an exercise, as HTML for its page. It is empty for a visitor, and for a thing that cannot be a card.
	Card func(r *http.Request, thing ref.Ref) (template.HTML, error)

	// Follow returns the button to follow a concept, as HTML for its page. It is empty for a visitor. Without it, nobody can follow a concept there.
	Follow func(r *http.Request, concept ref.Ref) (template.HTML, error)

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

// Web is the feature with the pages.
type Web struct {
	s   *library.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages. Each subject of the service gets its own address, as /math.
func New(s *library.Service, u *ui.UI, opt Options) (*Web, error) {
	link := ui.Link{URL: "/library", Word: "library", Icon: "library", Order: 10, Group: "learn"}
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

type group struct {
	Name  Name
	Links []Link
}

type subjectData struct {
	Name    Name
	Shelves []group
	Rights  Rights
}

func (a *Web) subject(w http.ResponseWriter, r *http.Request, b *book) error {
	d := subjectData{Name: b.name(b.Info.Title), Rights: b.rights()}
	for _, s := range b.Shelves {
		g := group{Name: b.name(s.Title)}
		for _, code := range s.Volumes {
			if v := b.Volume(code); v != nil {
				g.Links = append(g.Links, b.volume(v))
			}
		}
		if len(g.Links) > 0 {
			d.Shelves = append(d.Shelves, g)
		}
	}
	return a.web.Show(w, r, "subject", d)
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

type volumeData struct {
	Subject  Link
	Code     string
	Name     Name
	Needs    []Link
	Map      string // empty for a volume that defines no concept
	Path     string // the form for a path to this book, or empty
	Chapters []chapter
	Read     int // how many of the sections the viewer read
	All      int
	Rights   Rights
}

// chapter has its first page as its own link, so the list does not have the title of the chapter two times.
type chapter struct {
	Link
	Links []Link
}

func (a *Web) volume(w http.ResponseWriter, r *http.Request, b *book, v *pack.Volume) error {
	d := volumeData{Subject: Link{URL: "/" + b.Info.Subject, Name: b.name(b.Info.Title)}, Code: v.Code, Name: b.name(v.Title), Rights: b.rights()}
	d.Path = a.forms(r, ref.Ref{Kind: ref.Volume, Key: b.Info.Subject + "/" + v.Code}).Path
	for _, code := range v.Needs {
		if n := b.Volume(code); n != nil {
			d.Needs = append(d.Needs, b.volume(n))
		}
	}
	for i := range v.Chapters {
		d.Chapters = append(d.Chapters, b.chapter(&v.Chapters[i], ""))
		if len(b.defines(&v.Chapters[i])) > 0 {
			d.Map = b.url("map/" + v.Code)
		}
		d.All += len(v.Chapters[i].Sections)
	}
	var err error
	if d.Read, err = a.finished(r, d.Chapters); err != nil {
		return err
	}
	return a.web.Show(w, r, "volume", d)
}

// finished marks the sections that the viewer read, and counts them.
func (a *Web) finished(r *http.Request, chapters []chapter) (n int, err error) {
	if a.opt.Finished == nil {
		return 0, nil
	}
	links := map[ref.Ref]*Link{}
	for i := range chapters {
		c := &chapters[i]
		if c.URL != "" {
			links[c.ref()] = &c.Link
		}
		for j := range c.Links {
			links[c.Links[j].ref()] = &c.Links[j]
		}
	}
	read, err := a.opt.Finished(r, slices.Collect(maps.Keys(links))...)
	for x, l := range links {
		if l.Done = read[x]; l.Done {
			n++
		}
	}
	return n, err
}

// ref returns the section of a link.
func (l Link) ref() ref.Ref { return ref.Ref{Kind: ref.Section, Key: strings.TrimPrefix(l.URL, "/")} }

func (b *book) chapter(c *pack.Chapter, here string) chapter {
	out := chapter{Link: Link{Number: c.Number, Name: b.name(c.Title)}}
	for i := range c.Sections {
		s := &c.Sections[i]
		if s.Kind == "opening" {
			out.URL, out.Here = b.url(s.Path), s.Path == here
			continue
		}
		out.Links = append(out.Links, b.section(s, here))
	}
	return out
}

type sectionData struct {
	Volume  Link
	Chapter chapter
	Number  string
	Name    Name

	Text  template.HTML
	In    string   // the language of the text
	Other []string // the other languages that this text has
	Draft bool     // nobody has read this translation
	Prev  *Link
	Next  *Link

	Finish    template.HTML
	Notes     template.HTML
	Questions template.HTML
	Errors    template.HTML

	Rights Rights
}

func (a *Web) section(w http.ResponseWriter, r *http.Request, b *book, p library.Place) error {
	text, in, err := a.s.Section(r.Context(), b.Edition, p.Section.Path, b.lang)
	if err != nil {
		return err
	}
	items, err := a.s.Items(r.Context(), b.Edition, p.Section.Path)
	if err != nil {
		return err
	}
	marks, err := a.marks(r, b, items)
	if err != nil {
		return err
	}
	page := ref.Ref{Kind: ref.Section, Key: b.Info.Subject + "/" + p.Section.Path}
	text = library.Marks(text, func(label string) string { return marks[label] })
	if p.Section.Kind == "exercises" {
		if text, err = a.prompts(r, page, text); err != nil {
			return err
		}
	}
	d := sectionData{
		Volume: b.volume(p.Volume), Chapter: b.chapter(p.Chapter, p.Section.Path),
		Number: p.Section.Number, Name: b.name(p.Section.Title),
		Text: template.HTML(text), //nolint:gosec // library makes this HTML from the tokens that a pack can have
		In:   in, Draft: p.Section.State[in] == "draft", Rights: b.rights(),
	}
	if p.Section.Kind == "opening" {
		d.Number = p.Chapter.Number
	}
	for i, lang := range b.Info.Languages {
		if lang != in && (i == 0 || p.Section.State[lang] != "") {
			d.Other = append(d.Other, lang)
		}
	}
	prev, next := b.Around(p)
	for _, x := range []struct {
		to   library.Place
		link **Link
	}{{prev, &d.Prev}, {next, &d.Next}} {
		if x.to.Section != nil {
			l := b.section(x.to.Section, "")
			*x.link = &l
		}
	}
	chapters := []chapter{d.Chapter}
	if _, err := a.finished(r, chapters); err != nil {
		return err
	}
	d.Chapter = chapters[0]
	if a.opt.Finish != nil {
		if d.Finish, err = a.opt.Finish(r, page); err != nil {
			return err
		}
	}
	var shown []ref.Ref
	for _, label := range append([]string{p.Section.Label}, labels(items)...) {
		if to, ok := doc.Label(label, b.Info.Subject); ok {
			shown = append(shown, to)
		}
	}
	if d.Notes, err = a.notes(r, page, shown...); err != nil {
		return err
	}
	if d.Questions, err = a.questions(r, page); err != nil {
		return err
	}
	if d.Errors, err = a.errors(r, page, in); err != nil {
		return err
	}
	return a.web.Show(w, r, "section", d)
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
