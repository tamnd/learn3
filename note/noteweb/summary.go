package noteweb

import (
	"cmp"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
)

// sentence is what the viewer understood of one section, on the page that makes a summary.
type sentence struct {
	note.Note
	Spot Spot
	Take bool
}

// chapter is the sentences of one book, in the order of the book. The ones whose section is gone have no title.
type chapter struct {
	Title     template.HTML
	Plain     string
	Sentences []sentence
}

// month is a tab with the sentences of one month.
type month struct {
	URL   string
	First time.Time
	Notes int
	Here  bool
}

// summary is the page that makes one text from many sentences.
type summary struct {
	Books    []tab
	Months   []month
	Chapters []chapter
	Book     string    // the chosen book, or empty
	In       string    // its title without HTML
	Month    time.Time // the chosen month, or zero
	Title    string    // what the person wrote as the title, after a problem
	Article  bool      // the site has articles
	Notes    int
}

// Key is the chosen month for the form, or empty.
func (d summary) Key() string {
	if d.Month.IsZero() {
		return ""
	}
	return d.Month.Format(monthForm)
}

const monthForm = "2006-01"

// summaryOf reads the sentences of a book or of a month. Without a choice, it is the book of the newest sentence.
func (a *Web) summaryOf(r *http.Request, book, in string) (d summary, err error) {
	d.Article = a.opt.Article != ""
	list, err := a.s.Sentences(r.Context(), viewer(r))
	if err != nil {
		return d, err
	}
	things := make([]ref.Ref, len(list))
	for i, n := range list {
		things[i] = n.Place.Ref
	}
	spots, err := a.spots(r, things)
	if err != nil {
		return d, err
	}
	zone := viewer(r).Location()
	of := func(n note.Note) string { return n.At.In(zone).Format(monthForm) }
	if in == "" && book == "" && len(list) > 0 {
		if s, ok := spots[list[0].Place.Ref]; ok {
			book = s.Book.String()
		} else {
			in = of(list[0])
		}
	}
	if in != "" {
		if d.Month, err = time.Parse(monthForm, in); err != nil || book != "" {
			return d, errs.New(errs.NotFound, "this page does not exist")
		}
	}

	var all []sentence
	for _, n := range list {
		s, ok := spots[n.Place.Ref]
		here := in != "" && of(n) == in || ok && s.Book.String() == book
		if here {
			all = append(all, sentence{n, s, true})
		}
		if i := slices.IndexFunc(d.Months, func(m month) bool { return m.First.Format(monthForm) == of(n) }); i >= 0 {
			d.Months[i].Notes++
		} else {
			first, _ := time.Parse(monthForm, of(n))
			d.Months = append(d.Months, month{"/notes/summary?" + url.Values{"month": {of(n)}}.Encode(), first, 1, of(n) == in})
		}
		if !ok {
			continue
		}
		at := "/notes/summary?" + url.Values{"book": {s.Book.String()}}.Encode()
		if i := slices.IndexFunc(d.Books, func(t tab) bool { return t.URL == at }); i >= 0 {
			d.Books[i].Notes++
			continue
		}
		d.Books = append(d.Books, tab{at, s.Title, 1, s.Book.String() == book})
		if s.Book.String() == book {
			d.Book, d.In = book, s.Plain
		}
	}
	if d.Notes = len(all); d.Notes == 0 && (book != "" || in != "") {
		return d, errs.New(errs.NotFound, "this page does not exist")
	}
	texts := make([]*note.Note, len(all))
	for i := range all {
		texts[i] = &all[i].Note
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), texts...); err != nil {
		return d, err
	}
	slices.SortStableFunc(all, func(x, y sentence) int {
		return cmp.Or(cmp.Compare(x.Spot.Book.Subject(), y.Spot.Book.Subject()), cmp.Compare(x.Spot.At, y.Spot.At))
	})
	for i, s := range all {
		if i == 0 || s.Spot.Book != all[i-1].Spot.Book {
			d.Chapters = append(d.Chapters, chapter{Title: s.Spot.Title, Plain: s.Spot.Plain})
		}
		c := &d.Chapters[len(d.Chapters)-1]
		c.Sentences = append(c.Sentences, s)
	}
	return d, nil
}

func (a *Web) summaryPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.summaryOf(r, r.URL.Query().Get("book"), r.URL.Query().Get("month"))
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "summary", d)
}

// signs are the characters that doc reads as more than a letter.
var signs = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "$", `\$`, "#", `\#`, "`", "\\`", "~", `\~`, "@", `\@`, "<", `\<`)

// text returns the chosen sentences as the text of a note, with the title of the section over each one.
func (d summary) text() string {
	var b strings.Builder
	for _, c := range d.Chapters {
		head := c.Plain != "" && len(d.Chapters) > 1
		for _, s := range c.Sentences {
			if !s.Take {
				continue
			}
			if head {
				b.WriteString("## " + signs.Replace(c.Plain) + "\n\n")
				head = false
			}
			if t := strings.TrimSpace(s.Spot.Number + " " + s.Spot.Section); t != "" {
				b.WriteString("**" + signs.Replace(t) + "**\n\n")
			}
			b.WriteString(strings.TrimSpace(s.Text) + "\n\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// summary makes a note from the chosen sentences. An article begins with that note.
func (a *Web) summary(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.summaryOf(r, f.Get("book"), f.Get("month"))
	if err != nil {
		return err
	}
	d.Title = f.Get("title")
	for _, c := range d.Chapters {
		for i := range c.Sentences {
			c.Sentences[i].Take = slices.Contains(f["take"], c.Sentences[i].ID.String())
		}
	}
	text := d.text()
	if text == "" {
		return a.web.Fail(w, r, "summary", d, errs.Field("take", "choose at least one sentence"))
	}
	n, err := a.s.Create(r.Context(), viewer(r), note.Draft{Title: d.Title, Text: text})
	if err != nil {
		return a.web.Fail(w, r, "summary", d, err)
	}
	if f.Get("to") == "article" && d.Article {
		return to(w, r, a.opt.Article+"?"+url.Values{"from": {n.ID.String()}}.Encode())
	}
	return to(w, r, address(n.ID))
}
