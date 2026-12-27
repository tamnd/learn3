package postweb

import (
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/ui"
)

// ballot is a poll on a page.
type ballot struct {
	*post.Poll
	ID   id.ID
	Open bool   // the viewer can vote
	Sign bool   // the viewer can vote after a sign in
	Back string // the page and the place in it, for a browser without a script
}

// Ballot returns the poll of a post.
func (i item) Ballot() *ballot {
	if i.Poll == nil {
		return nil
	}
	return &ballot{i.Poll, i.ID, i.Member && !i.Poll.Results, !i.Member && !i.Poll.Ended, i.Back}
}

// Part returns the votes of a choice in percent.
func (b ballot) Part(c post.Choice) int {
	if b.Voters == 0 {
		return 0
	}
	return (c.Votes*200 + b.Voters) / (2 * b.Voters)
}

// Most says whether no other choice has more votes, after the end.
func (b ballot) Most(c post.Choice) bool {
	for _, o := range b.Choices {
		if o.Votes > c.Votes {
			return false
		}
	}
	return b.Ended && c.Votes > 0
}

// left is the time until the end in one unit.
type left struct {
	Unit string // the word: days_left, hours_left or minutes_left
	N    int
}

// Left returns how long the poll is open.
func (b ballot) Left() left {
	switch d := time.Until(b.Ends); {
	case d >= 23*time.Hour+30*time.Minute: // a new poll of one day has "1 day left", not "24 hours left"
		return left{"days_left", int((d + 12*time.Hour) / (24 * time.Hour))}
	case d >= time.Hour:
		return left{"hours_left", int((d + 30*time.Minute) / time.Hour)}
	default:
		return left{"minutes_left", max(1, int(d/time.Minute))}
	}
}

// question is the poll in the form.
type question struct {
	Choices []string
	Days    int
}

// The days that the form offers.
var days = []int{1, 3, 7}

// field is one choice in the form.
type field struct {
	N    int
	Text string
}

// Fields returns the choices with their numbers.
func (q question) Fields() []field {
	out := make([]field, len(q.Choices))
	for i, c := range q.Choices {
		out[i] = field{i + 1, c}
	}
	return out
}

// Offers returns the days that a person can choose.
func (question) Offers() []int { return days }

// Most is the largest number of characters in a choice.
func (question) Most() int { return post.MaxChoice }

func blankPoll() question { return question{Choices: make([]string, post.MaxChoices), Days: 3} }

// MayAsk says whether the post can have a poll.
func (d draft) MayAsk() bool {
	return d.Edit == nil && d.Reply == nil && d.Quote == nil && d.About.IsZero()
}

// ask reads the poll of the form. The fields are off when there is none, and then a browser does not send them.
func (d *draft) ask(f url.Values) {
	d.Poll = blankPoll()
	d.Asks = d.MayAsk() && f.Get("do") != "nopoll" && (f.Has("choice") || f.Get("do") == "poll")
	if !d.Asks {
		return
	}
	copy(d.Poll.Choices, f["choice"])
	if n, err := strconv.Atoi(f.Get("days")); err == nil {
		d.Poll.Days = n
	}
}

// question returns the poll without the empty fields.
func (d *draft) question() *post.Ask {
	if !d.Asks {
		return nil
	}
	out := &post.Ask{Days: d.Poll.Days}
	for _, c := range d.Poll.Choices {
		if strings.TrimSpace(c) != "" {
			out.Choices = append(out.Choices, c)
		}
	}
	return out
}

// vote takes a vote. The script of the page asks for the poll only.
func (a *Web) vote(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(f.Get("vote"))
	if err != nil {
		return errs.Field("choice", "this choice does not exist")
	}
	p, err := a.s.Vote(r.Context(), viewer(r), x, n)
	if err != nil {
		return err
	}
	i := a.item(r, p)
	i.Back = ui.Local(f.Get("back"), address(x))
	if r.Header.Get("X-Part") == "" {
		return to(w, r, i.Back)
	}
	html, err := a.web.Part(r, "poll", i.Ballot())
	if err != nil {
		return err
	}
	return part(w, html)
}

// part sends a piece of a page to the script.
func part(w http.ResponseWriter, html template.HTML) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, err := io.WriteString(w, string(html))
	return err
}
