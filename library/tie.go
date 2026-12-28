package library

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library/pack"
)

// Tie says that an exercise is about a concept.
type Tie struct {
	Concept string // the id

	// Direct says that the content names the concept for this exercise. When it is false, learn3 found the concept through the text.
	Direct bool
}

// Ties returns the concepts that an exercise is about, in an order for learning.
//
// When the content names concepts for the exercise, these are the ones. Most exercises do not have that. Then the concepts come from the section of the exercise, from the sections of the statements that it uses, and from the words of its text, which can have a concept of the same chapter. An exercise with none of them has no tie, because the other concepts of its chapter would be a guess.
func (s *Service) Ties(ctx context.Context, e *Edition, label string) (list []Tie, err error) {
	var i, text = (*pack.Item)(nil), ""
	var near []string // the sections of the statements
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		f := finder{s: s, tx: tx, e: e, items: map[string]*pack.Item{}}
		if err := f.load([]name{{LabelName, label}}); err != nil {
			return err
		}
		if i, near = f.items[label], nil; i == nil {
			return errs.New(errs.NotFound, "there is no such theorem or exercise")
		}
		var uses []name
		for _, u := range i.Uses {
			uses = append(uses, name{LabelName, u})
		}
		if err := f.load(uses); err != nil {
			return err
		}
		for _, u := range i.Uses {
			if to := f.items[u]; to != nil {
				near = append(near, to.Section)
			}
		}
		b, err := file(tx, e.ID, pack.SectionFile(e.source(), i.Section))
		if errs.KindOf(err) == errs.NotFound {
			err = nil
		}
		text = Block(string(b), label)
		return err
	})
	if err != nil {
		return nil, err
	}

	found := slices.Clone(i.Concepts)
	for _, u := range i.Uses {
		if id, ok := strings.CutPrefix(u, conceptPrefix); ok {
			found = append(found, id)
		}
	}
	known := func(id string) bool { return e.Concept(id) != nil }
	direct := slices.ContainsFunc(found, known)
	if !direct {
		for _, section := range append(near, i.Section) {
			found = append(found, e.Defines(section)...)
		}
		found = append(found, e.named(i.Section, text)...)
	}
	found = slices.DeleteFunc(found, func(id string) bool { return !known(id) })
	e.Graph.Sort(found)
	for _, id := range slices.Compact(found) {
		list = append(list, Tie{id, direct})
	}
	return list, nil
}

// named returns the concepts of the chapter of a section that a text has the words of.
func (e *Edition) named(section, text string) (list []string) {
	p, ok := e.sections[section]
	if !ok || text == "" {
		return nil
	}
	words := inWords(text)
	for _, s := range p.Chapter.Sections {
		for _, id := range e.Defines(s.Path) {
			c, in := e.Concept(id), e.source()
			if slices.ContainsFunc(append([]string{c.Term[in]}, c.Forms[in]...), func(name string) bool {
				name = inWords(name)
				return name != "" && strings.Contains(words, name)
			}) {
				list = append(list, id)
			}
		}
	}
	return list
}

// noWords matches the formulas and the programs in a text, and the tags.
var noWords = regexp.MustCompile(`(?s)<math.*?</math>|<pre.*?</pre>|<[^>]*>`)

// inWords returns the words of a text in small letters, with a space before and after each one. So a term is in a text only with whole words.
func inWords(text string) string {
	words := strings.FieldsFunc(strings.ToLower(plain(noWords.ReplaceAllString(text, " "))), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return ""
	}
	return " " + strings.Join(words, " ") + " "
}
