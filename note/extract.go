package note

import (
	"context"
	"strings"

	"github.com/tamnd/learn3/access"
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
