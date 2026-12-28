package pathweb

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/ref"
)

// found is how many results a search shows.
const found = 12

// goal is one goal on the page for a new path.
type goal struct {
	ref.Card
	Out string // the address of the page without it
}

type choice struct {
	ref.Card
	Goal string // the address of the page with it as a goal
	In   bool   // the path has it already
}

type newData struct {
	Channel *path.Channel // the new path is the plan of this channel

	Search bool // the page has a field that finds goals
	Q      string
	Found  []choice

	Goals  []goal
	Book   bool // one of the goals is a book
	Before bool
	Way    path.Way
	Groups []group
	Check  string // the address of the check, or empty

	Title, Why string
}

func query(before bool, channel id.ID, goals ...ref.Ref) url.Values {
	q := url.Values{}
	for _, g := range goals {
		q.Add("goal", g.String())
	}
	if before {
		q.Set("before", "true")
	}
	if channel != 0 {
		q.Set("channel", channel.String())
	}
	return q
}

// address returns a page for some goals.
func address(page string, before bool, channel id.ID, goals ...ref.Ref) string {
	q := query(before, channel, goals...)
	if len(q) == 0 {
		return page
	}
	return page + "?" + q.Encode()
}

// PartOf returns the page of the group for a plan, and the list of the paths for all others.
func (d newData) PartOf() string {
	if d.Channel != nil {
		return d.Channel.Above.URL
	}
	return "/paths"
}

// Back returns the page of the channel.
func (d newData) Back() string { return path.PlanURL(d.Channel.ID) }

// with returns the page with other goals.
func (d newData) with(goals ...ref.Ref) string {
	var channel id.ID
	if d.Channel != nil {
		channel = d.Channel.ID
	}
	return address("/paths/new", d.Before, channel, goals...)
}

// proposal makes the page for the goals in q, which are the parameters of an address or the fields of the form.
func (a *Web) proposal(r *http.Request, q url.Values) (d newData, err error) {
	ctx := r.Context()
	goals, err := refs(q, "goal")
	if err != nil {
		return d, err
	}
	d = newData{Search: a.opt.Search != nil, Q: strings.TrimSpace(q.Get("q")), Before: q.Get("before") != "", Title: q.Get("title"), Why: q.Get("why")}
	v := viewer(r)
	if text := q.Get("channel"); text != "" {
		x, err := id.Parse(text)
		if err != nil {
			return d, errPage
		}
		c, err := a.s.Channel(ctx, v, x)
		if err == nil && !c.Rights.Edit {
			err = errPage
		}
		if err != nil {
			return d, err
		}
		// The steps are for all members, so what the person who makes the plan knows does not count.
		d.Channel, v = &c, access.Viewer{Lang: v.Lang}
	}
	if d.Search && d.Q != "" {
		cards, err := a.opt.Search(ctx, d.Q, found)
		if err != nil {
			return d, err
		}
		for _, c := range cards {
			// An exercise can be a step, and it is no goal.
			if c.Ref.Kind != ref.Exercise && !slices.Contains(goals, c.Ref) {
				d.Found = append(d.Found, choice{Card: c, Goal: d.with(append(slices.Clip(goals), c.Ref)...)})
			}
		}
	}
	if len(goals) == 0 {
		return d, nil
	}
	if d.Way, err = a.s.Way(ctx, v, d.Before, goals...); err != nil {
		return d, err
	}
	goals = d.Way.Goals
	cards, err := a.opt.Cards(ctx, goals)
	if err != nil {
		return d, err
	}
	var titles []string
	for i, g := range goals {
		d.Goals = append(d.Goals, goal{cards[g], d.with(slices.Delete(slices.Clone(goals), i, i+1)...)})
		d.Book = d.Book || g.Kind == ref.Volume
		titles = append(titles, cards[g].Heading())
	}
	if d.Title == "" {
		d.Title = cut(strings.Join(titles, ", "), path.MaxTitle)
	}
	if a.opt.Ask != nil && d.Channel == nil {
		d.Check = address("/paths/check", d.Before, 0, goals...)
	}
	lines, places, err := a.lines(ctx, d.Way.Steps)
	d.Groups = groups(lines, places, 0)
	return d, err
}

func cut(text string, most int) string {
	if c := []rune(text); len(c) > most {
		return strings.TrimSpace(string(c[:most-1])) + "…"
	}
	return text
}

