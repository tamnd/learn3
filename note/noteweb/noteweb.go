// Package noteweb has the pages of notes: the list, a note with its links back, the editor that saves by itself, the old versions and the bin.
package noteweb

import (
	"context"
	"embed"
	"encoding/json/v2"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Web is the feature with the pages.
type Web struct {
	s   *note.Service
	opt Options
	u   *ui.UI
	web *ui.Web
}

// Options are the parts that a host can give. All can be empty.
type Options struct {
	// URL is the address of the site for the links that people copy.
	URL string

	// Post and Article are the addresses of the forms for a new post and a new article, as "/posts/new". Then a note has buttons that begin one with its text: the form gets the id of the note in "from".
	Post, Article string

	// Share returns the address where a person shares what they understood in a section. Without it, the button leads to the form for a post.
	Share func(section ref.Ref) string

	// Opened says which exercises the viewer finished. A hidden text with the solution of such an exercise is open.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)

	// Comments returns the comments under a note and the form for a new one, as HTML. The secret is the one of the link that a reader has, and the author needs none. Without it, a shared note has no comments.
	Comments func(r *http.Request, note ref.Ref, secret string) (template.HTML, error)

	// Shelves returns the places where other people can read a note without a link, as HTML for the page that shares it. Without it, there are only links.
	Shelves func(r *http.Request, note ref.Ref) (template.HTML, error)

	// Error is the address of the form to report an error in a book, as "/questions/errors/new". A person who selects words of a book then sees a link to it, with the page in "about", and "block", "quote" and "lang". Without it, there is no link.
	Error string

	// Ask is the address of the form for a question, as "/questions/new". A person who selects words of a book then sees a link to it, with the page in "about", and "block" and "quote". Without it, there is no link.
	Ask string

	// Card is the address that makes a card from the "source" of a form, as "/review/cards". A person who selects words of a definition or a theorem then sees a button for it. Without it, there is no button.
	Card string

	// Books returns the places of things in the books. Then the notes have the cover of their book and tabs for the books. A thing that is in no book is absent.
	Books func(r *http.Request, things []ref.Ref) (map[ref.Ref]Spot, error)

	// Report shows the button that reports a note to the moderators.
	Report bool
}

// New reads the files of the pages.
func New(s *note.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("note", files, ui.Link{URL: "/notes", Key: "g n", Word: "notes", Icon: "notes", Order: 20, Member: true, Writes: true, Also: []string{"/log"}},
		ui.Link{URL: "/notes/new", Key: "n", Word: "note", Icon: "notes", Order: 81, New: true})
	if err != nil {
		return nil, err
	}
	return &Web{s, opt, u, web}, nil
}

// Name returns "note.web".
func (a *Web) Name() string { return "note.web" }

// maxBody has place for a note of the largest size: a form sends some characters as nine.
const maxBody = 9*note.MaxText + 1<<16

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member, large := httpx.Member(), httpx.MaxBody(maxBody)
	m.Page("GET /notes", a.list, member)
	m.Page("GET /notes/new", a.newPage, member)
	m.Page("GET /notes/summary", a.summaryPage, member)
	m.Page("POST /notes/summary", a.summary, large)
	m.Page("POST /notes", a.create, large)
	m.Page("POST /notes/preview", a.preview, large)
	m.Page("POST /notes/margin", a.scribble)
	m.Page("POST /notes/understood", a.understand)
	m.Page("GET /log/{day}", a.day, member)
	m.Page("GET /notes/bin", a.bin, member)
	m.Page("GET /notes/bin/empty", a.emptyPage, member)
	m.Page("POST /notes/bin/empty", a.empty)
	m.Page("GET /notes/files", a.filesPage, member)
	m.Page("POST /notes/files", a.bring, httpx.MaxBody(note.MaxUpload+1<<20))
	m.Page("GET /notes/files/notes.zip", a.zip, member)
	m.Page("GET /notes/{id}", a.note, member)
	m.Page("POST /notes/{id}", a.save, large)
	m.Page("GET /notes/{id}/edit", a.editPage, member)
	m.Page("POST /notes/{id}/pin", a.pin)
	m.Page("POST /notes/{id}/delete", a.delete)
	m.Page("POST /notes/{id}/restore", a.restore)
	m.Page("GET /notes/{id}/versions", a.versions, member)
	m.Page("GET /notes/{id}/versions/{n}", a.version, member)
	m.Page("POST /notes/{id}/versions/{n}", a.goBack)
	m.Page("GET /notes/{id}/share", a.sharePage, member)
	m.Page("POST /notes/{id}/share", a.share)
	m.Page("POST /notes/{id}/share/{link}/delete", a.unshare)
	m.Page("GET /n/{secret}", a.shared)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

func (a *Web) view(r *http.Request) doc.View {
	return doc.View{Word: a.u.Word(r), Opened: a.opt.Opened}
}

// number reads an id from an address. A broken one is a page that does not exist.
func number(s string) (id.ID, error) {
	if s == "" {
		return 0, nil
	}
	x, err := id.Parse(s)
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

func address(x id.ID) string { return "/notes/" + x.String() }

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// rows is a list of notes.
type rows struct {
	Notes []note.Note
	Next  string
}

func (a *Web) rows(r *http.Request) (d rows, before id.ID, err error) {
	before, err = number(r.URL.Query().Get("before"))
	return d, before, err
}

func (d *rows) add(l note.List) {
	d.Notes = l.Notes
	if l.Next != 0 {
		d.Next = l.Next.String()
	}
}

func (a *Web) bin(w http.ResponseWriter, r *http.Request) error {
	d, before, err := a.rows(r)
	if err != nil {
		return err
	}
	l, err := a.s.Bin(r.Context(), viewer(r), before)
	if err != nil {
		return err
	}
	d.add(l)
	return a.web.Show(w, r, "bin", d)
}

func (a *Web) emptyPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "empty", nil)
}

