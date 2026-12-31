// Package practiceweb has the pages of the work on exercises: the place on the page of an exercise where a person writes a solution, and the list of what the person did.
package practiceweb

import (
	"context"
	"embed"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// maxBody is enough for the longest text, also when each letter has three bytes and the form has nine for each.
const maxBody = 1 << 20

// Options connects the pages with other features.
type Options struct {
	// Cards gives the title of an exercise. It is necessary.
	Cards ref.Lookup

	// Page returns the address of the page of an exercise, which shows the part from Work. It is necessary.
	Page func(exercise ref.Ref) string

	// Starts returns the first words of exercises, as HTML with no link in it. The lists show them, because a title such as "Exercise 1.6" says little.
	Starts func(ctx context.Context, exercises []ref.Ref, lang string) (map[ref.Ref]string, error)

	// After returns HTML for the end of a finished work, as a link to ask other people for a check of it. The attempt is zero when the work has no text of the person, or when the person looked at the solution first.
	After func(r *http.Request, exercise ref.Ref, attempt id.ID) (template.HTML, error)

	// Next chooses an exercise for the viewer, and returns the address of its page. With some concepts, the exercise is about one of them. It does not take the ones from the second list. The address is empty when there is no exercise. Without this function, the pages do not offer one.
	Next func(r *http.Request, concepts, not []ref.Ref) (string, error)

	// Changed returns HTML that says what a result changed for the concepts of the exercise.
	Changed func(r *http.Request, attempt practice.Attempt) (template.HTML, error)
}

// Web is the feature with the pages.
type Web struct {
	s   *practice.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *practice.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Cards == nil || opt.Page == nil {
		return nil, errs.New(errs.Internal, "practiceweb: the options need Cards and Page")
	}
	web, err := u.Web("practice", files, ui.Link{URL: "/practice", Word: "practice", Icon: "practice", Order: 12, Member: true, Group: "learn"})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "practice.web".
func (a *Web) Name() string { return "practice.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /practice", a.list, httpx.Member())
	if a.opt.Next != nil {
		m.Page("GET /practice/next", a.next, httpx.Member())
	}
	m.Page("POST /practice", a.do, httpx.Member(), httpx.MaxBody(maxBody))
	m.Page("POST /practice/{id}", a.judge, httpx.Member())
	m.Page("GET /practice/{id}/delete", a.sure, httpx.Member())
	m.Page("POST /practice/{id}/delete", a.delete, httpx.Member())
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// number reads the id in the address. A broken one is a page that does not exist.
func number(r *http.Request) (id.ID, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

// cards finds the pages of exercises. An exercise that is gone has no address.
func (a *Web) cards(ctx context.Context, exercises ...ref.Ref) (map[ref.Ref]ref.Card, error) {
	cards, err := a.opt.Cards(ctx, exercises)
	for x, c := range cards {
		if c.URL != "" {
			c.URL = a.opt.Page(c.Ref)
			cards[x] = c
		}
	}
	return cards, err
}

func (a *Web) card(ctx context.Context, exercise ref.Ref) (ref.Card, error) {
	cards, err := a.cards(ctx, exercise)
	if err != nil {
		return ref.Card{}, err
	}
	c, ok := cards[exercise]
	if !ok || c.URL == "" {
		return ref.Card{}, errs.New(errs.NotFound, "there is no such exercise")
	}
	return c, nil
}

// place is the part with the work on the page of an exercise.
const place = "#work"

func (a *Web) back(w http.ResponseWriter, r *http.Request, exercise ref.Ref) error {
	c, err := a.card(r.Context(), exercise)
	if err != nil {
		return err
	}
	http.Redirect(w, r, c.URL+place, http.StatusSeeOther)
	return nil
}

// try is an attempt with its text as HTML.
type try struct {
	practice.Attempt
	HTML string
}

// form is the place for a text.
type form struct {
	Exercise ref.Ref
	Version  int
	Text     string
	Ask      bool // there is a hint that the person did not open
	Solution bool // the content has a solution
	Other    *string
}

// Editor is the field for the text.
func (f form) Editor() ui.Editor {
	return ui.Editor{Name: "text", Text: f.Text, Profile: "note", Max: practice.MaxText}
}

type work struct {
	Form     *form // the person can write
	Hint     template.HTML
	Now      *try // the last attempt, when the person cannot write in it
	Solution template.HTML
	Changed  template.HTML
	After    template.HTML
	Older    []try
	Another  string // the address that gives another exercise
}

// Work returns the place where the viewer works on an exercise, as HTML for the page of the exercise. The hint and the solution are HTML, and they are empty when the content does not have them. The place shows them at the right moment. For a visitor the result is empty.
//
// With the parameter "again" in the address, the person can start a new attempt.
func (a *Web) Work(r *http.Request, exercise ref.Ref, hint, solution template.HTML) (template.HTML, error) {
	v := viewer(r)
	if !v.SignedIn() {
		return "", nil
	}
	list, err := a.s.History(r.Context(), v, exercise)
	if err != nil {
		return "", err
	}
	d := work{Solution: solution}
	again := r.URL.Query().Has("again")
	switch {
	case len(list) > 0 && list[0].Finished.IsZero():
		d.Form = &form{Exercise: exercise, Version: list[0].Version, Text: list[0].Text}
		if list[0].Hint {
			d.Hint = hint
		}
		list = list[1:]
	case len(list) == 0, again && !list[0].Ended.IsZero():
		d.Form = &form{Exercise: exercise}
	}
	if d.Form != nil {
		d.Form.Ask, d.Form.Solution, d.Solution = hint != "" && d.Hint == "", solution != "", ""
	}
	look := doc.View{Word: a.u.Word(r), Open: func(ref.Ref) bool { return true }} // it is their own text
	for i, x := range list {
		t := try{Attempt: x}
		if t.HTML, err = a.s.HTML(r.Context(), v, look, x.Text); err != nil {
			return "", err
		}
		if i == 0 && d.Form == nil {
			d.Now, d.Hint = &t, hint
			continue
		}
		d.Older = append(d.Older, t)
	}
	if d.Now != nil && !d.Now.Ended.IsZero() && a.opt.After != nil {
		var mine id.ID
		if d.Now.HTML != "" && !d.Now.Looked {
			mine = d.Now.ID
		}
		if d.After, err = a.opt.After(r, exercise, mine); err != nil {
			return "", err
		}
	}
	if d.Now != nil && !d.Now.Ended.IsZero() {
		if a.opt.Next != nil {
			d.Another = next + "?" + url.Values{"not": {exercise.String()}}.Encode()
		}
		if a.opt.Changed != nil && !d.Now.Looked {
			if d.Changed, err = a.opt.Changed(r, d.Now.Attempt); err != nil {
				return "", err
			}
		}
	}
	return a.web.Form(r, "work", d)
}

// Tries returns the words of the link to the work on each exercise, as "Try it" or "Solved". It is nil for a visitor.
func (a *Web) Tries(r *http.Request, exercises ...ref.Ref) (map[ref.Ref]string, error) {
	v := viewer(r)
	if !v.SignedIn() {
		return nil, nil
	}
	states, err := a.s.States(r.Context(), v, exercises...)
	if err != nil {
		return nil, err
	}
	out := make(map[ref.Ref]string, len(exercises))
	for _, x := range exercises {
		words, err := a.web.Part(r, "try", states[x])
		if err != nil {
			return nil, err
		}
		out[x] = html.UnescapeString(string(words))
	}
	return out, nil
}

func (a *Web) do(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := form{Text: f.Get("text")}
	d.Version, _ = strconv.Atoi(f.Get("version")) // a broken number is no version of the text
	if d.Exercise, err = ref.Parse(f.Get("exercise")); err != nil {
		return errs.New(errs.NotFound, "there is no such exercise")
	}
	ctx, v := r.Context(), viewer(r)
	_, err = a.s.Do(ctx, v, d.Exercise, practice.Step{Text: &d.Text, Version: d.Version, Do: practice.Action(f.Get("do"))})
	if err == nil {
		return a.back(w, r, d.Exercise)
	}
	c, lost := a.card(ctx, d.Exercise)
	if lost != nil {
		return lost
	}
	x, lost := a.s.Exercise(ctx, d.Exercise)
	if lost != nil {
		return lost
	}
	list, lost := a.s.History(ctx, v, d.Exercise)
	if lost != nil {
		return lost
	}
	d.Ask, d.Solution = x.Hint, x.Solution
	if len(list) > 0 && list[0].Finished.IsZero() {
		d.Ask = x.Hint && !list[0].Hint
		if errs.KindOf(err) == errs.Conflict {
			// The page shows the other text, so the next step is about that one.
			d.Other, d.Version = &list[0].Text, list[0].Version
		}
	}
	return a.web.Fail(w, r, "try", tryData{c, &d}, err)
}

type tryData struct {
	ref.Card
	Form *form
}

func (a *Web) judge(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	t, err := a.s.Judge(r.Context(), viewer(r), x, practice.Verdict(f.Get("verdict")))
	if err != nil {
		return err
	}
	return a.back(w, r, t.Exercise)
}

// next is the address that leads to an exercise.
const next = "/practice/next"

// next leads to an exercise for the viewer. The address can name concepts with "about", and exercises that the viewer does not want now with "not".
func (a *Web) next(w http.ResponseWriter, r *http.Request) error {
	things := map[string][]ref.Ref{}
	for name, kind := range map[string]ref.Kind{"about": ref.Concept, "not": ref.Exercise} {
		for _, text := range r.URL.Query()[name] {
			if x, err := ref.Parse(text); err == nil && x.Kind == kind && len(things[name]) < mostNamed {
				things[name] = append(things[name], x)
			}
		}
	}
	to, err := a.opt.Next(r, things["about"], things["not"])
	if err != nil {
		return err
	}
	if to == "" {
		return a.lists(w, r, true)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}

// mostNamed is how many things of one kind the address of the next exercise can name.
const mostNamed = 10

// line is an attempt on a list.
type line struct {
	practice.Attempt
	Card  ref.Card
	Start string // the first words of the exercise, as HTML
}

type listData struct {
	Open, Again, Recent []line
	Next                id.ID
	Older               bool   // this is not the first page
	Give                string // the address that gives an exercise
	None                bool   // the viewer asked for an exercise, and there is none
}

func (a *Web) list(w http.ResponseWriter, r *http.Request) error { return a.lists(w, r, false) }

func (a *Web) lists(w http.ResponseWriter, r *http.Request, none bool) error {
	ctx, v, d := r.Context(), viewer(r), listData{Older: r.URL.Query().Has("before"), None: none}
	if a.opt.Next != nil && !d.Older {
		d.Give = next
	}
	before, err := id.Parse(r.URL.Query().Get("before"))
	if d.Older && err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	recent, err := a.s.Recent(ctx, v, before)
	if err != nil {
		return err
	}
	var open, again []practice.Attempt
	if !d.Older {
		if open, err = a.s.Open(ctx, v); err != nil {
			return err
		}
		if again, err = a.s.Again(ctx, v); err != nil {
			return err
		}
	}
	d.Next = recent.Next
	var refs []ref.Ref
	for _, list := range [][]practice.Attempt{open, again, recent.Attempts} {
		for _, x := range list {
			refs = append(refs, x.Exercise)
		}
	}
	cards, err := a.cards(ctx, refs...)
	if err != nil {
		return err
	}
	var starts map[ref.Ref]string
	if a.opt.Starts != nil && len(refs) > 0 {
		if starts, err = a.opt.Starts(ctx, refs, a.u.Lang(r)); err != nil {
			return err
		}
	}
	for _, x := range []struct {
		from []practice.Attempt
		to   *[]line
	}{{open, &d.Open}, {again, &d.Again}, {recent.Attempts, &d.Recent}} {
		for _, t := range x.from {
			if x.to == &d.Recent && t.Ended.IsZero() {
				continue // it is on the first list
			}
			*x.to = append(*x.to, line{t, cards[t.Exercise], starts[t.Exercise]})
		}
	}
	return a.web.Show(w, r, "practice", d)
}

func (a *Web) one(r *http.Request) (practice.Attempt, error) {
	x, err := number(r)
	if err != nil {
		return practice.Attempt{}, err
	}
	return a.s.Get(r.Context(), viewer(r), x)
}

func (a *Web) sure(w http.ResponseWriter, r *http.Request) error {
	t, err := a.one(r)
	if err != nil {
		return err
	}
	cards, err := a.cards(r.Context(), t.Exercise)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "delete", line{Attempt: t, Card: cards[t.Exercise]})
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	t, err := a.one(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), t.ID); err != nil {
		return err
	}
	http.Redirect(w, r, "/practice", http.StatusSeeOther)
	return nil
}
