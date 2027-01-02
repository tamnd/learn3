package full

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/rhythm"
	"github.com/tamnd/learn3/want"
)

// This file has the first day of a person: what they want to learn, where they begin, and on how many days in a week. After it, the page of the day has their first step.

// firstBooks is the books that a person can start with.
type firstBooks struct {
	Books  []libraryweb.Book
	School []libraryweb.Group
	Friend bool // the site can make a group of two
}

// startData is what the page of one book shows to a person who begins it.
type startData struct {
	libraryweb.Start
	Goals []int // to choose from, or nil when the site does not count days
	Goal  int
	Can   []string // the chapters with a tick
}

// Ticked says whether a chapter has a tick.
func (d startData) Ticked(c libraryweb.Chapter) bool {
	return c.Known || slices.Contains(d.Can, c.Number)
}

// Ask says whether the page can ask what the person knows.
func (d startData) Ask() bool {
	return slices.ContainsFunc(d.Chapters, func(c libraryweb.Chapter) bool { return len(c.All) > 0 })
}

func (t today) choose(w http.ResponseWriter, r *http.Request) error {
	reader, err := t.books.Reader(r)
	if err != nil {
		return err
	}
	d, err := t.first(reader)
	if err != nil {
		return err
	}
	return t.web.Show(w, r, "start", d)
}

func startWith(reader libraryweb.Reader) (d firstBooks, err error) {
	d.Books, d.School, err = reader.First()
	return d, err
}

// first returns the books to start with, for a person with an account.
func (t today) first(reader libraryweb.Reader) (firstBooks, error) {
	d, err := startWith(reader)
	d.Friend = t.groups != nil
	return d, err
}

func (t today) startOf(r *http.Request) (d startData, err error) {
	reader, err := t.books.Reader(r)
	if err != nil {
		return d, err
	}
	if d.Start, err = reader.Start(r.PathValue("subject"), r.PathValue("path")); err != nil || t.days == nil {
		return d, err
	}
	s, err := t.days.Get(r.Context(), access.From(r.Context()))
	d.Goal = s.Goal
	for n := rhythm.LeastGoal; n <= rhythm.MostGoal; n++ {
		d.Goals = append(d.Goals, n)
	}
	return d, err
}

func (t today) where(w http.ResponseWriter, r *http.Request) error {
	d, err := t.startOf(r)
	if err != nil {
		return err
	}
	return t.web.Show(w, r, "begin", d)
}

// start puts a book on the list of a person, with what they know of it already and how often they want to work.
func (t today) start(w http.ResponseWriter, r *http.Request) error {
	d, err := t.startOf(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d.Can = f["can"]
	ctx, v := r.Context(), access.From(r.Context())
	if t.days != nil && f.Has("days") {
		n, err := strconv.Atoi(f.Get("days"))
		if err != nil {
			n = 0 // the service says what is possible
		}
		if n != d.Goal {
			d.Goal = n
			if _, err := t.days.SetGoal(ctx, v, n); err != nil {
				return t.web.Fail(w, r, "begin", d, err)
			}
		}
	}
	if t.known != nil {
		var can []ref.Ref
		for _, c := range d.Chapters {
			if !c.Known && slices.Contains(d.Can, c.Number) {
				can = append(can, c.All...)
			}
		}
		if err := t.known.SayAll(ctx, v, can, progress.Can); err != nil {
			return t.web.Fail(w, r, "begin", d, err)
		}
	}
	reader, err := t.books.Reader(r) // with what the person said just now
	if err != nil {
		return err
	}
	if t.wanted == nil {
		http.Redirect(w, r, d.Book.URL, http.StatusSeeOther)
		return nil
	}
	if _, err := t.wanted.Add(ctx, v, want.Draft{Object: d.Book.Ref}); err != nil && errs.KindOf(err) != errs.Conflict {
		return t.web.Fail(w, r, "begin", d, err)
	}
	next := "/today"
	if len(reader.Books()) > 0 { // the page of the day goes on with the other book
		if steps, err := reader.Steps([]ref.Ref{d.Book.Ref}); err == nil && len(steps) > 0 {
			next = steps[0].URL
		}
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
	return nil
}