func (a *Web) empty(w http.ResponseWriter, r *http.Request) error {
	if err := a.s.Empty(r.Context(), viewer(r)); err != nil {
		return err
	}
	return to(w, r, "/notes/bin")
}

// one is a note with the notes that lead to it.
type one struct {
	note.Note
	Back    []note.Note
	More    string // the address of the rest of them
	Earlier bool   // this page has only the rest of them
	Last    string // the day before a page of a day, and the day after it
	Next    string
	Spot    *Spot // where the thing of the note is, or nil
	Readers note.Readers
	Opt     Options
}

// Ask is the address of the form for a question about a mark, with its words, or empty.
func (n one) Ask() string {
	if n.Opt.Ask == "" || n.Kind != note.Margin || n.Place.URL == "" {
		return ""
	}
	return n.Opt.Ask + "?" + url.Values{"about": {n.Place.Ref.String()}, "quote": {n.Place.Quote}}.Encode()
}

// Post is the address of the form for a post with the text of the note. The post is about the same thing.
func (n one) Post() string {
	q := url.Values{"from": {n.ID.String()}}
	if p := n.Place; p != nil && p.URL != "" {
		q.Set("about", p.Ref.String())
	}
	return n.Opt.Post + "?" + q.Encode()
}

func (a *Web) get(r *http.Request) (note.Note, error) {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return note.Note{}, err
	}
	return a.s.Get(r.Context(), viewer(r), x)
}

func (a *Web) note(w http.ResponseWriter, r *http.Request) error {
	n, err := a.get(r)
	if err != nil {
		return err
	}
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return err
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), &n); err != nil {
		return err
	}
	back, err := a.s.Back(r.Context(), viewer(r), n.ID, before)
	if err != nil {
		return err
	}
	if n.Kind.Placed() && n.Place.Title != "" {
		n.Title = n.Place.Title // it has the number of the current edition
	}
	d := one{Opt: a.opt, Note: n, Back: back.Notes, Earlier: before != 0}
	if back.Next != 0 {
		d.More = back.Next.String()
	}
	if d.Readers, err = a.s.Readers(r.Context(), viewer(r), n.ID); err != nil {
		return err
	}
	if n.Place != nil {
		spots, err := a.spots(r, []ref.Ref{n.Place.Ref})
		if err != nil {
			return err
		}
		if s, ok := spots[n.Place.Ref]; ok {
			d.Spot = &s
		}
	}
	if day := n.Day(); !day.IsZero() {
		d.Last, d.Next = day.AddDate(0, 0, -1).Format(time.DateOnly), day.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	return a.web.Show(w, r, "note", d)
}

