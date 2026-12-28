package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/shelf"
)

// racks is the kind of a channel with notes and articles, and the rights that have an effect there.
var racks = group.Kind{Name: "shelf", Rights: group.View | group.Write | group.DeleteOthers}

// lender gives the groups, the notes and the articles to the shelves. The notes or the articles can be nil.
type lender struct {
	groups   *group.Service
	notes    *note.Service
	articles *blog.Service
}

// rack shows a channel of a group to the shelves.
func (x lender) rack(ctx context.Context, v access.Viewer, space id.ID) (shelf.Shelf, error) {
	c, err := x.groups.Channel(ctx, v, space)
	if errs.KindOf(err) == errs.NotFound || err == nil && c.Kind != racks.Name {
		return shelf.Shelf{}, nil // nobody can read there, and the shelves have the words for it
	}
	if err != nil {
		return shelf.Shelf{}, err
	}
	g, err := x.groups.Get(ctx, v, c.Group)
	return racked(c, g), err
}

func racked(c group.Channel, g group.Group) shelf.Shelf {
	return shelf.Shelf{
		ID:     c.ID,
		Name:   c.Name,
		About:  c.About,
		Group:  ref.Card{Ref: ref.Of(ref.Group, c.Group), Title: g.Name, URL: group.URL(c.Group)},
		Rights: shelf.Rights{Read: c.Rights.Has(group.View), Write: c.Rights.Has(group.Write), Delete: c.Rights.Has(group.DeleteOthers)},
		Joined: c.Since != 0,
	}
}

// open returns the shelves in the groups of the viewer where they can put something.
func (x lender) open(ctx context.Context, v access.Viewer) ([]shelf.Shelf, error) {
	in, _, err := x.groups.Mine(ctx, v)
	if err != nil {
		return nil, err
	}
	var out []shelf.Shelf
	for _, g := range in {
		list, err := x.groups.Channels(ctx, v, g.ID)
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			if c.Kind == racks.Name && c.Rights.Has(group.View|group.Write) {
				out = append(out, racked(c, g))
			}
		}
	}
	return out, nil
}

// mine says whether the viewer can put a thing on a shelf.
func (x lender) mine(ctx context.Context, v access.Viewer, thing ref.Ref) (bool, error) {
	n, ok := thing.ID()
	switch {
	case !ok:
		return false, nil
	case thing.Kind == ref.Note && x.notes != nil:
		c, err := x.notes.Get(ctx, v, n)
		if errs.KindOf(err) == errs.NotFound {
			return false, nil
		}
		return err == nil && c.Deleted.IsZero() && !c.Closed, err
	case thing.Kind == ref.Article && x.articles != nil:
		cards, err := x.articles.Resolve(ctx, v, []ref.Ref{thing})
		return len(cards) == 1, err
	}
	return false, nil
}

// cards returns the cards of things that are on a shelf which the viewer can read.
func (x lender) cards(ctx context.Context, v access.Viewer, things []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	if x.articles != nil {
		cards, err := x.articles.Resolve(ctx, v, things)
		if err != nil {
			return nil, err
		}
		out = cards
	}
	if x.notes == nil {
		return out, nil
	}
	var ids []id.ID
	for _, r := range things {
		if n, ok := r.ID(); ok && r.Kind == ref.Note {
			ids = append(ids, n)
		}
	}
	list, err := x.notes.Lent(ctx, ids...)
	for n, c := range list {
		r := ref.Of(ref.Note, n)
		out[r] = ref.Card{Ref: r, Title: titled(c.Title, c.Day), Author: c.Author.ID}
	}
	return out, err
}

// card returns the card of a thing that the viewer can put on a shelf.
func (x lender) card(ctx context.Context, v access.Viewer, thing ref.Ref) (ref.Card, error) {
	if ok, err := x.mine(ctx, v, thing); err != nil || !ok {
		return ref.Card{}, err
	}
	cards, err := x.cards(ctx, v, []ref.Ref{thing})
	c := cards[thing]
	if n, ok := thing.ID(); ok && thing.Kind == ref.Note {
		c.URL = "/notes/" + n.String()
	}
	return c, err
}

// text returns a note that is on a shelf which the viewer can read.
func (x lender) text(ctx context.Context, v access.Viewer, view doc.View, thing ref.Ref) (shelf.Text, error) {
	n, ok := thing.ID()
	if !ok || x.notes == nil {
		return shelf.Text{}, noNote
	}
	c, err := x.notes.ReadLent(ctx, v, view, n)
	return shelf.Text{Author: c.Author, HTML: c.HTML, Saved: c.Saved}, err
}

// own returns the newest notes and articles of the viewer, for the form that puts one on a shelf.
func (x lender) own(ctx context.Context, v access.Viewer) (out []ref.Card, err error) {
	if x.notes != nil {
		list, err := x.notes.Notes(ctx, v, 0)
		if err != nil {
			return nil, err
		}
		for _, n := range list.Notes {
			if !n.Closed {
				out = append(out, ref.Card{Ref: ref.Of(ref.Note, n.ID), Title: titled(n.Title, n.Day()), URL: "/notes/" + n.ID.String()})
			}
		}
	}
	if x.articles != nil {
		list, err := x.articles.By(ctx, v, v.User, 0)
		if err != nil {
			return nil, err
		}
		for _, a := range list.Articles {
			out = append(out, ref.Card{Ref: ref.Of(ref.Article, a.ID), Title: a.Title, URL: a.URL})
		}
	}
	return out, nil
}

// lent is a note on a shelf for the moderators. A report about it is a report about the note, so they can close it everywhere.
type lent struct {
	*note.Service
	shelf *shelf.Service
}

// Copy returns the card and the text of the note.
func (x lent) Copy(ctx context.Context, object ref.Ref) (ref.Card, string, error) {
	thing, err := x.shelf.Thing(ctx, object)
	if err != nil {
		return ref.Card{}, "", err
	}
	return x.Service.Copy(ctx, thing)
}

// placed adds the pages of some channels to the ones of the other channels.
func placed(others places, kind string, url func(id.ID) string) places {
	return func(ctx context.Context, v access.Viewer, list []group.Channel) (map[id.ID]groupweb.Place, error) {
		out := map[id.ID]groupweb.Place{}
		if others != nil {
			var err error
			if out, err = others(ctx, v, list); err != nil {
				return nil, err
			}
		}
		for _, c := range list {
			if c.Kind == kind {
				out[c.ID] = groupweb.Place{URL: url(c.ID)}
			}
		}
		return out, nil
	}
}

// places returns the pages of some channels.
type places = func(context.Context, access.Viewer, []group.Channel) (map[id.ID]groupweb.Place, error)
