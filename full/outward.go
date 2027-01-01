package full

import (
	"context"
	"math"
	"net/http"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/crosspost"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/doc/plain"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/poster"
	"github.com/tamnd/learn3/ref"
)

// outward makes the text of a post for other networks. It reads the post as a visitor does, so nothing goes out that is not public here.
type outward struct {
	posts *post.Service
	cards previews
	shop  *poster.Shop
}

func (o outward) text(ctx context.Context, thing ref.Ref) (t crosspost.Text, ok bool, err error) {
	x, ok := thing.ID()
	if thing.Kind != ref.Post || !ok {
		return t, false, nil
	}
	visitor := access.Viewer{}
	p, err := o.posts.Get(access.With(ctx, visitor), visitor, x)
	switch errs.KindOf(err) {
	case errs.NotFound, errs.Denied, errs.SignIn:
		return t, false, nil
	}
	if err != nil || p.Removed || p.Channel != 0 {
		return t, false, err
	}
	visitor.Lang = p.Lang
	ctx = access.With(ctx, visitor)
	// Only the finished text has the names of the things and the hidden parts as a page shows them.
	if err := o.posts.Finish(ctx, doc.View{}, &p); err != nil {
		return t, false, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, o.cards.url+"/", nil)
	if err != nil {
		return t, false, err
	}
	card, ok, err := o.cards.find(r, thing)
	if err != nil || !ok {
		return t, false, err
	}
	t = crosspost.Text{Words: plain.Text(closed(p.HTML), math.MaxInt), URL: o.cards.url + card.URL, Title: card.Heading(), About: o.cards.site, Lang: p.Lang}
	t.Picture, err = o.shop.PNG(ctx, card.picture, poster.Wide)
	return t, true, err
}

// closed leaves out the hidden parts of a text. Another network cannot hide them, and they can have the solution of an exercise.
func closed(fragment string) string {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), body)
	if err != nil {
		return "" // only the reader can give an error, and a string has none
	}
	for _, n := range nodes {
		body.AppendChild(n)
	}
	var hidden []*html.Node
	for n := range body.Descendants() {
		if n.DataAtom == atom.Details {
			hidden = append(hidden, n)
		}
	}
	for _, n := range hidden {
		n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: " […] "}, n)
		n.Parent.RemoveChild(n)
	}
	var out strings.Builder
	for n := range body.ChildNodes() {
		if err := html.Render(&out, n); err != nil {
			return ""
		}
	}
	return out.String()
}