// writing is the form for a note.
type writing struct {
	ID      id.ID // zero for a new note
	Title   string
	Text    string
	Version int
	Day     time.Time   // the title is this day, and nobody can change it
	Place   *note.Place // what the note is about
	Other   *note.Note  // the text from another device, which has changes in the same place
}

// To is the address that takes the form.
func (d writing) To() string {
	if d.ID == 0 {
		return "/notes"
	}
	return address(d.ID)
}

func (a *Web) newPage(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	d := writing{Title: q.Get("title"), Text: q.Get("text")}
	if err := a.about(r, &d, q.Get("ref")); err != nil {
		return err
	}
	return a.web.Show(w, r, "write", d)
}

// day opens the page of a day. A day that has none gets the empty form, so a look at a day makes no note.
func (a *Web) day(w http.ResponseWriter, r *http.Request) error {
	day, err := time.Parse(time.DateOnly, r.PathValue("day"))
	if err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	title := day.Format(time.DateOnly)
	n, err := a.s.Named(r.Context(), viewer(r), title)
	if errs.KindOf(err) == errs.NotFound {
		return a.web.Show(w, r, "write", writing{Title: title, Day: day})
	}
	if err != nil {
		return err
	}
	return to(w, r, address(n.ID))
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	n, err := a.get(r)
	if err != nil {
		return err
	}
	if !n.Deleted.IsZero() {
		return to(w, r, address(n.ID))
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), &n); err != nil {
		return err
	}
	return a.web.Show(w, r, "write", writing{ID: n.ID, Title: n.Title, Text: n.Text, Version: n.Version, Day: n.Day(), Place: n.Place})
}

// read returns the form that a person sends.
func read(r *http.Request) (d writing, err error) {
	f, err := httpx.Form(r)
	if err != nil {
		return d, err
	}
	d.Title = f.Get("title")
	d.Text = strings.ReplaceAll(f.Get("text"), "\r\n", "\n") // a browser sends each new line as two characters
	d.Version, _ = strconv.Atoi(f.Get("version"))            // zero is no version, and the service says so
	return d, nil
}

func (a *Web) create(w http.ResponseWriter, r *http.Request) error {
	d, err := read(r)
	if err != nil {
		return err
	}
	if r.PostForm.Has("quick") {
		return a.jot(w, r, d.Text)
	}
	if err := a.about(r, &d, r.PostForm.Get("ref")); err != nil {
		return err
	}
	n, err := a.s.Create(r.Context(), viewer(r), note.Draft{Title: d.Title, Text: d.Text, Place: d.Place})
	return a.answer(w, r, d, n, err)
}

// jot makes a quick note, and the person stays on the list.
func (a *Web) jot(w http.ResponseWriter, r *http.Request, text string) error {
	title, rest := quick(text)
	n, err := a.s.Create(r.Context(), viewer(r), note.Draft{Title: title, Text: rest})
	if r.Header.Get("X-Part") != "" {
		return a.tell(w, r, n, err)
	}
	if err == nil {
		return to(w, r, "/notes")
	}
	d, other := a.papers(r)
	if other != nil {
		return other
	}
	d.Text = text
	return a.web.Fail(w, r, "notes", d, err)
}

func (a *Web) save(w http.ResponseWriter, r *http.Request) error {
	d, err := read(r)
	if err != nil {
		return err
	}
	if d.ID, err = number(r.PathValue("id")); err != nil {
		return err
	}
	n, err := a.s.Save(r.Context(), viewer(r), d.ID, note.Save{Version: d.Version, Title: &d.Title, Text: &d.Text})
	return a.answer(w, r, d, n, err)
}

// saved is the answer to the script of the editor.
type saved struct {
	ID      string `json:"id,omitzero"`
	Version int    `json:"version,omitzero"`
	Text    string `json:"text,omitzero"`    // only when it has changes from another device
	Merged  bool   `json:"merged,omitzero"`  // Text has a value, which can be empty
	Problem string `json:"problem,omitzero"` // why the note is not saved
}