func (a *Web) new(w http.ResponseWriter, r *http.Request) error {
	d, err := a.proposal(r, r.URL.Query())
	if err != nil {
		return a.web.Fail(w, r, "new", d, err)
	}
	return a.web.Show(w, r, "new", d)
}

// make stores the path of the form. The steps come from the goals again, so the form does not have to carry them.
func (a *Web) make(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.proposal(r, f)
	if err != nil {
		return a.web.Fail(w, r, "new", d, err)
	}
	c := path.Change{Title: new(f.Get("title")), Why: new(unix(f.Get("why")))}
	if len(d.Goals) > 0 {
		c.Goals, c.Steps = &d.Way.Goals, &d.Way.Steps
	}
	if d.Channel != nil {
		c.Channel = d.Channel.ID
	}
	p, err := a.s.Make(r.Context(), viewer(r), c)
	if err != nil {
		return a.web.Fail(w, r, "new", d, err)
	}
	if p.Size == 0 {
		return to(w, r, path.URL(p.ID)+"/add")
	}
	return to(w, r, one{p}.Home())
}

// unix gives a text from a form the line ends that the site uses.
func unix(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

// questions is the number of questions in one check. After that, the person looks at the path.
const questions = 20

type checkData struct {
	Goals    []ref.Ref
	No       []ref.Ref
	Before   bool
	Number   int // of the question
	Most     int
	Open     int
	Concept  ref.Card
	Exercise ref.Card
	Start    template.HTML // the first words of the exercise
	Stop     string        // the address of the path
}

// check asks one question about what the person knows. The address has the state of the check, and only the answers are stored.
func (a *Web) check(w http.ResponseWriter, r *http.Request) error {
	if a.opt.Ask == nil {
		return errPage
	}
	ctx, q := r.Context(), r.URL.Query()
	d := checkData{Before: q.Get("before") != "", Number: max(1, number(q.Get("n"))), Most: questions}
	var err error
	if d.Goals, err = refs(q, "goal"); err != nil {
		return err
	}
	if d.No, err = refs(q, "no"); err != nil {
		return err
	}
	d.Stop = address("/paths/new", d.Before, 0, d.Goals...)
	if len(d.Goals) == 0 || len(d.Goals) > path.MaxGoals || d.Number > questions {
		return to(w, r, d.Stop)
	}
	ask, err := a.opt.Ask(ctx, viewer(r), d.Goals, d.No)
	if err != nil {
		return err
	}
	if ask.Concept.IsZero() {
		return to(w, r, d.Stop)
	}
	things := []ref.Ref{ask.Concept}
	if !ask.Exercise.IsZero() {
		things = append(things, ask.Exercise)
	}
	cards, err := a.opt.Cards(ctx, things)
	if err != nil {
		return err
	}
	d.Open, d.Concept, d.Exercise = ask.Open, cards[ask.Concept], cards[ask.Exercise]
	if a.opt.Starts != nil && !ask.Exercise.IsZero() {
		starts, err := a.opt.Starts(ctx, []ref.Ref{ask.Exercise}, a.u.Lang(r))
		if err != nil {
			return err
		}
		d.Start = template.HTML(starts[ask.Exercise]) //nolint:gosec // it is the HTML of a book
	}
	if d.Exercise.URL != "" && a.opt.Page != nil {
		d.Exercise.URL = a.opt.Page(ask.Exercise)
	}
	return a.web.Show(w, r, "check", d)
}

func (a *Web) answer(w http.ResponseWriter, r *http.Request) error {
	if a.opt.Ask == nil {
		return errPage
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	goals, err := refs(f, "goal")
	if err != nil {
		return err
	}
	no, err := refs(f, "no")
	if err != nil {
		return err
	}
	concept, err := ref.Parse(f.Get("concept"))
	if err != nil {
		return errPage
	}
	say := f.Get("answer")
	if say == "can" || say == "seen" {
		if err := a.opt.Say(r.Context(), viewer(r), concept, say == "can"); err != nil {
			return err
		}
	}
	if say != "can" {
		no = append(no, concept)
	}
	q := query(f.Get("before") != "", 0, goals...)
	for _, x := range no {
		q.Add("no", x.String())
	}
	q.Set("n", strconv.Itoa(number(f.Get("n"))+1))
	return to(w, r, "/paths/check?"+q.Encode())
}
