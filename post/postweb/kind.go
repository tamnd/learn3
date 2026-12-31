package postweb

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"

	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// Spot is the place of a thing in the books, with how the viewer stands with it. The card of a post shows it.
type Spot struct {
	Cover   ui.Cover
	Book    string // the title of the book
	Section string // the number of a section, as "6.3", or empty
	Number  string // of the chapter, or empty
	Chapter string // the title of the chapter, empty for a book
	Read    bool   // the viewer read it
	Ahead   bool   // the viewer reads the book and comes to this section later
}

// Read is a section that the viewer read today.
type Read struct {
	Card   ref.Card
	Number string // of the section, or empty
	Text   string // the sentence that they wrote about it, or empty
}

// Write returns the address of the form for a post with a kind, about a thing.
func Write(kind post.Kind, thing ref.Ref, text string) string {
	q := url.Values{"kind": {string(kind)}, "about": {thing.String()}}
	if text != "" {
		q.Set("text", text)
	}
	return "/posts/new?" + q.Encode()
}

// URL is the address of the form for a post about the section.
func (d Read) URL() string { return Write(post.Understood, d.Card.Ref, d.Text) }

// places adds the places of the things on the cards, and the buttons that put these things on the list of the viewer.
func (a *Web) places(r *http.Request, list []item) error {
	if a.opt.Spots == nil {
		return nil
	}
	var things []ref.Ref
	for _, p := range list {
		if p.Card != nil && !slices.Contains(things, p.Card.Ref) {
			things = append(things, p.Card.Ref)
		}
	}
	if len(things) == 0 {
		return nil
	}
	spots, err := a.opt.Spots(r, things)
	if err != nil {
		return err
	}
	var ask []ui.Thing
	for i := range list {
		p := &list[i]
		if p.Card == nil {
			continue
		}
		s, ok := spots[p.Card.Ref]
		if !ok {
			continue
		}
		p.Spot = &s
		p.Closed = s.Ahead && !p.Mine && p.Kind == post.Understood
		if !s.Read && p.Signed && !p.Mine && !slices.ContainsFunc(ask, func(t ui.Thing) bool { return t.Ref == p.Card.Ref }) {
			ask = append(ask, ui.Thing{Ref: p.Card.Ref, Back: p.Back})
		}
	}
	if a.opt.Want == nil || len(ask) == 0 {
		return nil
	}
	buttons, err := a.opt.Want(r, ask)
	for i := range list {
		if p := &list[i]; p.Card != nil && !p.Mine {
			p.Want = buttons[p.Card.Ref]
		}
	}
	return err
}

// Places shows things of the books as the posts do, for a list with things of other features: the cover, the title and the button that puts the thing on the list of the viewer.
func (a *Web) Places(r *http.Request, cards []ref.Card) (map[ref.Ref]template.HTML, error) {
	list := make([]item, len(cards))
	for i := range cards {
		list[i] = item{Post: post.Post{Card: &cards[i]}, Signed: viewer(r).SignedIn(), Back: r.URL.RequestURI()}
	}
	if err := a.places(r, list); err != nil {
		return nil, err
	}
	out := map[ref.Ref]template.HTML{}
	for _, p := range list {
		var err error
		if out[p.Card.Ref], err = a.web.Part(r, "about", p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// shorten leaves the first finished chapter of each person and day open. The others take one line.
func shorten(r *http.Request, list []item) {
	type day struct {
		person id.ID
		date   string
	}
	zone, seen := viewer(r).Location(), map[day]bool{}
	for i := range list {
		if list[i].Kind != post.Finished {
			continue
		}
		d := day{list[i].Author.ID, list[i].At.In(zone).Format("2006-01-02")}
		list[i].Slim, seen[d] = seen[d], true
	}
}

// kind reads what the form writes about: a section that the person understood, or a chapter that they finished.
func (a *Web) kind(r *http.Request, d *draft, name string) (err error) {
	if d.Kind = post.Kind(name); d.Kind == post.Finished {
		d.Facts, err = a.s.Done(r.Context(), viewer(r), d.About)
	}
	return err
}

// Sentence says that the form is about one section.
func (d draft) Sentence() bool { return d.Kind == post.Understood }

// Above is what the form shows of the thing that the post is about.
func (d draft) Above() item {
	return item{Post: post.Post{Card: d.Card, Kind: d.Kind, Facts: d.Facts}, Start: d.Start, Spot: d.Spot}
}

// PartOf keeps all timelines below the entry of the feed.
func (feed) PartOf() string { return "/feed" }