func (a *Web) answer(w http.ResponseWriter, r *http.Request, d writing, n note.Note, err error) error {
	if r.Header.Get("X-Part") != "" {
		return a.tell(w, r, n, err)
	}
	if err == nil {
		return to(w, r, address(n.ID))
	}
	if errs.KindOf(err) == errs.Conflict {
		other, err := a.s.Get(r.Context(), viewer(r), d.ID)
		if err != nil {
			return err
		}
		if !other.Deleted.IsZero() {
			return to(w, r, address(d.ID))
		}
		// The page shows the other text, so the next save is about that one.
		d.Other, d.Version = &other, other.Version
	}
	if d.ID != 0 {
		if n, err := a.s.Get(r.Context(), viewer(r), d.ID); err == nil {
			d.Day, d.Place = n.Day(), n.Place
		}
	}
	return a.web.Fail(w, r, "write", d, err)
}

func (a *Web) tell(w http.ResponseWriter, r *http.Request, n note.Note, err error) error {
	status, out := http.StatusOK, saved{}
	if err != nil {
		text, ok := a.web.Message(r, err)
		if !ok {
			return err
		}
		httpx.Wait(w, err)
		status, out.Problem = httpx.StatusOf(err), text
	} else {
		out.ID, out.Version, out.Merged = n.ID.String(), n.Version, n.Merged
		if n.Merged {
			out.Text = n.Text
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.MarshalWrite(w, out)
}

// preview returns the HTML of a part of a text for the script of the editor. A link shows which note or concept it goes to.
func (a *Web) preview(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	html, err := a.s.Preview(r.Context(), viewer(r), a.view(r), f.Get("text"))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err = w.Write([]byte(html))
	return err
}

func (a *Web) pin(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	n, err := a.get(r)
	if err != nil {
		return err
	}
	on := f.Get("pinned") == "true"
	if _, err := a.s.Save(r.Context(), viewer(r), n.ID, note.Save{Version: n.Version, Pinned: &on}); err != nil {
		return err
	}
	return to(w, r, address(n.ID))
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	n, err := a.get(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), n.ID); err != nil {
		return err
	}
	return to(w, r, address(n.ID)) // the page says that the note is in the bin, and has the way back
}

func (a *Web) restore(w http.ResponseWriter, r *http.Request) error {
	n, err := a.get(r)
	if err != nil {
		return err
	}
	if _, err := a.s.Restore(r.Context(), viewer(r), n.ID); err != nil {
		return err
	}
	return to(w, r, address(n.ID))
}

// old is a note with its old versions, or with one of them.
type old struct {
	note.Note
	Versions []note.Version
	One      note.Version
	HTML     string
}

func (a *Web) versions(w http.ResponseWriter, r *http.Request) error {
	n, err := a.get(r)
	if err != nil {
		return err
	}
	list, err := a.s.Versions(r.Context(), viewer(r), n.ID)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "versions", old{Note: n, Versions: list})
}

func (a *Web) old(r *http.Request) (d old, err error) {
	if d.Note, err = a.get(r); err != nil {
		return d, err
	}
	k, _ := strconv.Atoi(r.PathValue("n")) // zero is no version, and the service says so
	d.One, err = a.s.Version(r.Context(), viewer(r), d.ID, k)
	return d, err
}

func (a *Web) version(w http.ResponseWriter, r *http.Request) error {
	d, err := a.old(r)
	if err != nil {
		return err
	}
	if d.HTML, err = a.s.Preview(r.Context(), viewer(r), a.view(r), d.One.Text); err != nil {
		return err
	}
	return a.web.Show(w, r, "version", d)
}

// goBack saves the text of an old version as a new one, so the text of now is not lost.
func (a *Web) goBack(w http.ResponseWriter, r *http.Request) error {
	d, err := a.old(r)
	if err != nil {
		return err
	}
	if _, err := a.s.Save(r.Context(), viewer(r), d.ID, note.Save{Version: d.Version, Title: &d.One.Title, Text: &d.One.Text}); err != nil {
		return err
	}
	return to(w, r, address(d.ID))
}
