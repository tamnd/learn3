package library

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// goal is one name of a thing that a person can learn.
type goal struct {
	ref  ref.Ref
	text string // from fold
	at   int    // the place in the books
}

// fold makes a name that is easy to compare: small letters without accents, with one "-" between words.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Mn, r):
			return -1
		case r == 'đ':
			return 'd'
		}
		return r
	}, norm.NFD.String(doc.Slug(s)))
}

func (e *Edition) goals() []goal {
	e.once.Do(func() {
		subject := e.Info.Subject + "/"
		add := func(kind ref.Kind, key string, at int, names ...string) {
			seen := map[string]bool{"": true}
			for _, n := range names {
				if t := fold(n); !seen[t] {
					seen[t] = true
					e.names = append(e.names, goal{ref.Ref{Kind: kind, Key: subject + key}, t, at})
				}
			}
		}
		for i := range e.Volumes {
			v := &e.Volumes[i]
			names := []string{v.Code}
			for _, t := range v.Title {
				names = append(names, t)
			}
			add(ref.Volume, v.Code, i, names...)
		}
		for id, c := range e.concepts {
			at := len(e.order)
			if p, ok := e.sections[c.Home]; ok {
				at = p.at
			}
			add(ref.Concept, id, at, append(c.Names(), id)...)
		}
		for path, p := range e.sections {
			names := []string{path}
			for _, t := range p.Section.Title {
				names = append(names, t)
			}
			add(ref.Section, path, p.at, names...)
		}
		e.terms = map[string]string{}
		for id, c := range e.concepts {
			for _, n := range c.Names() {
				t := doc.Slug(n)
				if t == "" || e.concepts[t] != nil {
					continue
				}
				if other, ok := e.terms[t]; ok && other != id {
					e.terms[t] = ""
					continue
				}
				e.terms[t] = id
			}
		}
	})
	return e.names
}

// term returns the concept that a word means: a term or another form of it, in any language, as "hạng-của-ma-trận". The id of a concept means only this concept, and a word of two concepts means none.
func (e *Edition) term(slug string) string {
	e.goals()
	return e.terms[slug]
}

// words returns the words that mean a concept, without its id.
func (e *Edition) words(c *pack.Concept) (list []string) {
	for _, n := range c.Names() {
		if t := doc.Slug(n); e.term(t) == c.ID && !slices.Contains(list, t) {
			list = append(list, t)
		}
	}
	return list
}

// Search finds books, concepts and sections by a part of their names in any language, the best ones first. It does not look into the texts. Accents and capital letters make no difference.
//
// With kinds, only things of these kinds are there.
func (e *Edition) Search(words string, most int, only ...ref.Kind) []ref.Ref {
	want := fold(words)
	if want == "" {
		return nil
	}
	each := strings.Split(want, "-")
	type hit struct {
		goal
		points int
	}
	best := map[ref.Ref]hit{}
	for _, g := range e.goals() {
		if len(only) > 0 && !slices.Contains(only, g.ref.Kind) {
			continue
		}
		points := 0 // the lowest number is the best
		switch in := "-" + g.text + "-"; {
		case g.text == want:
		case strings.HasPrefix(g.text, want+"-"):
			points = 1
		case strings.HasPrefix(g.text, want):
			points = 2
		case strings.Contains(in, "-"+want+"-"):
			points = 3
		case strings.Contains(in, "-"+want):
			points = 4
		case !slices.ContainsFunc(each, func(w string) bool { return !strings.Contains(in, "-"+w) }):
			points = 5
		default:
			continue
		}
		if b, ok := best[g.ref]; !ok || points < b.points || points == b.points && len(g.text) < len(b.text) {
			best[g.ref] = hit{g, points}
		}
	}
	kinds := []ref.Kind{ref.Volume, ref.Concept, ref.Section}
	list := make([]hit, 0, len(best))
	for _, h := range best {
		list = append(list, h)
	}
	slices.SortFunc(list, func(a, b hit) int {
		return cmp.Or(a.points-b.points, slices.Index(kinds, a.ref.Kind)-slices.Index(kinds, b.ref.Kind), len(a.text)-len(b.text), a.at-b.at, strings.Compare(a.ref.Key, b.ref.Key))
	})
	out := make([]ref.Ref, min(most, len(list)))
	for i := range out {
		out[i] = list[i].ref
	}
	return out
}

// Called returns the concepts that have exactly this name in one of the languages, the first one in the books first. Capital letters make no difference. A word without accents also finds the names with accents when no name is the same: "hang" is "hạng", but "hàng" is another word.
func (e *Edition) Called(name string) []ref.Ref {
	slug, plain := doc.Slug(name), fold(name)
	if slug == "" {
		return nil
	}
	var same, like []goal
	for _, g := range e.goals() {
		if g.ref.Kind != ref.Concept || g.text != plain {
			continue
		}
		id := strings.TrimPrefix(g.ref.Key, e.Info.Subject+"/")
		if slices.ContainsFunc(append(e.concepts[id].Names(), id), func(n string) bool { return doc.Slug(n) == slug }) {
			same = append(same, g)
		} else if slug == plain {
			like = append(like, g)
		}
	}
	if len(same) == 0 {
		same = like
	}
	slices.SortFunc(same, func(a, b goal) int { return cmp.Or(a.at-b.at, strings.Compare(a.ref.Key, b.ref.Key)) })
	out := make([]ref.Ref, len(same))
	for i, g := range same {
		out[i] = g.ref
	}
	return out
}
