package noteweb

import (
	"cmp"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// Spot is the place of a thing in the books.
type Spot struct {
	Book    ref.Ref
	Title   template.HTML // of the book
	Plain   string        // the same without HTML
	Cover   ui.Cover
	Number  string // of the section, as "6.3", or empty
	Section string // the title of the section, empty when the thing is a book
	At      int    // the place of the section in the order of all books of the subject
}

// tab is one of the lists of notes.
type tab struct {
	URL   string
	Title template.HTML // of a book
	Notes int
	Here  bool
}

// paper is a note on the list. A sentence about a section has no title of its own, and a mark can be only the words of the book.
type paper struct {
	note.Note
	Spot  *Spot
	Named bool   // it has a title that the first words do not repeat
	Quote string // HTML
	Words string // HTML
}

// Big says that the words are all of the note, and so they are larger.
func (p paper) Big() bool { return p.Kind == note.Understood }

// papers is the page with the notes.
type papers struct {
	All, Understood, Marked, Written tab
	Books                            []tab
	Pinned, Notes                    []paper
	Before                           bool   // this is not the first page
	Older                            string // the address of the next page
	Quick                            bool   // the page has the field for a quick note
	Text                             string // in that field, after a problem
	Summary                          string // the address that makes a summary of the sentences here, or empty
	Today                            string
}

// Editor is the field for a quick note.
func (d papers) Editor() ui.Editor {
	return ui.Editor{Name: "text", Text: d.Text, Profile: "note", Max: note.MaxText}
}

// tags are the tags in HTML from doc.
var tags = regexp.MustCompile(`<[^>]*>`)

// plain returns the words of a short HTML text.
func plain(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(s, ""))), " ")
}

// spots returns the places of things in the books. A site without books has none.
func (a *Web) spots(r *http.Request, things []ref.Ref) (map[ref.Ref]Spot, error) {
	if a.opt.Books == nil || len(things) == 0 {
		return nil, nil
	}
	return a.opt.Books(r, things)
}

func paperOf(n note.Note, spots map[ref.Ref]Spot) paper {
	p := paper{Note: n, Words: n.Start, Named: !n.Kind.Placed()}
	if n.Place != nil {
		if s, ok := spots[n.Place.Ref]; ok {
			p.Spot = &s
		}
		if p.Quote = n.Place.HTML; p.Quote == p.Words {
			p.Words = "" // the note is only the words of the book
		}
	}
	if p.Named && n.Day().IsZero() && strings.HasPrefix(plain(p.Words), n.Title) {
		p.Named = false
	}
	return p
}

// kinds are the lists of one kind, by their name in the address. A page of a day is a note that the person wrote too.
var kinds = map[string][]note.Kind{
	"understood": {note.Understood},
	"marked":     {note.Margin},
	"written":    {note.Page, note.Log},
}

