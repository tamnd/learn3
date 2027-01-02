// Package notifyweb has the pages of the notifications: the list, the settings, and the page that ends the letters.
package notifyweb

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/notify"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
	"github.com/tamnd/learn3/webpush"
)

//go:embed assets pages words
var files embed.FS

//go:embed worker.js
var worker []byte

// Options connects the pages with other features.
type Options struct {
	// Address returns the mail address of a person, or an empty string. The settings tell a person without one that they get no letters.
	Address func(ctx context.Context, person id.ID) (string, error)

	// AddMail is the page where a person adds their mail address, as "/settings/mail".
	AddMail string

	// Followers and Waiting are the pages with the followers of the viewer and with the people who ask to follow them.
	Followers, Waiting string

	// Sent is the page with the things that friends sent to the viewer. Without it, a line about such a thing leads to the thing.
	Sent string

	// Decisions is the page with the decisions of moderators about the viewer.
	Decisions string
}

// Web is the feature with the pages.
type Web struct {
	s   *notify.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages. The number of new things is on each page of the site.
func New(s *notify.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("notify", files, ui.Link{URL: notify.URL, Word: "notifications", Icon: "bell", Order: 4, Member: true, Top: true, Live: notify.Signal, Count: func(r *http.Request) (int, error) {
		return s.Visit(r.Context(), access.From(r.Context()), keys(r)...)
	}})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// keys returns the words of an address. Some of them are the ids of the things on the page, and a person who opens a thing does not need the news about it any more.
func keys(r *http.Request) []string {
	return strings.FieldsFunc(r.URL.RequestURI(), func(c rune) bool { return (c < '0' || c > '9') && (c < 'a' || c > 'z') })
}

// Name returns "notify.web".
func (a *Web) Name() string { return "notify.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET "+notify.URL, a.list, httpx.Member())
	m.Page("GET "+notify.SettingsPath, a.settings, httpx.Member())
	m.Page("POST "+notify.SettingsPath, a.set)
	m.Page("POST /notifications/devices", a.addDevice, httpx.Cost(10))
	m.Page("POST /notifications/devices/keep", a.keepDevice)
	m.Page("POST /notifications/devices/{id}/remove", a.removeDevice)
	m.Page("GET /notifications/worker.js", a.worker)
	m.Page("GET "+notify.StopPath+"{code}", a.stopPage)
	// The program for the mail can send this form itself when the person clicks on its own button, see RFC 8058. So the form can come from another site.
	m.Page("POST "+notify.StopPath+"{code}", a.stop, httpx.Open())
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

type listData struct {
	Lines []line
	Next  id.ID
	First bool   // this is the first page
	Zone  string // the time zone that the settings have
	Here  bool   // this browser gets push messages
}

// line is one line of the list.
type line struct {
	notify.Item
	URL   string
	Icon  string // for a line that is not about a person
	Title string // the name of the thing
}

// Last is the place of the last name in the sentence.
func (l line) Last() int { return len(l.People) - 1 }

func (a *Web) list(w http.ResponseWriter, r *http.Request) error {
	var before id.ID
	if s := r.URL.Query().Get("before"); s != "" {
		var err error
		if before, err = id.Parse(s); err != nil {
			return errs.New(errs.NotFound, "there is no such page")
		}
	}
	ctx, v := r.Context(), viewer(r)
	p, err := a.s.List(ctx, v, before)
	if err != nil {
		return err
	}
	if p.Until != 0 {
		if err := a.s.Seen(ctx, v, p.Until); err != nil {
			return err
		}
	}
	set, err := a.s.Settings(ctx, v)
	if err != nil {
		return err
	}
	d := listData{Next: p.Next, First: before == 0, Zone: set.Zone}
	if _, d.Here, err = a.devices(r); err != nil {
		return err
	}
	for _, i := range p.Items {
		d.Lines = append(d.Lines, a.line(i))
	}
	return a.web.Show(w, r, "list", d)
}

func (a *Web) line(i notify.Item) line {
	l := line{Item: i}
	thing := i.Thing()
	l.URL, l.Title = thing.URL, thing.Heading()
	switch i.What {
	case notify.Followed, notify.Accepted, notify.Asked:
		// The name of the person is in the sentence.
		l.Title = ""
		if i.What == notify.Asked {
			l.URL = a.opt.Waiting
		} else if i.What == notify.Followed && i.Count > 1 {
			l.URL = a.opt.Followers
		}
	case notify.Wrote, notify.Requested:
		if thing.Ref.Kind == ref.Conversation {
			l.Title = "" // the names again
		}
	case notify.Sent:
		l.URL = cmp.Or(a.opt.Sent, l.URL)
	case notify.Acted:
		l.URL, l.Icon = a.opt.Decisions, "moderate"
	case notify.Tagged:
		l.Icon = "tags"
	case notify.Offered:
		l.Icon = "questions"
	case notify.Decided, notify.Confirmed, notify.Differs:
		l.Icon = "check"
	case notify.Sorted, notify.Revised:
		l.Icon = "report"
	case notify.Owns:
		l.Icon = "groups"
	case notify.Removed:
		l.Icon = "delete"
	}
	if len(i.People) == 0 && l.Icon == "" {
		l.Icon = "bell"
	}
	return l
}

type settingsData struct {
	notify.Settings
	Rows    []topicRow
	HasMail bool // the site sends letters
	Address string
	AddMail string
	Hours   []hour
	Key     string // of the site for push messages, or empty when there are none
	Devices []notify.Device
	Here    bool // this browser gets push messages

	HasWeek bool     // the site sends the letter of the week
	Times   []string // for the reminder to learn, or none on a site without it
}

type topicRow struct {
	Topic notify.Topic
	notify.Channel
}

type hour struct {
	N    int
	Text string
}

func (a *Web) data(r *http.Request) (d settingsData, err error) {
	if d.Settings, err = a.s.Settings(r.Context(), viewer(r)); err != nil {
		return d, err
	}
	for _, t := range a.s.Topics() {
		if t != notify.Moderation {
			d.Rows = append(d.Rows, topicRow{t, d.Topics[t]})
		}
	}
	if a.s.HasPush() {
		if d.Key, err = a.s.PushKey(r.Context()); err != nil {
			return d, err
		}
		if d.Devices, d.Here, err = a.devices(r); err != nil {
			return d, err
		}
	}
	d.HasMail, d.AddMail, d.HasWeek = a.s.HasMail(), a.opt.AddMail, a.s.HasWeek()
	if a.s.HasReminder() {
		d.Times = times(d.Reminder)
	}
	if !d.HasMail && d.Key == "" {
		return d, nil
	}
	for n := range 24 {
		d.Hours = append(d.Hours, hour{n, fmt.Sprintf("%02d:00", n)})
	}
	if d.HasMail && a.opt.Address != nil {
		d.Address, err = a.opt.Address(r.Context(), viewer(r).User)
	}
	return d, err
}

// times returns each half hour of a day from 5 in the morning, and the time that the person chose with a program.
func times(chosen string) (list []string) {
	for n := 10; n < 48; n++ {
		list = append(list, fmt.Sprintf("%02d:%02d", n/2, n%2*30))
	}
	if chosen != "" && !slices.Contains(list, chosen) {
		list = append(list, chosen)
		slices.Sort(list)
	}
	return list
}

func (a *Web) settings(w http.ResponseWriter, r *http.Request) error {
	d, err := a.data(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "settings", d)
}

// set takes the form of the settings, and the time zone alone from the script.
func (a *Web) set(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.data(r)
	if err != nil {
		return err
	}
	c := notify.Change{Lang: new(a.u.Lang(r))}
	if f.Has("topics") {
		c.Topics = map[notify.Topic]notify.Channel{}
		for i, x := range d.Rows {
			x.Page = slices.Contains(f["page"], string(x.Topic))
			if d.Key != "" {
				x.Push = slices.Contains(f["push"], string(x.Topic))
			}
			if m := "mail_" + string(x.Topic); f.Has(m) {
				x.Mail = notify.Mail(f.Get(m))
			}
			d.Rows[i], c.Topics[x.Topic] = x, x.Channel
		}
	}
	if f.Has("letters") {
		c.Letters = new(notify.Letters(f.Get("letters")))
	}
	for _, x := range []struct {
		name string
		to   **int
	}{{"quiet_from", &c.QuietFrom}, {"quiet_to", &c.QuietTo}} {
		if f.Has(x.name) {
			n, err := strconv.Atoi(f.Get(x.name))
			if err != nil {
				n = -1 // the service has the message for it
			}
			*x.to = &n
		}
	}
	if f.Has("reminder") {
		d.Reminder = f.Get("reminder")
		c.Reminder = new(d.Reminder)
	}
	if d.HasWeek && f.Has("learning") {
		d.Week = f.Has("week")
		c.Week = new(d.Week)
	}
	if f.Has("zone") {
		c.Zone = new(f.Get("zone"))
	}
	_, err = a.s.Set(r.Context(), viewer(r), c)
	if r.Header.Get("X-Part") != "" {
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
		}
		return err
	}
	if err != nil {
		return a.web.Fail(w, r, "settings", d, err)
	}
	http.Redirect(w, r, notify.SettingsPath+"?done=saved", http.StatusSeeOther)
	return nil
}

func (a *Web) devices(r *http.Request) (list []notify.Device, here bool, err error) {
	list, err = a.s.Devices(r.Context(), viewer(r))
	return list, slices.ContainsFunc(list, func(d notify.Device) bool { return d.Here }), err
}

// addDevice takes the subscription that the script got from the browser.
func (a *Web) addDevice(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	v := viewer(r)
	v.Lang = a.u.Lang(r)
	if err := a.s.AddDevice(r.Context(), v, webpush.Subscription{Endpoint: f.Get("endpoint"), P256dh: f.Get("p256dh"), Auth: f.Get("auth")}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *Web) keepDevice(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.s.KeepDevice(r.Context(), viewer(r), f.Get("endpoint")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *Web) removeDevice(w http.ResponseWriter, r *http.Request) error {
	device, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.New(errs.NotFound, "there is no such page")
	}
	if err := a.s.RemoveDevice(r.Context(), viewer(r), device); err != nil {
		return err
	}
	http.Redirect(w, r, notify.SettingsPath+"?done=removed#devices", http.StatusSeeOther)
	return nil
}

// worker sends the script for push messages. It has a fixed address, because the browser looks there for a new version of it, and it works for the pages below this address.
func (a *Web) worker(w http.ResponseWriter, _ *http.Request) error {
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	_, _ = w.Write(bytes.Replace(worker, []byte("ICON"), []byte(a.u.Asset("icon-192.png")), 1)) // an error here means that the client left
	return nil
}

type stopData struct {
	Of      string // the kind of the letters, as notify.StopWeek
	Stopped bool
}

func (a *Web) stopPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "stop", stopData{Of: r.URL.Query().Get("of")})
}

func (a *Web) stop(w http.ResponseWriter, r *http.Request) error {
	of := r.URL.Query().Get("of")
	if err := a.s.Stop(r.Context(), r.PathValue("code"), of); err != nil {
		return err
	}
	return a.web.Show(w, r, "stop", stopData{of, true})
}
