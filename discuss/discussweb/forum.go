package discussweb

import (
	"cmp"
	"html/template"
	"net/http"
	"net/url"
	"slices"

	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// ForumURL returns the page with the threads of a channel.
func ForumURL(channel id.ID) string { return "/forum/" + channel.String() }

// forum is the channel that a page belongs to. It is nil for a thread that is not in a channel.
type forum struct {
	discuss.Forum
	Above ref.Card
	Aside string
}

// URL returns the page with the threads.
func (f *forum) URL() string { return ForumURL(f.ID) }

// Joined says that the viewer is a member, and does not only look.
func (f *forum) Joined() bool { return f.Since != 0 }

// PartOf returns the page of the group, or the one with all questions.
func (f *forum) PartOf() string {
	if f == nil {
		return "/questions"
	}
	return f.Above.URL
}

// PartOf returns the page that the texts belong to.
func (d talk) PartOf() string { return d.In.PartOf() }

// PartOf returns the page that the new question belongs to.
func (d asking) PartOf() string { return d.In.PartOf() }

// PartOf returns the page that the text belongs to.
func (d write) PartOf() string { return d.Form.In.PartOf() }

// PartOf returns the page that the text belongs to.
func (d sure) PartOf() string { return d.In.PartOf() }

// PartOf returns the page that the text belongs to.
func (d history) PartOf() string { return d.In.PartOf() }

// PartOf returns the page of the group.
func (d threads) PartOf() string { return d.In.PartOf() }

// in returns what the pages show about a channel. It is nil without a channel, or when the site has no pages of channels.
func (a *Web) in(r *http.Request, channel id.ID) (*forum, error) {
	if channel == 0 || a.opt.Above == nil {
		return nil, nil
	}
	f, err := a.s.Forum(r.Context(), viewer(r), channel)
	if err != nil {
		return nil, err
	}
	d := &forum{Forum: f}
	if a.opt.Aside != nil {
		d.Aside = a.opt.Aside(f)
	}
	d.Above, err = a.opt.Above(r.Context(), viewer(r), f)
	return d, err
}

// threads is the page of a channel.
type threads struct {
	In      *forum
	Tab     string // all, open or yours
	Threads []discuss.Thread
	Before  bool // this is not the first page
	Next    string
}

// channel returns the page with one of the lists of a channel.
func (a *Web) channel(tab string) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		x, err := number(r.PathValue("channel"))
		if err != nil {
			return err
		}
		q := discuss.Query{Channel: x, Open: tab == "open"}
		if q.Before, err = number(r.URL.Query().Get("before")); err != nil {
			return err
		}
		if tab == "yours" {
			q.By = viewer(r).User
		}
		page, err := a.s.List(r.Context(), viewer(r), q)
		if err != nil {
			return err
		}
		d := threads{Tab: tab, Before: q.Before != 0}
		if d.In, err = a.in(r, x); err != nil {
			return err
		}
		if d.Threads, err = a.finish(r, page.Threads); err != nil {
			return err
		}
		if page.Next != 0 {
			d.Next = "?before=" + page.Next.String()
		}
		return a.web.Show(w, r, "forum", d)
	}
}

var errNoStart = errs.New(errs.Denied, "you cannot start a thread in this channel")

// startIn reads the channel of a new thread.
func (a *Web) startIn(r *http.Request, s string) (*forum, error) {
	x, err := number(s)
	if err != nil || x == 0 {
		return nil, err
	}
	f, err := a.in(r, x)
	switch {
	case err != nil:
		return nil, err
	case f == nil:
		return nil, errPage
	case !f.Rights.Start || !f.Rights.Write:
		return nil, errNoStart
	}
	return f, nil
}

// shut closes a thread in a channel, or opens it again.
func (a *Web) shut(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	closed, done := f.Get("closed") != "", "reopen"
	if closed {
		done = "shut"
	}
	if err := a.s.CloseThread(r.Context(), viewer(r), x, closed); err != nil {
		return err
	}
	return to(w, r, "/threads/"+x.String()+"?"+url.Values{"done": {done}}.Encode())
}

// Open returns the newest questions without a marked answer in some channels as HTML, for the page of a group. It is empty without questions.
func (a *Web) Open(r *http.Request, n int, channels ...id.ID) (template.HTML, error) {
	var all []discuss.Thread
	for _, c := range channels {
		l, err := a.s.List(r.Context(), viewer(r), discuss.Query{Channel: c, Open: true})
		if err != nil {
			return "", err
		}
		all = append(all, l.Threads...)
	}
	if len(all) == 0 {
		return "", nil
	}
	slices.SortFunc(all, func(a, b discuss.Thread) int { return cmp.Compare(b.Active, a.Active) })
	list, err := a.finish(r, all[:min(len(all), n)])
	if err != nil {
		return "", err
	}
	return a.web.Part(r, "unanswered", list)
}
