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
	Kind string // hint, solution, answer, lean or work
	Text string // of the link to the work of the viewer
}

// Item returns the address of the page of a theorem or an exercise.
func Item(item ref.Ref) string {
	subject, label, _ := strings.Cut(item.Key, "/")
	return "/" + subject + "/item/" + url.PathEscape(label)
}

func (b *book) more(i *library.Item, try string) (list []more) {
	page := b.url("item/" + url.PathEscape(i.Label))
	if try != "" {
		list = append(list, more{page + "#work", "work", try})
	} else {
		for _, kind := range i.Answers {
			list = append(list, more{page + "#" + kind, kind, ""})
		}
	}
	if len(i.Formal) > 0 {
		list = append(list, more{page + "#lean", "lean", ""})
	}
	return list
}

// marks returns the links for the items of a section, by label.
func (a *Web) marks(r *http.Request, b *book, items []library.Item) (map[string]string, error) {
	out, tries := map[string]string{}, map[ref.Ref]string{}
	if a.opt.Tries != nil {
		var exercises []ref.Ref
		for i := range items {
			if x, _ := doc.Label(items[i].Label, b.Info.Subject); x.Kind == ref.Exercise {
				exercises = append(exercises, x)
			}
		}
		if len(exercises) > 0 {
			var err error
			if tries, err = a.opt.Tries(r, exercises...); err != nil {
				return nil, err
			}
		}
	}
	for i := range items {
		me, _ := doc.Label(items[i].Label, b.Info.Subject)
		list := b.more(&items[i], tries[me])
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
	me      ref.Ref
	Volume  Link
	Section Link
	Name    string
	Text    template.HTML
	In      string
	Work    template.HTML // the place of the viewer, with the answers in it
	Card    template.HTML // where the viewer makes a card
	Want    template.HTML // the button to put an exercise on the list
	Answers []answer
	Lean    []formal
	Uses    []ref.Card
	Write   forms
	Talk    talk
	Errors  template.HTML // the link to report an error
	Rights  Rights
}

// Shows returns the statement or the exercise for the preview of a link to the page.
func (d itemData) Shows() ref.Ref { return d.me }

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
		me:     me,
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
	if a.opt.Practice != nil && me.Kind == ref.Exercise && !r.URL.Query().Has("before") {
		if d.Work, err = a.work(r, me, d.Answers); err != nil {
			return err
		}
	}
	if a.opt.Card != nil && !r.URL.Query().Has("before") {
		if d.Card, err = a.opt.Card(r, me); err != nil {
			return err
		}
	}
	if me.Kind == ref.Exercise {
		if d.Want, err = a.want(r, me, false); err != nil {
			return err
		}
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
	if !d.Talk.Older {
		if d.Errors, err = a.errors(r, me, in); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "item", d)
}

// work returns the place where the viewer works on an exercise. The short answer to a question counts as its solution.
func (a *Web) work(r *http.Request, exercise ref.Ref, answers []answer) (template.HTML, error) {
	var hint, solution template.HTML
	for _, x := range answers {
		part, err := a.web.Part(r, "answer", x)
		if err != nil {
			return "", err
		}
		if x.Kind == pack.Hint {
			hint += part
		} else {
			solution += part
		}
	}
	return a.opt.Practice(r, exercise, hint, solution)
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
