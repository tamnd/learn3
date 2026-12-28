package note

import (
	"context"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Extract is a note as the beginning of a text for others.
type Extract struct {
	Title string // empty when the author did not write it: for a page of a day, and for most notes on a place
	Text  string
	About ref.Ref // what the note is about, or the zero value
}

// Extract returns a note of the viewer for a text that others will read. A link to another note becomes its words, because only the author can open that note. A link to a concept stays. The review cards are not in it, and the words that the note is about are a quote before the text.
func (s *Service) Extract(ctx context.Context, v access.Viewer, note id.ID) (Extract, error) {
	n, err := s.one(ctx, v, note)
	if err != nil {
		return Extract{}, err
	}
	w, err := s.read(n.Body)
	if err != nil {
		return Extract{}, err
	}
	concepts := map[ref.Ref]ref.Card{}
	if s.opt.Cards != nil {
		if concepts, err = s.opt.Cards(access.With(ctx, access.Viewer{Lang: v.Lang}), w.doc.Refs()); err != nil {
			return Extract{}, err
		}
	}
	c := Extract{Title: n.Title, Text: w.doc.Copy("card", func(r ref.Ref) bool {
		_, mine := s.name(r)
		_, known := concepts[r]
		return mine && !known
	})}
	if n.Kind != Page {
		c.Title = ""
	}
	if p := n.place(); p != nil {
		c.About = p.Ref
		if p.Quote != "" {
			c.Text = "> " + markdown(p.Quote) + "\n\n" + c.Text
		}
	}
	c.Text = strings.TrimSpace(c.Text)
	return c, nil
}

// markdown makes Markdown from a quote. Its formulas stay, and its other signs have no meaning.
func markdown(q string) string {
	var b strings.Builder
	formula := false
	for i := 0; i < len(q); i++ {
		switch {
		case q[i] == '$':
			formula = !formula
		case q[i] == '\\' && i+1 < len(q):
			b.WriteByte(q[i])
			i++
		case !formula && (strings.IndexByte("*_[]<>#`~|@&", q[i]) >= 0 || b.Len() == 0 && strings.IndexByte("-+:=", q[i]) >= 0):
			b.WriteByte('\\')
		}
		b.WriteByte(q[i])
	}
	return b.String()
}

// Cards returns the blocks with a card in a note of a person, in the order of the text. A card without a question or without an answer is not ready, and it is absent. A note that is gone or in the bin has none.
func (s *Service) Cards(ctx context.Context, person, note id.ID) ([]doc.Block, error) {
	n, err := s.one(ctx, access.Viewer{User: person}, note)
	if errs.KindOf(err) == errs.NotFound || err == nil && !n.Deleted.IsZero() {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d, _ := doc.Parse(n.Body, s.profile)
	var out []doc.Block
	for b := range d.Blocks("card") {
		if front, back := b.Sides(); front != "" && back != "" {
			out = append(out, b)
		}
	}
	return out, nil
}
