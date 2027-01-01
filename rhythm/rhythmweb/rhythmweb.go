// Package rhythmweb shows the days on which a person worked, with the goal of the week and the pauses. It has no page of its own: Part gives it to the page of the progress.
package rhythmweb

import (
	"embed"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/rhythm"
	"github.com/tamnd/learn3/ui"
)

//go:embed assets pages words
var files embed.FS

// home is the page with the part.
const home = "/progress#days"

// Web is the feature with the part.
type Web struct {
	s   *rhythm.Service
	web *ui.Web
	opt Options
}

// Options has what the program can give.
type Options struct {
	// Share is the address where a person shares their last seven days. Without it, there is no link.
	Share string
}

// New reads the files of the part.
func New(s *rhythm.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("rhythm", files)
	if err != nil {
		return nil, err
	}
	return &Web{s, web, opt}, nil
}

// Name returns "rhythm.web".
func (a *Web) Name() string { return "rhythm.web" }

// Routes adds the forms.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("POST /rhythm/goal", a.goal, httpx.Member())
	m.Page("POST /rhythm/pause", a.pause, httpx.Member())
	m.Page("POST /rhythm/resume", a.resume, httpx.Member())
}

type part struct {
	rhythm.State
	Months  []month
	Squares []string // the classes of the squares, week by week
	Goals   []int
	Begins  time.Time // the Monday of this week, for a new pause
	Longest int
	Worked  int    // the days with work in the squares
	Share   string // the address to share the last seven days, or empty
}

// month is a name above the squares.
type month struct {
	Number int    // from 1
	Wide   string // the class for the number of its weeks
}

// Part returns the squares of the last weeks, and the forms for the goal and the pauses.
func (a *Web) Part(r *http.Request) (template.HTML, error) {
	s, err := a.s.Get(r.Context(), access.From(r.Context()))
	if err != nil {
		return "", err
	}
	d := part{State: s, Worked: len(s.Days), Longest: rhythm.MostPause, Begins: s.Today.Monday().Time()}
	for n := rhythm.LeastGoal; n <= rhythm.MostGoal; n++ {
		d.Goals = append(d.Goals, n)
	}
	if n := len(s.Days); n > 0 && slices.Max(s.Days) > s.Today-7 {
		d.Share = a.opt.Share
	}
	weeks := 0
	for week := s.Today.Monday() - 7*(rhythm.Weeks-1); week <= s.Today; week += 7 {
		// A week belongs to the month of its Thursday, as in a calendar with numbers for the weeks.
		number := int((week + 3).Time().Month())
		if n := len(d.Months); n == 0 || d.Months[n-1].Number != number {
			d.Months, weeks = append(d.Months, month{Number: number}), 0
		}
		weeks++
		d.Months[len(d.Months)-1].Wide = "w" + strconv.Itoa(weeks)
		for x := week; x < week+7; x++ {
			class := ""
			switch {
			case x > s.Today:
				class = "off"
			case slices.Contains(s.Days, x):
				class = "on"
			case rests(s.Pauses, x):
				class = "rest"
			}
			d.Squares = append(d.Squares, class)
		}
	}
	return a.web.Part(r, "days", d)
}

func rests(pauses []rhythm.Pause, x day.Day) bool {
	return slices.ContainsFunc(pauses, func(p rhythm.Pause) bool { return p.From <= x && x <= p.Until() })
}

func (a *Web) goal(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(f.Get("days")) // the service refuses 0
	return done(w, r)(a.s.SetGoal(r.Context(), access.From(r.Context()), n))
}

func (a *Web) pause(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	from, err := day.Parse(f.Get("from"))
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(f.Get("weeks"))
	return done(w, r)(a.s.Pause(r.Context(), access.From(r.Context()), from, n))
}

func (a *Web) resume(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	from, err := day.Parse(f.Get("from"))
	if err != nil {
		return errs.New(errs.NotFound, "there is no such pause")
	}
	return done(w, r)(a.s.Resume(r.Context(), access.From(r.Context()), from))
}

// done goes back to the page after a change.
func done(w http.ResponseWriter, r *http.Request) func(rhythm.State, error) error {
	return func(_ rhythm.State, err error) error {
		if err == nil {
			http.Redirect(w, r, home, http.StatusSeeOther)
		}
		return err
	}
}
