package pathweb

import (
	"html/template"
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/path"
)

// planData is the page of a channel with the plan of a group.
type planData struct {
	path.Channel
	Aside string // the page about the channel, or empty
	Plan  *shown // nil when there is no plan yet
	Week  []line // the steps for this week, and the late ones
	New   string // the address of the form for a new plan
	Own   []path.Path
	Path  string // the own path that the viewer chose

	Meetings string // the page with the meetings, or empty
	Next     template.HTML
}

// PartOf returns the page of the group.
func (d planData) PartOf() string { return d.Above.URL }

// URL returns the page itself.
func (d planData) URL() string { return path.PlanURL(d.ID) }

func (a *Web) planData(r *http.Request) (d planData, err error) {
	x, err := id.Parse(r.PathValue("channel"))
	if err != nil {
		return d, errPage
	}
	ctx, v := r.Context(), viewer(r)
	c, p, err := a.s.Plan(ctx, v, x)
	if err != nil {
		return d, err
	}
	d.Channel = c
	if a.opt.Aside != nil {
		d.Aside = a.opt.Aside(x)
	}
	if a.opt.Meetings != nil {
		d.Meetings = a.opt.Meetings(x)
	}
	if a.opt.Next != nil {
		if d.Next, err = a.opt.Next(r, x); err != nil {
			return d, err
		}
	}
	if p == nil {
		if !c.Rights.Edit || !v.SignedIn() {
			return d, nil
		}
		d.New = address("/paths/new", false, x)
		d.Own, err = a.s.Mine(ctx, v)
		d.Own = slices.DeleteFunc(d.Own, func(p path.Path) bool { return p.Size == 0 })
		return d, err
	}
	s, err := a.shown(r, *p)
	if err != nil {
		return d, err
	}
	d.Plan = &s
	if d.Week, _, err = a.lines(ctx, a.s.Week(*p)); err != nil {
		return d, err
	}
	// While a step of this week is open, the page does not name another one as the next.
	if slices.ContainsFunc(d.Week, func(l line) bool { return !l.Done }) {
		s.Go = nil
	}
	return d, nil
}

func (a *Web) plan(w http.ResponseWriter, r *http.Request) error {
	d, err := a.planData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "plan", d)
}

// use makes a plan from an own path of the viewer.
func (a *Web) use(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.planData(r)
	if err != nil {
		return err
	}
	d.Path = f.Get("path")
	x, err := id.Parse(d.Path)
	if err != nil {
		return errPage
	}
	if _, err := a.s.Take(r.Context(), viewer(r), x, d.ID); err != nil {
		return a.web.Fail(w, r, "plan", d, err)
	}
	return to(w, r, d.URL())
}

type daysData struct {
	one
	First     path.Date
	Few, From int  // From is a place, from 1
	Dated     bool // some step has a day already
}

func (a *Web) daysData(r *http.Request) (d daysData, err error) {
	p, err := a.change(r)
	if err != nil {
		return d, err
	}
	dated := func(k path.Step) bool { return k.Due != "" }
	return daysData{one: p, First: a.s.Monday(), Few: 5, From: 1, Dated: slices.ContainsFunc(p.Steps, dated)}, nil
}

func (a *Web) daysPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.daysData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "days", d)
}

// days gives a day to each step from a place on, or takes all days out.
func (a *Web) days(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.daysData(r)
	if err != nil {
		return err
	}
	var steps []path.Step
	if f.Get("do") == "clear" {
		steps = slices.Clone(d.Steps)
		for i := range steps {
			steps[i].Due = ""
		}
	} else {
		d.First = path.Date(strings.TrimSpace(f.Get("first")))
		d.Few, d.From = min(max(number(f.Get("few")), 1), path.MaxSteps), min(max(number(f.Get("from")), 1), max(d.Size, 1))
		if d.First.Time().IsZero() {
			return a.web.Fail(w, r, "days", d, errs.Field("first", "write the day as 2027-03-01"))
		}
		steps = path.Spread(d.Steps, d.From-1, d.Few, d.First)
	}
	if _, err := a.s.Change(r.Context(), viewer(r), d.ID, path.Change{Steps: &steps, Version: number(f.Get("version"))}); err != nil {
		return a.web.Fail(w, r, "days", d, err)
	}
	return to(w, r, d.Home())
}
