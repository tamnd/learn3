package full

import (
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// home is the first page. A member goes to the page of the day, or to the timeline on a site without books. A site that is only a blog shows its articles to everybody. Every other person sees what the site is, and the books, which need no account.
type home struct {
	web      *ui.Web
	accounts *account.Service
	start    string          // the first page of a member
	books    *libraryweb.Web // nil on a site without books
	notes    bool            // a person can write what they understood
	talks    bool            // a person can ask and answer
}

// homeData is what the first page shows to a person without an account.
type homeData struct {
	firstBooks
	Library, Notes, Talks bool
	Open                  bool             // a person can make an account
	First                 *libraryweb.Step // a section to begin with
}

func (home) Name() string { return "home" }

func (h home) Routes(m *httpx.Mux) { m.Page("GET /{$}", h.page) }

func (h home) page(w http.ResponseWriter, r *http.Request) error {
	if h.start == "/articles" || access.From(r.Context()).SignedIn() {
		http.Redirect(w, r, h.start, http.StatusSeeOther)
		return nil
	}
	d := homeData{Library: h.books != nil, Notes: h.notes, Talks: h.talks, Open: h.accounts.Mode() != account.Closed}
	if h.books == nil {
		return h.web.Show(w, r, "home", d)
	}
	reader, err := h.books.Reader(r)
	if err != nil {
		return err
	}
	if d.firstBooks, err = startWith(reader); err != nil {
		return err
	}
	if len(d.Books) > 0 {
		steps, err := reader.Steps([]ref.Ref{d.Books[0].Ref})
		if err != nil {
			return err
		}
		if len(steps) > 0 {
			d.First = &steps[0]
		}
	}
	return h.web.Show(w, r, "home", d)
}
