package postweb

import (
	"net/http"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
)

// NewsURL returns the page with the news of a channel.
func NewsURL(channel id.ID) string { return "/news/" + channel.String() }

// place is the channel that a page or a post belongs to.
type place struct {
	post.Channel
	Joined bool   // the viewer is a member, and does not only look
	Aside  string // the page about the channel, or empty
}

// URL returns the page with the news.
func (p *place) URL() string { return NewsURL(p.ID) }

// PartOf returns the page of the group, or the feed for a post that is not in a channel.
func (p *place) PartOf() string {
	if p == nil {
		return "/feed"
	}
	return p.Above.URL
}

func (a *Web) place(r *http.Request, c *post.Channel) *place {
	if c == nil {
		return nil
	}
	p := &place{Channel: *c, Joined: viewer(r).Member(c.Audience.Space)}
	if a.opt.Aside != nil {
		p.Aside = a.opt.Aside(c.ID)
	}
	return p
}

// PartOf returns the page that the post belongs to.
func (i item) PartOf() string { return i.In.PartOf() }

// PartOf returns the page that the talk belongs to.
func (d talk) PartOf() string { return d.Post.PartOf() }

// PartOf returns the page that the post belongs to.
func (d history) PartOf() string { return d.Post.PartOf() }

// PartOf returns the page that the new text belongs to.
func (d write) PartOf() string {
	switch f := d.Form; {
	case f.Reply != nil:
		return f.Reply.PartOf()
	case f.Edit != nil:
		return f.Edit.PartOf()
	default:
		return f.In.PartOf()
	}
}

// news is the page of a channel.
type news struct {
	In *place
	feed
}

// PartOf returns the page of the group.
func (d news) PartOf() string { return d.In.PartOf() }

func (a *Web) news(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("channel"))
	if err != nil {
		return err
	}
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return err
	}
	c, page, err := a.s.News(r.Context(), viewer(r), x, before)
	if err != nil {
		return err
	}
	d := news{In: a.place(r, &c), feed: feed{Before: before != 0, Form: a.blank()}}
	d.Form.In = d.In
	if d.Posts, err = a.items(r, page.Posts); err != nil {
		return err
	}
	for i := range d.Posts {
		d.Posts[i].Inside = true
	}
	if page.Next != 0 {
		d.Next = page.Next.String()
	}
	return a.web.Show(w, r, "news", d)
}

// channel returns the channel for a new post that is not a reply.
func (a *Web) channel(r *http.Request, name string) (*place, error) {
	x, err := number(name)
	if err != nil || x == 0 {
		return nil, err
	}
	c, err := a.s.Channel(r.Context(), viewer(r), x)
	if err != nil {
		return nil, err
	}
	if !c.Rights.Start {
		return nil, errs.New(errs.Denied, "you cannot post in this channel")
	}
	return a.place(r, &c), nil
}
