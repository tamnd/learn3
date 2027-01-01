package discussweb

import (
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
)

// key returns the parameter with the secret of a shared note, or nothing. All addresses for a text under the note have it.
func key(r *http.Request) url.Values {
	q := url.Values{}
	if secret := discuss.Key(r.Context()); secret != "" {
		q.Set("key", secret)
	}
	return q
}

// keyed gives the secret in an address to the service.
func keyed(page func(w http.ResponseWriter, r *http.Request) error) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if secret := r.URL.Query().Get("key"); secret != "" {
			r = r.WithContext(discuss.WithKey(r.Context(), secret))
		}
		return page(w, r)
	}
}

// owns says that the viewer is the author of the thing that the comments are under.
func owns(v access.Viewer, t discuss.Thread) bool {
	return t.Kind == discuss.Under && v.SignedIn() && t.Owner == v.User
}

// room is a page with comments, or a part of the page of a thing.
type room struct {
	talk
	Owner bool   // the viewer can close the comments, and open them again
	Close string // the address for that
	All   string // the address of the page, when a part does not show all comments
}

// Shows returns nothing, because a room has no link of its own. People share the section or the note that it is about.
func (room) Shows() ref.Ref { return ref.Ref{} }

// spot reads the place of a room from the address.
func spot(r *http.Request) (s discuss.Spot, err error) {
	q := r.URL.Query()
	if s.About, err = thing(q.Get("about")); err != nil {
		return s, err
	}
	if n := q.Get("n"); n != "" {
		if s.N, err = strconv.Atoi(n); err != nil {
			return s, errPage
		}
	}
	if s.About.IsZero() || s.N < 0 {
		return s, errPage
	}
	return s, nil
}

func (a *Web) inRoom(r *http.Request, s discuss.Spot, n int) (d room, err error) {
	t, err := a.s.Room(r.Context(), viewer(r), s, n)
	if err != nil {
		return d, err
	}
	if d.talk, err = a.texts(r, t, 0); err != nil {
		return d, err
	}
	d.Owner = owns(viewer(r), t.Thread)
	q := key(r)
	q.Set("about", t.Thread.About.String())
	d.Close = add("/talk/close", q)
	return d, nil
}

func (a *Web) room(w http.ResponseWriter, r *http.Request) error {
	s, err := spot(r)
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	d, err := a.inRoom(r, s, n)
	if err != nil {
		return err
	}
	if d.Question.Private {
		// Only the people who get the link know this page, so a search engine must not.
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	return a.web.Show(w, r, "room", d)
}

func (a *Web) sayIn(w http.ResponseWriter, r *http.Request) error {
	s, err := spot(r)
	if err != nil {
		return err
	}
	return a.publish(w, r, func(n discuss.Say) (discuss.Comment, error) {
		return a.s.SayIn(r.Context(), viewer(r), s, n)
	}, func() (discuss.Thread, error) {
		t, err := a.s.Room(r.Context(), viewer(r), s, 1)
		return t.Thread, err
	})
}

// close closes the comments under a text of the viewer, or opens them again.
func (a *Web) close(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	s, err := spot(r)
	if err != nil {
		return err
	}
	closed, q := f.Get("closed") != "", key(r)
	if err := a.s.Close(r.Context(), viewer(r), s, closed); err != nil {
		return err
	}
	q.Set("done", "open")
	if closed {
		q.Set("done", "close")
	}
	return to(w, r, add(s.URL(), q))
}

// Comments returns the comments under a thing and the form for a new one, as HTML for the page of the thing. The secret is the one of a shared note, and it is empty for all other things. The part is empty when the viewer cannot see the thing, or when the thing takes no comments.
func (a *Web) Comments(r *http.Request, about ref.Ref, secret string) (template.HTML, error) {
	if secret != "" {
		r = r.WithContext(discuss.WithKey(r.Context(), secret))
	}
	d, err := a.inRoom(r, discuss.Spot{About: about}, 1)
	if errs.KindOf(err) == errs.NotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if d.Pages > 1 {
		d.All, d.Next = d.Next, ""
	}
	return a.web.Form(r, "under", d)
}

// Prompts returns the link to the talk for each prompt of a page of a book, from its number. The link has the number of texts that are there.
func (a *Web) Prompts(r *http.Request, page ref.Ref) (func(n int) (template.HTML, error), error) {
	names, err := a.names(r.Context(), page)
	if err != nil {
		return nil, err
	}
	counts, err := a.s.Counts(r.Context(), names)
	if err != nil {
		return nil, err
	}
	return func(n int) (template.HTML, error) {
		return a.web.Part(r, "prompt", struct {
			URL, Lang string
			N         int
		}{discuss.Spot{About: page, N: n}.URL(), a.u.Lang(r), counts[n]})
	}, nil
}
