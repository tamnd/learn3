// Package roomweb has the page of the study room of a group, and a small clock for the bar of every other page.
//
// People learn on other pages than the one of the room: they read a section or go through their cards. So the browser of a person in a room has a cookie with the room and with what the person does. Each page that it opens then has the clock, and says that the person is still there.
package roomweb

import (
	"embed"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/room"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// URL returns the page of the study room of a group.
func URL(group id.ID) string { return "/groups/" + group.String() + "/study" }

// cookie is the name of the cookie with the room of a person and the word for what they do there.
const cookie = "study"

const messages = 20 // in the break

// Options connects the pages with other features.
type Options struct {
	// Doings are the words that a person can choose, in this order. The default is all of them.
	Doings []string

	// Go returns the address where a person does what they chose. Without it, the person stays on the page of the room.
	Go func(r *http.Request, group id.ID, doing string) (string, error)

	// Talk returns the last n messages of the chat of a group with a small form, or nothing when the viewer has no chat there. Without messages it has only the form. Back is the page that opens after a message.
	Talk func(r *http.Request, group id.ID, n int, back string) (template.HTML, error)

	// Insecure lets a browser send the cookie without TLS, for a site on the computer of a person.
	Insecure bool
}

// Web is the feature with the pages.
type Web struct {
	s   *room.Service
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *room.Service, u *ui.UI, opt Options) (*Web, error) {
	if len(opt.Doings) == 0 {
		opt.Doings = room.Doings()
	}
	web, err := u.Web("room", files)
	if err != nil {
		return nil, err
	}
	for _, d := range room.Doings() {
		if err := web.Need("do_"+d, "does_"+d); err != nil {
			return nil, err
		}
	}
	return &Web{s, web, opt}, nil
}

// Name returns "room.web".
func (a *Web) Name() string { return "room.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member := httpx.Member()
	m.Page("GET /groups/{id}/study", a.page, member)
	m.Page("POST /groups/{id}/study", a.start, member)
	m.Page("POST /study/{id}/join", a.join, member)
	m.Page("POST /study/{id}/do", a.do, member)
	m.Page("POST /study/{id}/here", a.here, member)
	m.Page("POST /study/{id}/leave", a.leave, member)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

func number(r *http.Request) (id.ID, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// keep writes the cookie. With the room 0 it takes the cookie away.
func (a *Web) keep(w http.ResponseWriter, x id.ID, doing string) {
	c := &http.Cookie{Name: cookie, Path: "/", MaxAge: -1, Secure: !a.opt.Insecure, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if x != 0 {
		c.Value, c.MaxAge = x.String()+"."+doing, int(room.Life/time.Second)
	}
	http.SetCookie(w, c)
}

// kept reads the cookie. A person without a room has the id 0.
func kept(r *http.Request) (id.ID, string) {
	c, err := r.Cookie(cookie)
	if err != nil {
		return 0, ""
	}
	text, doing, _ := strings.Cut(c.Value, ".")
	x, err := id.Parse(text)
	if err != nil || !slices.Contains(room.Doings(), doing) {
		return 0, ""
	}
	return x, doing
}

// gone reports whether an error says that a room is over, or that the viewer does not see it any more.
func gone(err error) bool {
	k := errs.KindOf(err)
	return err != nil && (k == errs.NotFound || k == errs.Conflict || k == errs.Denied || k == errs.SignIn)
}

// clock is what the script and the drawing of a clock need.
type clock struct {
	Room       id.ID
	Work, Rest int
	Pause      bool // the break
	Ends       int64
	Until      string // the hour of the end for the viewer, as "14:32"
	Minutes    int    // that are left, and at least 1
	Part       string // how much of the circle is left, in percent
	Began, Now int64  // in milliseconds
}

func (a *Web) clock(r *http.Request, x room.Room) clock {
	now := a.s.Now()
	p := x.At(now)
	left := p.Ends.Sub(now)
	return clock{
		Room: x.ID, Work: x.Work, Rest: x.Rest, Pause: p.Rest, Ends: p.Ends.UnixMilli(), Until: p.Ends.In(viewer(r).Location()).Format("15:04"),
		Minutes: int(math.Ceil(left.Minutes())), Part: strconv.FormatFloat(100*float64(left)/float64(p.Ends.Sub(p.Starts)), 'f', 1, 64),
		Began: x.Began.UnixMilli(), Now: now.UnixMilli(),
	}
}

// over is a room of the past.
type over struct {
	room.Room
	Minutes int
}

type draft struct {
	Clock               string // "25-5", "50-10" or "own"
	Work, Rest, Address string
}

type data struct {
	Group  ref.Card
	Room   *room.Room // the one that is open
	Clock  clock
	In     bool   // the viewer is in it
	Doing  string // and does this
	Doings []string
	Talk   template.HTML
	Left   *over // the room that the viewer left a moment ago
	Past   []over
	Draft  draft
}

// PartOf returns the page of the group.
func (d data) PartOf() string { return d.Group.URL }

// Who is the text with the people in the room and what they do. It changes when one of them does.
func (d data) Who() string {
	var b strings.Builder
	if d.Room != nil {
		for _, g := range d.Room.People {
			b.WriteString(g.Person.ID.String() + g.Doing + " ")
		}
	}
	return b.String()
}

func ended(x room.Room, now time.Time) over {
	if x.Ended.IsZero() {
		x.Ended = now
	}
	return over{x, x.Minutes()}
}

func (a *Web) data(r *http.Request) (d data, err error) {
	group, err := number(r)
	if err != nil {
		return d, err
	}
	ctx, v := r.Context(), viewer(r)
	past, card, err := a.s.Past(ctx, v, group)
	if err != nil {
		return d, err
	}
	d = data{Group: card, Doings: a.opt.Doings, Draft: draft{Clock: "25-5"}}
	for _, x := range past {
		d.Past = append(d.Past, ended(x, x.Ended))
	}
	x, open, err := a.s.Open(ctx, v, group)
	if err != nil {
		return d, err
	}
	if mine, doing := kept(r); open && mine == x.ID {
		switch y, err := a.s.Stay(ctx, v, x.ID, doing); {
		case err == nil:
			x, d.In, d.Doing = y, true, doing
		case !gone(err):
			return d, err
		default:
			open = false
		}
	}
	if open {
		d.Room, d.Clock = &x, a.clock(r, x)
	}
	return d, nil
}

func (a *Web) page(w http.ResponseWriter, r *http.Request) error {
	d, err := a.data(r)
	if err != nil {
		return err
	}
	ctx, v, group := r.Context(), viewer(r), d.Group
	space, _ := group.Ref.ID()
	if text := r.URL.Query().Get("left"); text != "" && !d.In {
		last, _ := id.Parse(text) // no room has the id 0
		x, err := a.s.Get(ctx, v, last)
		if err == nil && x.Group.Ref == group.Ref {
			y := ended(x, a.s.Now())
			d.Left = &y
		} else if err != nil && !gone(err) {
			return err
		}
	}
	if a.opt.Talk != nil {
		switch {
		case d.In && d.Clock.Pause:
			d.Talk, err = a.opt.Talk(r, space, messages, URL(space)+"#talk")
		case d.Left != nil:
			d.Talk, err = a.opt.Talk(r, space, 0, URL(space))
		}
		if err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "study", d)
}

func (a *Web) start(w http.ResponseWriter, r *http.Request) error {
	group, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	sent := draft{f.Get("clock"), f.Get("work"), f.Get("rest"), strings.TrimSpace(f.Get("address"))}
	d := room.Draft{Address: sent.Address}
	if sent.Clock == "own" {
		// A field that has no number is as one with a number that is not possible.
		if d.Work, err = strconv.Atoi(sent.Work); err != nil || d.Work == 0 {
			d.Work = -1
		}
		if d.Rest, err = strconv.Atoi(sent.Rest); err != nil || d.Rest == 0 {
			d.Rest = -1
		}
	} else if _, err := fmt.Sscanf(sent.Clock, "%d-%d", &d.Work, &d.Rest); err != nil {
		sent.Clock = "25-5"
	}
	x, err := a.s.Start(r.Context(), viewer(r), group, d)
	if err != nil {
		p, broken := a.data(r)
		if broken != nil {
			return broken
		}
		p.Draft = sent
		return a.web.Fail(w, r, "study", p, err)
	}
	return a.enter(w, r, x.ID, room.Read)
}

// enter brings a person into a room and shows its page.
func (a *Web) enter(w http.ResponseWriter, r *http.Request, x id.ID, doing string) error {
	y, err := a.s.Stay(r.Context(), viewer(r), x, doing)
	if err != nil {
		return err
	}
	a.keep(w, x, doing)
	return to(w, r, y.Group.URL+"/study")
}

func (a *Web) join(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	return a.enter(w, r, x, room.Read)
}

func (a *Web) do(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	y, err := a.s.Stay(r.Context(), viewer(r), x, f.Get("doing"))
	if err != nil {
		return err
	}
	a.keep(w, x, f.Get("doing"))
	address := ""
	if a.opt.Go != nil {
		group, _ := y.Group.Ref.ID()
		if address, err = a.opt.Go(r, group, f.Get("doing")); err != nil {
			return err
		}
	}
	if address == "" {
		address = y.Group.URL + "/study"
	}
	return to(w, r, address)
}

// here hears from the script that a page is still open. What the person does is in the cookie, so that two pages of one person say the same.
func (a *Web) here(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	mine, doing := kept(r)
	if mine != x {
		return errs.New(errs.Conflict, "you are not in this study room")
	}
	if _, err := a.s.Stay(r.Context(), viewer(r), x, doing); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *Web) leave(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	y, err := a.s.Leave(r.Context(), viewer(r), x)
	if err != nil {
		return err
	}
	a.keep(w, 0, "")
	return to(w, r, y.Group.URL+"/study?left="+x.String())
}

// Bar returns the small clock for a page, or nothing for a person who is in no room. It also says that the person is still there.
func (a *Web) Bar(r *http.Request) (template.HTML, error) {
	x, doing := kept(r)
	if x == 0 || !viewer(r).SignedIn() {
		return "", nil
	}
	y, err := a.s.Stay(r.Context(), viewer(r), x, doing)
	if gone(err) {
		return "", nil
	}
	if err != nil || r.URL.Path == y.Group.URL+"/study" {
		return "", err
	}
	return a.web.Part(r, "bar", data{Group: y.Group, Room: &y, Clock: a.clock(r, y)})
}

// Now returns a line with the people who learn in a group at this moment, or nothing. It is for a list of groups.
func (a *Web) Now(r *http.Request, group id.ID) (template.HTML, error) {
	x, open, err := a.s.Open(r.Context(), viewer(r), group)
	if err != nil || !open || len(x.People) == 0 {
		return "", err
	}
	mine, _ := kept(r)
	return a.web.Part(r, "now", data{Group: x.Group, Room: &x, Clock: a.clock(r, x), In: mine == x.ID})
}

// Line returns the line for the page of a group: who learns there now, or a button that opens a room.
func (a *Web) Line(r *http.Request, group id.ID) (template.HTML, error) {
	x, open, err := a.s.Open(r.Context(), viewer(r), group)
	if err != nil {
		return "", err
	}
	d := data{Group: x.Group, Draft: draft{Clock: "25-5"}}
	d.Group.URL = strings.TrimSuffix(URL(group), "/study")
	if open && len(x.People) > 0 {
		mine, _ := kept(r)
		d.Room, d.Clock, d.In = &x, a.clock(r, x), mine == x.ID
	}
	return a.web.Part(r, "line", d)
}
