package libraryweb

import (
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// more is a link at the head of an item to something that the text does not show: a hint, a solution, an answer or the statement in Lean.
type more struct {
	URL  string
	Kind string // hint, solution, answer or lean
}

func (b *book) more(i *library.Item) (list []more) {
	page := b.url("item/" + url.PathEscape(i.Label))
	for _, kind := range i.Answers {
		list = append(list, more{page + "#" + kind, kind})
	}
	if len(i.Formal) > 0 {
		list = append(list, more{page + "#lean", "lean"})
	}
	return list
}

// marks returns the links for the items of a section, by label.
func (a *Web) marks(r *http.Request, b *book, items []library.Item) (map[string]string, error) {
	out := map[string]string{}
	for i := range items {
		list := b.more(&items[i])
		if len(list) == 0 {
			continue
		}
		part, err := a.web.Part(r, "more", list)
		if err != nil {
			return nil, err
		}
		out[items[i].Label] = string(part)
	}
	return out, nil
}

func labels(items []library.Item) []string {
	list := make([]string, len(items))
	for i := range items {
		list[i] = items[i].Label
	}
	return list
}

type itemData struct {
	Volume  Link
	Section Link
	Name    string
	Text    template.HTML
	In      string
	Answers []answer
	Lean    []formal
	Uses    []ref.Card
	Write   forms
	Talk    talk
	Rights  Rights
}

type answer struct {
	Kind string
	Text template.HTML
	In   string
}

type formal struct {
	pack.Lean
	URL string
}

// item shows one theorem or exercise by itself, with all that belongs to it.
func (a *Web) item(w http.ResponseWriter, r *http.Request, b *book) error {
	ctx, label := r.Context(), r.PathValue("label")
	me, _ := doc.Label(label, b.Info.Subject)
	i, err := a.s.Item(ctx, b.Edition, label)
	if err != nil || me.IsZero() {
		return a.lead(w, r, me) // an old name, or nothing
	}
	p, _ := b.Section(i.Section)
	text, in, err := a.s.Section(ctx, b.Edition, i.Section, b.lang)
	if err != nil {
		return err
	}
	none := func(string) string { return "" }
	d := itemData{
		Volume: b.volume(p.Volume), Section: b.section(p.Section, ""),
		Text: b.alone(library.Block(text, label), i.Section, none), In: in, Write: a.forms(r, me), Rights: b.rights(),
	}
	d.Section.URL += "#" + label
	for _, kind := range i.Answers {
		text, in, err := a.s.Answer(ctx, b.Edition, label, kind, b.lang)
		if err != nil {
			return err
		}
		d.Answers = append(d.Answers, answer{kind, template.HTML(library.Marks(text, none)), in}) //nolint:gosec // library makes this HTML from the tokens that a pack can have
	}
	for _, l := range i.Formal {
		d.Lean = append(d.Lean, formal{l, leanURL(b.Info.Lean, l)})
	}

	refs := []ref.Ref{me}
	for _, name := range i.Uses {
		to, _ := doc.Label(name, b.Info.Subject)
		if id, ok := strings.CutPrefix(name, "concept:"); ok {
			to = ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id}
		}
		refs = append(refs, to)
	}
	found, err := a.s.Find(ctx, refs, b.lang)
	if err != nil {
		return err
	}
	d.Name = found[me].Title
	for _, to := range refs[1:] {
		if f, ok := found[to]; ok && f.Gone == "" {
			d.Uses = append(d.Uses, f.Card)
		}
	}
	if d.Talk, err = a.talk(r, me); err != nil {
		return err
	}
	return a.web.Show(w, r, "item", d)
}

// leanURL is the address of a statement in the source of the Lean library, or empty when the pack does not name it.
func leanURL(lib pack.Commit, l pack.Lean) string {
	if lib.URL == "" || lib.Commit == "" || l.File == "" {
		return ""
	}
	to := lib.URL + "/blob/" + lib.Commit + "/" + l.File
	if l.Line > 0 {
		to += "#L" + strconv.Itoa(l.Line)
	}
	return to
}
