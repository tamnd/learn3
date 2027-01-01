package libraryweb

import (
	"html/template"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

type conceptData struct {
	me       ref.Ref
	Name     Name
	Map      string
	Text     template.HTML // the definition
	In       string
	Home     *Link // the section with the definition
	FirstMet *Link
	Needs    near
	Opens    near
	Train    []ref.Card
	Used     []ref.Card
	Write    forms
	State    template.HTML // what the viewer knows of it
	Card     template.HTML // where the viewer makes a card
	Follow   template.HTML // the button to hear of new texts about it
	Want     template.HTML // the button to put it on the list
	Talk     talk
	Rights   Rights
}

// Shows returns the concept for the preview of a link to the page.
func (d conceptData) Shows() ref.Ref { return d.me }

// near has the concepts next to one: a few that everybody sees, and the rest.
type near struct {
	All   int  // with what is behind the direct ones
	Later bool // the book does not define some of them yet
	List  []Link
	Rest  []Link
}

// How many lines a list has before a reader opens the rest, and how many theorems or exercises the page names.
const (
	fewConcepts = 20
	fewItems    = 30
)

// near puts the concepts of the book first, because a reader can go on there now.
func (b *book) near(ids []string, all int) near {
	home := func(id string) bool { return b.Concept(id).Home != "" }
	list := slices.Concat(
		slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !home(id) }),
		slices.DeleteFunc(slices.Clone(ids), home))
	links := make([]Link, len(list))
	for i, id := range list {
		c := b.Concept(id)
		links[i] = Link{URL: b.url("concepts/" + id), Name: b.term(c), Here: c.Home != ""}
	}
	later := slices.ContainsFunc(links, func(l Link) bool { return !l.Here })
	n := len(links)
	if n > fewConcepts+5 {
		n = fewConcepts
	}
	return near{all, later, links[:n], links[n:]}
}

// term returns the name of a concept with a capital letter at its start.
func (b *book) term(c *pack.Concept) Name {
	n := b.name(c.Term)
	_, size := utf8.DecodeRuneInString(n.Plain)
	up := ref.Capital(n.Plain)
	if up != n.Plain && strings.HasPrefix(string(n.HTML), n.Plain[:size]) {
		_, large := utf8.DecodeRuneInString(up)
		n.Plain, n.HTML = up, template.HTML(up[:large])+n.HTML[size:] //nolint:gosec // a letter has no tag
	}
	return n
}

// concept shows what a concept is, what it needs and what it opens.
func (a *Web) concept(w http.ResponseWriter, r *http.Request, b *book, id string) error {
	c := b.Concept(id)
	if c == nil {
		return a.lead(w, r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id})
	}
	d := conceptData{
		me:   ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id},
		Name: b.term(c), Map: b.url("map/concepts/" + id),
		Needs: b.near(b.Graph.Needs(id), len(b.Graph.AllNeeds(id))), Opens: b.near(b.Graph.Opens(id), len(b.Graph.AllOpens(id))),
		Write: a.forms(r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}), Rights: b.rights(),
	}
	if p, ok := b.Section(c.Home); ok {
		home := b.section(p.Section, "")
		d.Home = &home
		if err := a.define(r, b, c, &d); err != nil {
			return err
		}
	} else if p, ok := b.Section(c.FirstMet); ok {
		first := b.section(p.Section, "")
		d.FirstMet = &first
	} else if v := b.Volume(c.FirstMet); v != nil {
		first := b.volume(v)
		d.FirstMet = &first
	}

	train, used, err := a.s.Uses(r.Context(), b.Edition, id, fewItems)
	if err != nil {
		return err
	}
	cards, err := a.cards(r, b, slices.Concat(train, used))
	if err != nil {
		return err
	}
	for i, card := range cards {
		if i < len(train) {
			d.Train = append(d.Train, card)
		} else {
			d.Used = append(d.Used, card)
		}
	}
	if d.Talk, err = a.talk(r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}); err != nil {
		return err
	}
	if a.opt.Close != nil && !d.Talk.Older {
		var near []ref.Ref
		for _, x := range slices.Concat(b.Graph.Needs(id), b.Graph.Opens(id)) {
			near = append(near, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + x})
		}
		if d.Talk.Close, err = a.opt.Close(r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}, near); err != nil {
			return err
		}
	}
	if d.Want, err = a.want(r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}, false); err != nil {
		return err
	}
	if a.opt.Card != nil && !d.Talk.Older {
		if d.Card, err = a.opt.Card(r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}); err != nil {
			return err
		}
	}
	if a.opt.Follow != nil && !d.Talk.Older {
		if d.Follow, err = a.opt.Follow(r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}); err != nil {
			return err
		}
	}
	if a.opt.State != nil && !d.Talk.Older {
		if d.State, err = a.opt.State(r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "concept", d)
}

// define takes the definition from the section.
func (a *Web) define(r *http.Request, b *book, c *pack.Concept, d *conceptData) error {
	text, in, err := a.s.Section(r.Context(), b.Edition, c.Home, b.lang)
	if errs.KindOf(err) == errs.NotFound {
		return nil
	}
	if err != nil {
		return err
	}
	part, label := library.Definition(text, c.Names()...)
	if label != "" {
		d.Home.URL += "#" + label
	}
	items, err := a.s.Items(r.Context(), b.Edition, c.Home)
	if err != nil {
		return err
	}
	marks, err := a.marks(r, b, items)
	if err != nil {
		return err
	}
	d.Text, d.In = b.alone(part, c.Home, func(label string) string { return marks[label] }), in
	return nil
}

// alone makes a part of a section ready for another page, where the other places of the section are not.
func (b *book) alone(part, section string, mark func(label string) string) template.HTML {
	part = strings.ReplaceAll(part, `href="#`, `href="`+b.url(section)+"#")
	return template.HTML(library.Marks(part, mark)) //nolint:gosec // library makes this HTML from the tokens that a pack can have
}

// cards returns the cards of items by their labels, in the same order.
func (a *Web) cards(r *http.Request, b *book, labels []string) ([]ref.Card, error) {
	refs := make([]ref.Ref, len(labels))
	for i, label := range labels {
		refs[i], _ = doc.Label(label, b.Info.Subject)
	}
	found, err := a.s.Find(r.Context(), refs, b.lang)
	if err != nil {
		return nil, err
	}
	cards := make([]ref.Card, len(refs))
	for i, to := range refs {
		cards[i] = found[to].Card
	}
	return cards, nil
}
