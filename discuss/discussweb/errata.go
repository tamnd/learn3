package discussweb

import (
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// Source is the place of a text in the source of its book.
type Source struct {
	URL     string // the repository, as "https://github.com/owner/book"
	Label   string // as "thm:rank-nullity". It can be empty
	Section string // the path of the section, as "A1/02-systems/03-row-reduction"
}

// maxAddress is the size of an address that GitHub still takes.
const maxAddress = 7500

// maxQuote is the number of characters of a quote in an issue. The report has all of it.
const maxQuote = 300

// issue returns the address of the form for a new issue with the text of a report. It is empty when the source is not on GitHub.
func (s Source) issue(e discuss.Report, text, report string) string {
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" {
		return ""
	}
	owner, name, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")
	name = strings.TrimSuffix(name, ".git")
	if owner == "" || name == "" || strings.Contains(name, "/") {
		return ""
	}
	place, where := s.Section, "`"+s.Section+"`"
	if s.Label != "" {
		place, where = s.Label, "`"+s.Label+"` in "+where
	}
	head := "Where: " + where + "\nEdition: " + e.Edition + "\nLanguage: " + e.Lang + "\n\n"
	if quote := []rune(e.Quote); len(quote) > maxQuote {
		head += "> " + string(quote[:maxQuote]) + "…\n\n"
	} else if e.Quote != "" {
		head += "> " + e.Quote + "\n\n"
	}
	form := url.URL{Scheme: "https", Host: "github.com", Path: "/" + owner + "/" + name + "/issues/new"}
	address := func(text string) string {
		// A name in the text is one of this site, and GitHub must not send a message to a person with the same name there.
		body := strings.ReplaceAll(head+text, "@", "@\u200b") + "\n\nThe report: " + report
		form.RawQuery = url.Values{"title": {"Error in " + place}, "body": {body}}.Encode()
		return form.String()
	}
	for whole := address(text); ; {
		if len(whole) <= maxAddress || text == "" {
			return whole
		}
		// One character of the text has at most twelve in the address, and at least one.
		cut := max(0, len(text)-max(1, (len(whole)-maxAddress)/12))
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut]
		whole = address(strings.TrimSpace(text) + "…")
	}
}

// tell returns the address of the form for a report about a thing. The language is the one of the text in the book.
func tell(about ref.Ref, lang string) string {
	q := url.Values{"about": {about.String()}}
	if lang != "" {
		q.Set("lang", lang)
	}
	return "/questions/errors/new?" + q.Encode()
}

func (a *Web) errors(w http.ResponseWriter, r *http.Request) error {
	return a.list(w, r, "errors", discuss.Query{Errors: true, Open: r.URL.Query().Get("all") == ""})
}

// Errors returns the link to report an error in a text of a book, as HTML for the end of its page. When there are reports that wait, it has a link to them too.
func (a *Web) Errors(r *http.Request, about ref.Ref, lang string) (template.HTML, error) {
	names, err := a.names(r.Context(), about)
	if err != nil {
		return "", err
	}
	waiting, err := a.s.Reports(r.Context(), viewer(r), names, 1)
	if err != nil {
		return "", err
	}
	d := struct{ Tell, List string }{}
	if viewer(r).SignedIn() {
		d.Tell = tell(about, lang)
	}
	if len(waiting) > 0 {
		d.List = "/questions/errors?about=" + url.QueryEscape(about.String())
	}
	return a.web.Part(r, "errors", d)
}

// telling is the form for a report.
type telling struct {
	Text  string
	About ref.Ref
	Card  *ref.Card
	Quote string
	Lang  string           // the language of the text in the book
	Same  []discuss.Thread // reports about the same thing that wait

	Preview string

	Edit    *discuss.Thread // the report that the form changes
	Version int
	Changed bool

	quoted string
}

// Quoted returns the words of the book as HTML.
func (d telling) Quoted() string { return d.quoted }

// Editor describes the field.
func (d telling) Editor() ui.Editor {
	return ui.Editor{Name: "text", Text: d.Text, Profile: "answer", Max: discuss.MaxText, Preview: d.Preview}
}

// telling reads what a report is about, from the address of the form or from the form.
func (a *Web) telling(r *http.Request, q url.Values) (d telling, err error) {
	if d.About, err = thing(q.Get("about")); err != nil {
		return d, err
	}
	if d.About.IsZero() {
		return d, errPage
	}
	// The script of the reader knows only the label of a block on the page.
	if x, ok := doc.Label(q.Get("block"), d.About.Subject()); ok && (x.Kind == ref.Statement || x.Kind == ref.Exercise) {
		d.About = x
	}
	if d.Card, err = a.s.About(r.Context(), viewer(r), d.About); err != nil {
		return d, errPage
	}
	d.Quote, d.Lang, d.Text = q.Get("quote"), q.Get("lang"), lines(q.Get("text"))
	d.quoted = a.s.Quote(d.Quote)
	names, err := a.names(r.Context(), d.About)
	if err != nil {
		return d, err
	}
	if d.Same, err = a.s.Reports(r.Context(), viewer(r), names, boxSize); err != nil {
		return d, err
	}
	d.Same, err = a.finish(r, d.Same)
	return d, err
}