// papers reads one of the lists of the viewer: all notes, the ones of a kind, or the ones on a book.
func (a *Web) papers(r *http.Request) (d papers, err error) {
	q := r.URL.Query()
	kind, book := q.Get("kind"), q.Get("book")
	if r.Method != http.MethodGet {
		kind, book = "", "" // the form for a quick note stands on the list of all notes
	}
	f, ok := note.Filter{Kinds: kinds[kind]}, kind == "" || kinds[kind] != nil
	if !ok || kind != "" && book != "" {
		return d, errs.New(errs.NotFound, "this page does not exist")
	}
	before, err := number(q.Get("before"))
	if err != nil {
		return d, err
	}
	counts, err := a.s.Counts(r.Context(), viewer(r))
	if err != nil {
		return d, err
	}
	things := make([]ref.Ref, 0, len(counts))
	for _, c := range counts {
		if !c.About.IsZero() {
			things = append(things, c.About)
		}
	}
	spots, err := a.spots(r, things)
	if err != nil {
		return d, err
	}
	d.count(counts, spots, kind, book)
	if book != "" {
		if !slices.ContainsFunc(d.Books, func(t tab) bool { return t.Here }) {
			return d, errs.New(errs.NotFound, "this page does not exist")
		}
		f.About = []ref.Ref{}
		for x, s := range spots {
			if s.Book.String() == book {
				f.About = append(f.About, x)
			}
		}
	}

	l, err := a.s.Find(r.Context(), viewer(r), f, before)
	if err != nil {
		return d, err
	}
	var pinned []note.Note
	d.Before, d.Quick = before != 0, book == "" && before == 0 && (kind == "" || kind == "written")
	if !d.Before && d.All.Here {
		if pinned, err = a.s.Pinned(r.Context(), viewer(r)); err != nil {
			return d, err
		}
		l.Notes = slices.DeleteFunc(l.Notes, func(n note.Note) bool {
			return slices.ContainsFunc(pinned, func(p note.Note) bool { return p.ID == n.ID })
		})
	}
	all := make([]*note.Note, 0, len(pinned)+len(l.Notes))
	for i := range pinned {
		all = append(all, &pinned[i])
	}
	for i := range l.Notes {
		all = append(all, &l.Notes[i])
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return d, err
	}
	for i, n := range all {
		if i < len(pinned) {
			d.Pinned = append(d.Pinned, paperOf(*n, spots))
		} else {
			d.Notes = append(d.Notes, paperOf(*n, spots))
		}
	}
	if l.Next != 0 {
		next := url.Values{"before": {l.Next.String()}}
		if kind != "" {
			next.Set("kind", kind)
		}
		if book != "" {
			next.Set("book", book)
		}
		d.Older = "/notes?" + next.Encode()
	}
	if d.Understood.Notes > 0 && !d.Before {
		d.Summary = "/notes/summary"
		if book != "" {
			d.Summary += "?" + url.Values{"book": {book}}.Encode()
		}
	}
	d.Today = time.Now().UTC().Format(time.DateOnly)
	return d, nil
}

// count makes the tabs: the kinds, and the books with the most notes first.
func (d *papers) count(counts []note.Count, spots map[ref.Ref]Spot, kind, book string) {
	d.All = tab{URL: "/notes", Here: kind == "" && book == ""}
	d.Understood = tab{URL: "/notes?kind=understood", Here: kind == "understood"}
	d.Marked = tab{URL: "/notes?kind=marked", Here: kind == "marked"}
	d.Written = tab{URL: "/notes?kind=written", Here: kind == "written"}
	books, plain := map[ref.Ref]*tab{}, map[*tab]string{}
	for _, c := range counts {
		d.All.Notes += c.Notes
		switch c.Kind {
		case note.Understood:
			d.Understood.Notes += c.Notes
		case note.Margin:
			d.Marked.Notes += c.Notes
		default:
			d.Written.Notes += c.Notes
		}
		s, ok := spots[c.About]
		if !ok {
			continue
		}
		t := books[s.Book]
		if t == nil {
			t = &tab{URL: "/notes?" + url.Values{"book": {s.Book.String()}}.Encode(), Title: s.Title, Here: s.Book.String() == book}
			books[s.Book], plain[t] = t, s.Plain
		}
		t.Notes += c.Notes
	}
	for _, t := range books {
		d.Books = append(d.Books, *t)
	}
	slices.SortFunc(d.Books, func(x, y tab) int {
		return cmp.Or(cmp.Compare(y.Notes, x.Notes), cmp.Compare(x.URL, y.URL))
	})
}

func (a *Web) list(w http.ResponseWriter, r *http.Request) error {
	d, err := a.papers(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "notes", d)
}

// maxFirst is the largest number of characters in a first line that becomes the title of a quick note.
const maxFirst = 80

// quick makes a title from the first line of a quick note, when it is short and has only words. All other notes get their title from the service, and keep the line in the text.
func quick(text string) (title, rest string) {
	text = strings.TrimSpace(text)
	first, rest, _ := strings.Cut(text, "\n")
	first = strings.TrimSpace(first)
	if utf8.RuneCountInString(first) > maxFirst || strings.ContainsAny(first, "$`*[]#@\\<>|~_:") || strings.HasPrefix(first, "-") {
		return "", text
	}
	return first, strings.TrimSpace(rest)
}
