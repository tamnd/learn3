// Package meetweb has the pages of the meetings of groups, and the calendar files.
package meetweb

import (
	"cmp"
	"embed"
	"html/template"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/meet"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Page is the page with the next meetings in all groups of a person.
const Page = "/meetings"

// URL returns the page with the meetings of a channel.
func URL(channel id.ID) string { return "/plan/" + channel.String() + "/meetings" }

// Options connects the pages with other features.
type Options struct {
	// URL is the address of the site, as "https://learn.example.org". It is in the calendar files. When it is empty, they have the address that the browser used.
	URL string

	// Home returns the page of a channel. Without it, the pages have only a link to the group.
	Home func(channel id.ID) string

	// Now is the clock. The default is time.Now.
	Now func() time.Time
}

// Web is the feature with the pages.
type Web struct {
	s   *meet.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *meet.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	web, err := u.Web("meet", files, ui.Link{URL: Page, Word: "meetings", Icon: "meetings", Order: 28, Menu: true, Member: true})
	if err != nil {
		return nil, err
	}
	for day := time.Sunday; day <= time.Saturday; day++ {
		if err := web.Need("weekday_" + day.String()); err != nil {
			return nil, err
		}
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "meet.web".
func (a *Web) Name() string { return "meet.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member := httpx.Member()
	m.Page("GET /meetings", a.mine, member)
	m.Page("POST /meetings/calendar", a.newCalendar, member)
	m.Page("POST /meetings/calendar/stop", a.stopCalendar, member)
	m.Page("GET /calendar/{secret}/learn3.ics", a.calendar)
	m.Page("GET /plan/{channel}/meetings", a.channel)
	m.Page("GET /plan/{channel}/meetings/new", a.newPage, member)
	m.Page("POST /plan/{channel}/meetings", a.create, member)
	m.Page("GET /meetings/{id}", a.one)
	m.Page("GET /meetings/{id}/meeting.ics", a.file)
	m.Page("POST /meetings/{id}/come", a.come, member)
	m.Page("GET /meetings/{id}/edit", a.editPage, member)
	m.Page("POST /meetings/{id}/edit", a.edit, member)
	m.Page("GET /meetings/{id}/delete", a.deletePage, member)
	m.Page("POST /meetings/{id}/delete", a.delete, member)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// number reads an id in the address. A broken one is a page that does not exist.
func number(r *http.Request, name string) (id.ID, error) {
	x, err := id.Parse(r.PathValue(name))
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// part is a page of the group of a channel.
type part struct {
	Channel meet.Channel
	Home    string // the page of the channel, or empty
}

// PartOf returns the page of the group.
func (p part) PartOf() string { return p.Channel.Group.URL }

// All returns the page with the meetings of the channel.
func (p part) All() string { return URL(p.Channel.ID) }

func (a *Web) part(c meet.Channel) part {
	p := part{Channel: c}
	if a.opt.Home != nil {
		p.Home = a.opt.Home(c.ID)
	}
	return p
}

type mineData struct {
	List   []meet.Meeting
	Made   time.Time    // when the person made the address of their calendar, or zero
	New    string       // the address, when they made it now. No other page has it
	Webcal template.URL // the same address, which opens the calendar program
}

func (a *Web) mineData(r *http.Request) (d mineData, err error) {
	if d.List, err = a.s.Mine(r.Context(), viewer(r)); err != nil {
		return d, err
	}
	d.Made, err = a.s.CalendarMade(r.Context(), viewer(r))
	return d, err
}

func (a *Web) mine(w http.ResponseWriter, r *http.Request) error {
	d, err := a.mineData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "mine", d)
}

func (a *Web) newCalendar(w http.ResponseWriter, r *http.Request) error {
	secret, wrong := a.s.NewCalendar(r.Context(), viewer(r))
	d, err := a.mineData(r)
	if err != nil {
		return err
	}
	if wrong != nil {
		return a.web.Fail(w, r, "mine", d, wrong)
	}
	// This answer is not a redirect, because the secret must not be in an address of the history or in the database.
	d.New = httpx.Site(r, a.opt.URL) + "/calendar/" + secret + "/learn3.ics"
	if _, rest, ok := strings.Cut(d.New, "://"); ok {
		d.Webcal = template.URL("webcal://" + rest) //nolint:gosec // the address is the one of the site, and the secret has only letters and digits
	}
	return a.web.Show(w, r, "mine", d)
}

func (a *Web) stopCalendar(w http.ResponseWriter, r *http.Request) error {
	if err := a.s.StopCalendar(r.Context(), viewer(r)); err != nil {
		return err
	}
	return to(w, r, Page+"?done=stop")
}

// calendar sends the meetings of the person who has the secret. A calendar program asks for it again and again, without a sign-in.
func (a *Web) calendar(w http.ResponseWriter, r *http.Request) error {
	list, err := a.s.ByCalendar(r.Context(), r.PathValue("secret"))
	if err != nil {
		return err
	}
	return a.send(w, r, "inline", a.u.Site(), "learn3.ics", list...)
}

func (a *Web) file(w http.ResponseWriter, r *http.Request) error {
	m, _, err := a.meeting(r)
	if err != nil {
		return err
	}
	return a.send(w, r, "attachment", a.u.Site(), "meeting.ics", m)
}

func (a *Web) send(w http.ResponseWriter, r *http.Request, how, name, file string, list ...meet.Meeting) error {
	h := w.Header()
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Content-Disposition", mime.FormatMediaType(how, map[string]string{"filename": file}))
	h.Set("Cache-Control", "private, no-cache")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	_, err := w.Write(meet.Write(httpx.Site(r, a.opt.URL), name, list))
	return err
}

type channelData struct {
	part
	Next, Past []meet.Meeting
	Before     bool   // the page is not the first one
	Older      string // the address of the next page, or empty
}

func (a *Web) channel(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r, "channel")
	if err != nil {
		return err
	}
	before, _ := id.Parse(r.URL.Query().Get("before")) // a broken one is the first page
	c, past, more, err := a.s.Past(r.Context(), viewer(r), x, before)
	if err != nil {
		return err
	}
	d := channelData{part: a.part(c), Past: past, Before: before != 0}
	if more {
		d.Older = d.All() + "?before=" + past[len(past)-1].ID.String()
	}
	if !d.Before {
		if _, d.Next, err = a.s.Next(r.Context(), viewer(r), x); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "channel", d)
}

type oneData struct {
	part
	meet.Meeting
	Coming coming
}

// On returns the channel of the meeting.
func (d oneData) On() meet.Channel { return d.part.Channel }

func (a *Web) meeting(r *http.Request) (meet.Meeting, meet.Channel, error) {
	x, err := number(r, "id")
	if err != nil {
		return meet.Meeting{}, meet.Channel{}, err
	}
	return a.s.Get(r.Context(), viewer(r), x)
}

func (a *Web) one(w http.ResponseWriter, r *http.Request) error {
	m, c, err := a.meeting(r)
	if err != nil {
		return err
	}
	d := oneData{part: a.part(c), Meeting: m}
	if d.Coming, err = a.coming(r, m, c); err != nil {
		return err
	}
	return a.web.Show(w, r, "meeting", d)
}

// coming is who comes to a meeting, and the button of the viewer.
type coming struct {
	meet.Coming
	Faces ui.Faces
	URL   string // where the button goes
	Back  string // the page with the button
	Asks  bool   // the viewer can say that they come
}

func (a *Web) coming(r *http.Request, m meet.Meeting, c meet.Channel) (out coming, err error) {
	if !c.Rights.Come {
		return out, nil
	}
	out.URL, out.Back, out.Asks = m.URL()+"/come", r.URL.Path, m.Ends.After(a.opt.Now())
	if out.Coming, err = a.s.Coming(r.Context(), viewer(r), m.ID); err != nil {
		return out, err
	}
	for _, p := range out.People {
		out.Faces.Add(p)
	}
	return out, nil
}

func (a *Web) come(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	x, err := number(r, "id")
	if err != nil {
		return err
	}
	if err := a.s.Come(r.Context(), viewer(r), x, f.Get("come") == "yes"); err != nil {
		return err
	}
	return to(w, r, ui.Local(f.Get("back"), meet.URL(x)))
}

// form has the fields as the person wrote them.
type form struct {
	part
	URL     string // where the form goes
	Back    string
	Edit    bool // of a meeting that exists
	Guess   bool // the time zone is not known yet, so the script takes the one of the browser
	Title   string
	Starts  string
	Zone    string
	Minutes string
	Place   string
	Note    string
	Weeks   string
	Version string
	Series  bool
}

func (d *form) read(f url.Values) {
	d.Title, d.Starts, d.Zone, d.Minutes, d.Place, d.Note, d.Weeks, d.Version, d.Guess = f.Get("title"), f.Get("starts"), strings.TrimSpace(f.Get("zone")), f.Get("minutes"), f.Get("place"), f.Get("note"), f.Get("weeks"), f.Get("version"), false
}

// when reads the hour of the form. Some browsers send the seconds too.
func (d *form) when() (time.Time, error) {
	return meet.At(d.Starts[:min(len(d.Starts), len(meet.Clock))], cmp.Or(d.Zone, "UTC"))
}

// count reads a number from a field. A broken one is wrong for the service too.
func count(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n == 0 {
		return -1
	}
	return n
}

// making returns the form for a new meeting. It has the time zone of the meeting before.
func (a *Web) making(r *http.Request) (d form, err error) {
	x, err := number(r, "channel")
	if err != nil {
		return d, err
	}
	c, list, err := a.s.Next(r.Context(), viewer(r), x)
	if err == nil && len(list) == 0 {
		_, list, _, err = a.s.Past(r.Context(), viewer(r), x, 0)
	}
	if err != nil {
		return d, err
	}
	d = form{part: a.part(c), URL: URL(x), Back: URL(x), Zone: "UTC", Guess: true, Minutes: "60", Weeks: "1"}
	if len(list) > 0 {
		d.Zone, d.Guess = list[0].Zone, false
	}
	return d, nil
}

func (a *Web) newPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.making(r)
	if err != nil {
		return err
	}
	if !d.Channel.Rights.Edit {
		return to(w, r, d.All())
	}
	return a.web.Show(w, r, "form", d)
}

func (a *Web) create(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.making(r)
	if err != nil {
		return err
	}
	d.read(f)
	start, err := d.when()
	if err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	list, err := a.s.Make(r.Context(), viewer(r), meet.Draft{Channel: d.Channel.ID, Title: d.Title, Starts: start, Zone: d.Zone, Minutes: count(d.Minutes), Place: d.Place, Note: d.Note, Weeks: count(d.Weeks)})
	if err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	if len(list) > 1 {
		return to(w, r, d.All())
	}
	return to(w, r, list[0].URL())
}

func (a *Web) editing(r *http.Request) (form, meet.Meeting, error) {
	m, c, err := a.meeting(r)
	return form{
		part: a.part(c), URL: m.URL() + "/edit", Back: m.URL(), Edit: true, Series: m.Series != 0,
		Title: m.Title, Starts: m.Local().Format(meet.Clock), Zone: m.Zone, Minutes: strconv.Itoa(m.Minutes()), Place: m.Place, Note: m.Note, Version: strconv.Itoa(m.Version),
	}, m, err
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	d, m, err := a.editing(r)
	if err != nil {
		return err
	}
	if !m.Edit {
		return to(w, r, m.URL())
	}
	return a.web.Show(w, r, "form", d)
}

func (a *Web) edit(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, m, err := a.editing(r)
	if err != nil {
		return err
	}
	d.read(f)
	start, err := d.when()
	if err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	if _, err := a.s.Change(r.Context(), viewer(r), m.ID, meet.Change{Version: count(d.Version), Title: &d.Title, Starts: &start, Zone: &d.Zone, Minutes: new(count(d.Minutes)), Place: &d.Place, Note: &d.Note}); err != nil {
		return a.web.Fail(w, r, "form", d, err)
	}
	return to(w, r, m.URL())
}

func (a *Web) deletePage(w http.ResponseWriter, r *http.Request) error {
	m, c, err := a.meeting(r)
	if err != nil {
		return err
	}
	if !m.Edit {
		return to(w, r, m.URL())
	}
	return a.web.Show(w, r, "delete", oneData{part: a.part(c), Meeting: m})
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	m, c, err := a.meeting(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), m.ID, f.Get("which") == "later"); err != nil {
		return err
	}
	return to(w, r, URL(c.ID)+"?done=delete")
}

// Next returns the next meetings of a channel as a part of its page. It is empty when no meeting is planned.
func (a *Web) Next(r *http.Request, channel id.ID) (template.HTML, error) {
	_, list, err := a.s.Next(r.Context(), viewer(r), channel)
	if err != nil || len(list) == 0 {
		return "", err
	}
	return a.web.Part(r, "next", struct {
		List []meet.Meeting
		All  string
	}{list[:min(len(list), 3)], URL(channel)})
}

type firstData struct {
	meet.Meeting
	Coming coming
}

// First returns the next meeting in some channels, for the side of the page of a group. It is empty when no meeting is planned.
func (a *Web) First(r *http.Request, channels ...id.ID) (template.HTML, error) {
	var first *meet.Meeting
	var on meet.Channel
	for _, x := range channels {
		c, list, err := a.s.Next(r.Context(), viewer(r), x)
		if err != nil {
			return "", err
		}
		if len(list) > 0 && (first == nil || list[0].Starts.Before(first.Starts)) {
			first, on = &list[0], c
		}
	}
	if first == nil {
		return "", nil
	}
	d := firstData{Meeting: *first}
	var err error
	if d.Coming, err = a.coming(r, *first, on); err != nil {
		return "", err
	}
	return a.web.Part(r, "first", d)
}

// Today returns the meetings of the next 24 hours, and whether the person has any meeting.
func (a *Web) Today(r *http.Request) (template.HTML, bool, error) {
	list, err := a.s.Mine(r.Context(), viewer(r))
	if err != nil || len(list) == 0 {
		return "", false, err
	}
	soon := list[:0:0]
	for _, m := range list {
		if m.Starts.Before(a.opt.Now().Add(24 * time.Hour)) {
			soon = append(soon, m)
		}
	}
	if len(soon) == 0 {
		return "", true, nil
	}
	h, err := a.web.Part(r, "today", soon)
	return h, true, err
}