func (a *Web) faultPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.telling(r, r.URL.Query())
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "fault", d)
}

func (a *Web) fault(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.telling(r, f)
	if err != nil {
		return err
	}
	if f.Get("do") == "preview" {
		return a.previewFault(w, r, d)
	}
	t, err := a.s.Report(r.Context(), viewer(r), discuss.Fault{About: d.About, Quote: d.Quote, Lang: d.Lang, Text: d.Text})
	if err != nil {
		return a.web.Fail(w, r, "fault", d, err)
	}
	return to(w, r, t.URL()+"?done=tell")
}

func (a *Web) previewFault(w http.ResponseWriter, r *http.Request, d telling) (err error) {
	if d.Preview, err = a.s.Preview(r.Context(), a.view(r), d.Text); err != nil {
		return a.web.Fail(w, r, "fault", d, err)
	}
	return a.web.Show(w, r, "fault", d)
}

func (a *Web) changeFault(w http.ResponseWriter, r *http.Request, f url.Values, t *discuss.Thread) error {
	d := telling{Text: lines(f.Get("text")), Card: t.Card, Edit: t}
	d.Version, _ = strconv.Atoi(f.Get("version")) // zero is an old version, and the service says so
	if f.Get("do") == "preview" {
		return a.previewFault(w, r, d)
	}
	if _, err := a.s.Change(r.Context(), viewer(r), t.ID, discuss.Change{Text: &d.Text, Version: d.Version}); err != nil {
		if errs.KindOf(err) == errs.Conflict {
			d.Changed, d.Version = true, t.Version
		}
		return a.web.Fail(w, r, "fault", d, err)
	}
	return to(w, r, t.URL()+"?done=edit")
}

// erratum is the page of a report.
type erratum struct {
	talk
	Closed bool // the texts can give the solution of an exercise away that the viewer did not finish
	Open   bool // the address leads into the closed part
	Right  bool // the viewer can say if the changed text is right
	Sort   bool // the viewer is an editor
	State  discuss.State
	Issue  string // what the field for the address of the issue has
	Write  string // the address of the form for a new issue, or empty
}

// erratum makes the page of a report ready.
func (a *Web) erratum(r *http.Request, t discuss.Talk) (d erratum, err error) {
	if d.talk, err = a.texts(r, t, 0); err != nil {
		return d, err
	}
	closed, err := a.closed(r, t.Thread)
	if err != nil {
		return d, err
	}
	q, v, mine := r.URL.Query(), viewer(r), d.Question.Mine
	d.Closed, d.Open = closed && !mine, q.Has("open") || q.Has("page")
	e := t.Thread.Error
	if e == nil || t.Thread.Removed {
		return d, nil
	}
	d.Right, d.Sort, d.State, d.Issue = e.Changed != "" && (mine || v.Editor), v.Editor, e.State, e.Issue
	if d.Sort && e.Issue == "" && t.Thread.Text != "" {
		from, err := a.opt.Source(r.Context(), t.Thread.About)
		if err != nil {
			return d, err
		}
		d.Write = from.issue(*e, t.Thread.Text, httpx.Site(r, a.opt.URL)+t.Thread.URL())
	}
	return d, nil
}

// sort takes the form of an editor.
func (a *Web) sort(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	state, issue := discuss.State(f.Get("state")), f.Get("issue")
	t, err := a.s.Sort(r.Context(), viewer(r), x, discuss.Sorting{State: &state, Issue: &issue})
	if err != nil {
		return a.failed(w, r, x, err, func(d *erratum) { d.State, d.Issue = state, issue })
	}
	return to(w, r, t.URL()+"?done=sort")
}

// right takes the answer to the question if a changed text is right now.
func (a *Web) right(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	t, err := a.s.Right(r.Context(), viewer(r), x, f.Get("right") != "")
	if err != nil {
		return a.failed(w, r, x, err, nil)
	}
	return to(w, r, t.URL()+"?done=sort")
}

// failed shows the page of a report with an error, and with what the person wrote in the form.
func (a *Web) failed(w http.ResponseWriter, r *http.Request, x id.ID, problem error, fill func(*erratum)) error {
	t, err := a.s.Talk(r.Context(), viewer(r), x, 1)
	if err != nil || t.Thread.Kind != discuss.Erratum {
		return problem
	}
	d, err := a.erratum(r, t)
	if err != nil {
		return err
	}
	if fill != nil {
		fill(&d)
	}
	d.Form = nil // the page has one form with an error
	return a.web.Fail(w, r, "erratum", d, problem)
}
