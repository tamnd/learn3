package noteweb

import (
	"html/template"
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
)

// about reads what a new note is about from the address or the form of the editor.
func (a *Web) about(r *http.Request, d *writing, thing string) error {
	if thing == "" {
		return nil
	}
	to, err := ref.Parse(thing)
	if err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	d.Place, err = a.s.At(r.Context(), viewer(r), to)
	return err
}

// margin is the notes of the viewer on a page of a book.
type margin struct {
	Page  ref.Ref
	Write bool   // the page has a text, so the script can make notes on its words
	Error string // the address of the form to report an error in the text, or empty
	Ask   string // the address of the form for a question, or empty
	Card  string // the address that makes a card, or empty
	Notes []scrap
}

// Fields are the parts of a place that the script fills.
func (margin) Fields() []string { return []string{"block", "quote", "before", "after", "lang"} }

// scrap is a note at its place.
type scrap struct {
	note.Note
	Block string // the id of the block in the HTML of the page, or empty when the note is about the whole page
}

func scrapOf(n note.Note, page ref.Ref) scrap {
	s := scrap{Note: n}
	if _, label, _ := strings.Cut(n.Place.Ref.Key, "/"); n.Place.Ref != page && strings.Contains(label, ":") && n.Place.Ref.Kind != ref.Section {
		s.Block = label
	}
	return s
}

// Margin returns the notes of the viewer on a page, as HTML for the end of it. The page is about one thing, and it can show others, as the theorems of a section. A visitor has none.
func (a *Web) Margin(r *http.Request, page ref.Ref, others ...ref.Ref) (template.HTML, error) {
	if !viewer(r).SignedIn() {
		return "", nil
	}
	things := append([]ref.Ref{page}, others...)
	notes, err := a.s.On(r.Context(), viewer(r), things)
	if err != nil {
		return "", err
	}
	all := make([]*note.Note, len(notes))
	for i := range notes {
		all[i] = &notes[i]
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return "", err
	}
	// The order of the page is easier to read than the order of the days.
	at := make(map[ref.Ref]int, len(things))
	for i, thing := range things {
		at[thing] = i
	}
	slices.SortStableFunc(notes, func(x, y note.Note) int { return at[x.Place.Ref] - at[y.Place.Ref] })
	d := margin{Page: page, Write: page.Kind == ref.Section, Error: a.opt.Error, Ask: a.opt.Ask, Card: a.opt.Card}
	for _, n := range notes {
		d.Notes = append(d.Notes, scrapOf(n, page))
	}
	return a.web.Part(r, "margin", d)
}

// scribble makes a note on some words of a page. The script gets the line for the list, and a form without a script goes back to the page.
func (a *Web) scribble(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	page, err := ref.Parse(f.Get("page"))
	if err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	p := note.Place{Ref: page, Quote: f.Get("quote"), Before: f.Get("before"), After: f.Get("after"), Lang: f.Get("lang")}
	if block, ok := doc.Label(f.Get("block"), page.Subject()); ok {
		p.Ref = block
	}
	n, err := a.s.Create(r.Context(), viewer(r), note.Draft{Text: strings.ReplaceAll(f.Get("text"), "\r\n", "\n"), Place: &p})
	script := r.Header.Get("X-Part") != ""
	if err != nil && script {
		return a.tell(w, r, n, err)
	}
	if err != nil {
		return err
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), &n); err != nil {
		return err
	}
	if !script {
		return to(w, r, n.Place.URL)
	}
	part, err := a.web.Part(r, "scrap", scrapOf(n, page))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_, err = w.Write([]byte(part))
	return err
}
