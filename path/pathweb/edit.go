package pathweb

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/ref"
)

type editData struct {
	one
	Lines []line
	Last  int // the place of the last step
}

func (a *Web) editData(r *http.Request) (d editData, err error) {
	p, err := a.change(r)
	if err != nil {
		return d, err
	}
	d = editData{one: p, Last: len(p.Steps) - 1}
	d.Lines, _, err = a.lines(r.Context(), p.Steps)
	return d, err
}

func (a *Web) editor(w http.ResponseWriter, r *http.Request) error {
	d, err := a.editData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "edit", d)
}

func find(p path.Path, step int) int {
	return slices.IndexFunc(p.Steps, func(k path.Step) bool { return k.ID == step })
}

// edit saves the names, and then the button moves one step. The order comes from the server, so an old page cannot lose a step.
func (a *Web) edit(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.editData(r)
	if err != nil {
		return err
	}
	c := path.Change{Title: new(f.Get("title")), Why: new(unix(f.Get("why"))), Version: number(f.Get("version"))}
	public := f.Get("public") != ""
	if d.Channel == 0 {
		c.Public = &public
	}
	next := d.Home()
	do, which, _ := strings.Cut(f.Get("do"), ":")
	if i := find(d.Path, number(which)); i >= 0 {
		steps := slices.Clone(d.Steps)
		at := i
		switch {
		case do == "up" && i > 0:
			at = i - 1
		case do == "down" && i < d.Last:
			at = i + 1
		}
		if do == "out" {
			steps = slices.Delete(steps, i, i+1)
			next = d.URL() + "/edit" + place(near(steps, i))
		} else {
			steps[i], steps[at] = steps[at], steps[i]
			next = d.URL() + "/edit" + place(d.Steps[i].ID)
		}
		c.Steps = &steps
	}
	if _, err := a.s.Change(r.Context(), viewer(r), d.ID, c); err != nil {
		d.Title, d.Why, d.Public = *c.Title, *c.Why, public
		return a.web.Fail(w, r, "edit", d, err)
	}
	return to(w, r, next)
}

// near is the number of the step that is at a place after another one left it.
func near(steps []path.Step, i int) int {
	if len(steps) == 0 {
		return 0
	}
	return steps[min(i, len(steps)-1)].ID
}

type addData struct {
	one
	Search bool
	Q      string
	Found  []choice
	Note   string
}

func (a *Web) addData(r *http.Request, q url.Values) (d addData, err error) {
	p, err := a.change(r)
	if err != nil {
		return d, err
	}
	d = addData{one: p, Search: a.opt.Search != nil, Q: strings.TrimSpace(q.Get("q")), Note: q.Get("note")}
	if !d.Search || d.Q == "" {
		return d, nil
	}
	cards, err := a.opt.Search(r.Context(), d.Q, found)
	for _, c := range cards {
		if len(path.Rules(c.Ref)) > 0 {
			d.Found = append(d.Found, choice{Card: c, In: slices.ContainsFunc(p.Steps, func(k path.Step) bool { return k.Ref == c.Ref })})
		}
	}
	return d, err
}

func (a *Web) adder(w http.ResponseWriter, r *http.Request) error {
	d, err := a.addData(r, r.URL.Query())
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "add", d)
}

// add puts a step at the end, and stays on the page for the next one.
func (a *Web) add(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.addData(r, f)
	if err != nil {
		return err
	}
	step := path.Step{Note: unix(d.Note)}
	if text := f.Get("ref"); text != "" {
		x, err := ref.Parse(text)
		if err != nil {
			return errPage
		}
		step = path.Step{Ref: x}
	}
	steps := append(slices.Clip(d.Steps), step)
	if _, err := a.s.Change(r.Context(), viewer(r), d.ID, path.Change{Steps: &steps, Version: d.Version}); err != nil {
		return a.web.Fail(w, r, "add", d, err)
	}
	next := d.URL() + "/add"
	if d.Q != "" {
		next += "?q=" + url.QueryEscape(d.Q)
	}
	return to(w, r, next)
}

type stepData struct {
	line
	Path  one
	Rules []path.Rule // empty when there is nothing to choose
	Place int         // from 1
}

// PartOf returns the page that the path belongs to.
func (d stepData) PartOf() string { return d.Path.PartOf() }

func (a *Web) stepData(r *http.Request) (d stepData, err error) {
	p, err := a.change(r)
	if err != nil {
		return d, err
	}
	i := find(p.Path, number(r.PathValue("step")))
	if i < 0 {
		return d, errPage
	}
	lines, _, err := a.lines(r.Context(), p.Steps[i:i+1])
	if err != nil {
		return d, err
	}
	d = stepData{line: lines[0], Path: p, Place: i + 1}
	if !d.Ref.IsZero() {
		if rules := path.Rules(d.Ref); len(rules) > 1 {
			d.Rules = rules
		}
	}
	return d, nil
}

func (a *Web) stepPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.stepData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "step", d)
}

// step saves the words, the day, the rule and the place of one step.
func (a *Web) step(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.stepData(r)
	if err != nil {
		return err
	}
	d.Note, d.Due = unix(f.Get("note")), path.Date(f.Get("due"))
	if len(d.Rules) > 0 {
		d.Rule = path.Rule(f.Get("rule"))
	}
	steps := slices.Delete(slices.Clone(d.Path.Steps), d.Place-1, d.Place)
	if n, err := strconv.Atoi(f.Get("place")); err == nil {
		d.Place = min(max(n, 1), len(steps)+1)
	}
	steps = slices.Insert(steps, d.Place-1, d.Step)
	if _, err := a.s.Change(r.Context(), viewer(r), d.Path.ID, path.Change{Steps: &steps, Version: number(f.Get("version"))}); err != nil {
		return a.web.Fail(w, r, "step", d, err)
	}
	return to(w, r, d.Path.URL()+"/edit"+place(d.ID))
}
