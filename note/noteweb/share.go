package noteweb

import (
	"html/template"
	"net/http"
	"strconv"
	"time"

	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
)

// times are the days that a link can work. Zero has no end.
var times = []int{0, 7, 30}

type sharing struct {
	note.Note
	New   string // the address of a link that was made now. No other page has it
	Links []note.Link
	Times []int
	Days  int

	Comments, Shelves template.HTML
}

func (a *Web) sharing(r *http.Request) (d sharing, err error) {
	d.Times = times
	if d.Note, err = a.get(r); err != nil {
		return d, err
	}
	if d.Links, err = a.s.Links(r.Context(), viewer(r), d.ID); err != nil {
		return d, err
	}
	if a.opt.Shelves != nil && !d.Closed && d.Deleted.IsZero() {
		if d.Shelves, err = a.opt.Shelves(r, ref.Of(ref.Note, d.ID)); err != nil {
			return d, err
		}
	}
	if a.opt.Comments != nil && len(d.Links) > 0 {
		d.Comments, err = a.opt.Comments(r, ref.Of(ref.Note, d.ID), "")
	}
	return d, err
}

func (a *Web) sharePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.sharing(r)
	if err != nil {
		return err
	}
	if !d.Deleted.IsZero() {
		return to(w, r, address(d.ID))
	}
	return a.web.Show(w, r, "share", d)
}

func (a *Web) share(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	days, _ := strconv.Atoi(f.Get("days")) // a strange number is no end, and the page says so
	var ends time.Time
	if days = min(days, 365); days > 0 {
		ends = time.Now().AddDate(0, 0, days)
	}
	l, wrong := a.s.Share(r.Context(), viewer(r), x, ends)
	d, err := a.sharing(r)
	if err != nil {
		return err
	}
	if d.Days = days; wrong != nil {
		return a.web.Fail(w, r, "share", d, wrong)
	}
	// This answer is not a redirect, because the secret must not be in an address of the history or in the database.
	d.New = httpx.Site(r, a.opt.URL) + "/n/" + l.Secret
	return a.web.Show(w, r, "share", d)
}

func (a *Web) unshare(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := a.s.Unshare(r.Context(), viewer(r), x, r.PathValue("link")); err != nil {
		return err
	}
	return to(w, r, address(x)+"/share")
}

type sharedData struct {
	note.Shared
	Report   string // the address of the form for a report
	Comments template.HTML
}

func (a *Web) shared(w http.ResponseWriter, r *http.Request) error {
	// Only the people who get the link know this page, so a search engine must not.
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	secret := r.PathValue("secret")
	n, err := a.s.Read(r.Context(), viewer(r), a.view(r), secret)
	if err != nil {
		return err
	}
	d := sharedData{Shared: n}
	if a.opt.Report && viewer(r).SignedIn() && viewer(r).User != n.Author.ID {
		d.Report = "/report?object=" + string(note.SharedKind) + ":" + secret + "&back=/n/" + secret
	}
	if a.opt.Comments != nil {
		if d.Comments, err = a.opt.Comments(r, ref.Of(ref.Note, n.ID), secret); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "shared", d)
}

// Inspect returns a shared note for the page of a report. The caller must check that the viewer is a moderator with a report about it.
func (a *Web) Inspect(r *http.Request, object ref.Ref) (template.HTML, error) {
	html, err := a.s.Inspect(r.Context(), viewer(r), a.view(r), object)
	if err != nil {
		return "", err
	}
	return a.web.Part(r, "inspect", html)
}
