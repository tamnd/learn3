// Package moderateweb has the pages of reports, of the queue of the moderators, and of appeals.
package moderateweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/moderate"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// People returns persons, with those whose account is closed, as account.Service.Anybody does. It is necessary.
	People func(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error)

	// Cards gives the address of a thing that the viewer can see. It is necessary.
	Cards ref.Lookup

	// Show returns a thing as HTML for a moderator with a report about it, by kind, as postweb.Web.Inspect does. A thing without it is plain text.
	Show map[ref.Kind]func(r *http.Request, object ref.Ref) (template.HTML, error)

	// Closed checks the password of a person whose account is closed, as account.Service.Closed does. Without it, such a person cannot ask for another look.
	Closed func(r *http.Request, handle, password string) (id.ID, error)
}

// Web is the feature with the pages.
type Web struct {
	s   *moderate.Service
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *moderate.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.People == nil || opt.Cards == nil {
		return nil, errs.New(errs.Internal, "moderateweb: the options need People and Cards")
	}
	web, err := u.Web("moderate", files,
		ui.Link{URL: "/moderation/queue", Word: "queue", Icon: "moderate", Order: 80, Menu: true, Staff: true},
		ui.Link{URL: "/moderation", Word: "moderation", Order: 80, Foot: true})
	if err != nil {
		return nil, err
	}
	for _, kind := range s.Kinds() {
		if err := web.Need("kind_of_" + string(kind)); err != nil {
			return nil, err
		}
	}
	return &Web{s, web, opt}, nil
}

// Name returns "moderate.web".
func (a *Web) Name() string { return "moderate.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /report", a.reportPage, httpx.Member())
	m.Page("POST /report", a.report)
	m.Page("GET /moderation", a.mine)
	m.Page("POST /moderation/actions/{id}/appeal", a.appeal)
	if a.opt.Closed != nil {
		m.Page("GET /moderation/closed", a.closedPage)
		m.Page("POST /moderation/closed", a.closed, httpx.Open(), httpx.Cost(5))
	}

	m.Page("GET /moderation/queue", a.queue, httpx.Member())
	m.Page("GET /moderation/done", a.done, httpx.Member())
	m.Page("GET /moderation/sites", a.sitesPage, httpx.Member())
	m.Page("POST /moderation/sites", a.sites)
	m.Page("GET /moderation/cases/{id}", a.file, httpx.Member())
	m.Page("POST /moderation/cases/{id}", a.act)
	m.Page("POST /moderation/actions/{id}/answer", a.answer)
}

// Notice returns the message for a person to whom a moderator wrote. Give it to the options of ui.
func (a *Web) Notice(r *http.Request) (template.HTML, error) {
	n, err := a.s.Unseen(r.Context(), viewer(r))
	if err != nil || n == 0 {
		return "", err
	}
	return a.web.Part(r, "notice", nil)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

var errPage = errs.New(errs.NotFound, "this page does not exist")

// number reads the id in the address. A broken one is a page that does not exist.
func number(r *http.Request) (id.ID, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return 0, errPage
	}
	return x, nil
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

type reportData struct {
	Card    ref.Card
	Object  ref.Ref
	Reasons []moderate.Reason
	Reason  moderate.Reason
	Note    string
	Back    string
}

func (a *Web) reportData(r *http.Request, f url.Values) (reportData, error) {
	d := reportData{Reasons: moderate.Reasons, Reason: moderate.Reason(f.Get("reason")), Note: f.Get("note"), Back: ui.Local(f.Get("back"), "/")}
	var err error
	if d.Object, err = ref.Parse(f.Get("object")); err != nil {
		return d, errPage
	}
	d.Card, err = a.s.Look(r.Context(), viewer(r), d.Object)
	return d, err
}

func (a *Web) reportPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.reportData(r, r.URL.Query())
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "report", d)
}

func (a *Web) report(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.reportData(r, f)
	if err != nil {
		return err
	}
	if err := a.s.Report(r.Context(), viewer(r), moderate.Report{Object: d.Object, Reason: d.Reason, Note: d.Note}); err != nil {
		return a.web.Fail(w, r, "report", d, err)
	}
	return a.web.Show(w, r, "thanks", d)
}

// quarter is moderate.Quarter in the order of the page.
type quarter struct {
	Year, N string
	Reports int
	Filter  int
	Actions []sum
	Appeals int
	Agreed  int
}

type sum struct {
	Kind moderate.Kind
	N    int
}

// told and sent have the address of the thing too, when the viewer can see it.
type told struct {
	moderate.Told
	URL string
}

type sent struct {
	moderate.Sent
	URL string
}

type mineData struct {
	Told []told
	Sent []sent
	Sums []quarter

	Action id.ID // the one with a wrong appeal
	Text   string
}

func (a *Web) mineData(r *http.Request) (d mineData, err error) {
	ctx, v := r.Context(), viewer(r)
	if v.SignedIn() {
		acts, err := a.s.Told(ctx, v)
		if err != nil {
			return d, err
		}
		reports, err := a.s.Sent(ctx, v)
		if err != nil {
			return d, err
		}
		var refs []ref.Ref
		for _, t := range acts {
			refs = append(refs, t.Object)
		}
		for _, t := range reports {
			refs = append(refs, t.Object)
		}
		cards, err := a.opt.Cards(ctx, refs)
		if err != nil {
			return d, err
		}
		for _, t := range acts {
			d.Told = append(d.Told, told{t, cards[t.Object].URL})
		}
		for _, t := range reports {
			d.Sent = append(d.Sent, sent{t, cards[t.Object].URL})
		}
	}
	list, err := a.s.Totals(ctx)
	if err != nil {
		return d, err
	}
	for _, q := range list {
		s := quarter{Year: q.Quarter[:4], N: q.Quarter[6:], Filter: q.Filter, Appeals: q.Appeals, Agreed: q.Agreed}
		for _, n := range q.Reports {
			s.Reports += n
		}
		for _, k := range []moderate.Kind{moderate.Keep, moderate.Warn, moderate.Hide, moderate.Remove, moderate.Picture, moderate.Mute, moderate.Close} {
			if n := q.Actions[k]; n > 0 {
				s.Actions = append(s.Actions, sum{k, n})
			}
		}
		d.Sums = append(d.Sums, s)
	}
	return d, nil
}

// mine shows a person what moderators did about them and what became of their reports. Everybody sees the totals.
func (a *Web) mine(w http.ResponseWriter, r *http.Request) error {
	d, err := a.mineData(r)
	if err != nil {
		return err
	}
	if err := a.s.See(r.Context(), viewer(r)); err != nil {
		return err
	}
	return a.web.Show(w, r, "mine", d)
}

func (a *Web) appeal(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.s.Appeal(r.Context(), viewer(r), x, f.Get("text")); err != nil {
		d, broken := a.mineData(r)
		if broken != nil {
			return broken
		}
		d.Action, d.Text = x, f.Get("text")
		return a.web.Fail(w, r, "mine", d, err)
	}
	return to(w, r, "/moderation#a"+x.String())
}

type closedData struct {
	Handle, Text string
	Sent         bool
}

func (a *Web) closedPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "closed", closedData{})
}

func (a *Web) closed(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := closedData{Handle: f.Get("handle"), Text: f.Get("text")}
	person, err := a.opt.Closed(r, d.Handle, f.Get("password"))
	if err == nil {
		err = a.s.AppealClosed(r.Context(), person, d.Text)
	}
	if err != nil {
		return a.web.Fail(w, r, "closed", d, err)
	}
	return a.web.Show(w, r, "closed", closedData{Sent: true})
}

// row and asked are what waits, with the person whose thing it is.
type row struct {
	moderate.Case
	Person access.Person
}

type asked struct {
	moderate.Asked
	Person access.Person
}

type queueData struct {
	Done  bool
	Asked []asked
	Cases []row
	Next  string
}

func (a *Web) queueData(r *http.Request, cases []moderate.Case, appeals []moderate.Asked) (d queueData, err error) {
	var ids []id.ID
	for _, c := range cases {
		ids = append(ids, c.Author)
	}
	for _, q := range appeals {
		ids = append(ids, q.Case.Author)
	}
	slices.Sort(ids)
	people, err := a.opt.People(r.Context(), slices.Compact(ids))
	if err != nil {
		return d, err
	}
	for _, c := range cases {
		d.Cases = append(d.Cases, row{c, people[c.Author]})
	}
	for _, q := range appeals {
		d.Asked = append(d.Asked, asked{q, people[q.Case.Author]})
	}
	return d, nil
}

func (a *Web) queue(w http.ResponseWriter, r *http.Request) error {
	cases, appeals, err := a.s.Queue(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	d, err := a.queueData(r, cases, appeals)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "queue", d)
}

func (a *Web) done(w http.ResponseWriter, r *http.Request) (err error) {
	var before id.ID
	if b := r.URL.Query().Get("before"); b != "" {
		if before, err = id.Parse(b); err != nil {
			return errPage
		}
	}
	cases, next, err := a.s.Done(r.Context(), viewer(r), before)
	if err != nil {
		return err
	}
	d, err := a.queueData(r, cases, nil)
	if err != nil {
		return err
	}
	d.Done = true
	if next != 0 {
		d.Next = next.String()
	}
	return a.web.Show(w, r, "queue", d)
}

type fileData struct {
	*moderate.File
	HTML    template.HTML // the thing as it is now
	Changed bool          // the text is not the one of the first report
	Offers  []int         // the lengths of a mute
	Order   moderate.Order

	Action id.ID // the one whose answer is wrong
	Why    string
}

func (a *Web) fileData(r *http.Request, x id.ID) (d fileData, err error) {
	d.Offers, d.Order.Days = moderate.Days, 7
	if d.File, err = a.s.File(r.Context(), viewer(r), x); err != nil {
		return d, err
	}
	d.Changed = !d.Gone && d.Now != d.Body
	if show := a.opt.Show[d.Object.Kind]; show != nil && !d.Gone {
		d.HTML, err = show(r, d.Object)
	}
	return d, err
}

func (a *Web) file(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	d, err := a.fileData(r, x)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "case", d)
}

func (a *Web) act(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	days, _ := strconv.Atoi(f.Get("days")) // zero is not a correct length
	o := moderate.Order{Kind: moderate.Kind(f.Get("kind")), Reason: f.Get("reason"), Days: days}
	if err := a.s.Act(r.Context(), viewer(r), x, o); err != nil {
		d, broken := a.fileData(r, x)
		if broken != nil {
			return broken
		}
		d.Order = o
		return a.web.Fail(w, r, "case", d, err)
	}
	if o.Kind == moderate.Note {
		return to(w, r, "/moderation/cases/"+x.String())
	}
	return to(w, r, "/moderation/queue?done=act")
}

func (a *Web) answer(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	c, err := id.Parse(f.Get("case"))
	if err != nil {
		return errPage
	}
	if err := a.s.Answer(r.Context(), viewer(r), x, f.Get("do") == "agree", f.Get("why")); err != nil {
		d, broken := a.fileData(r, c)
		if broken != nil {
			return broken
		}
		d.Action, d.Why = x, f.Get("why")
		return a.web.Fail(w, r, "case", d, err)
	}
	return to(w, r, "/moderation/queue?done=answer")
}

type sitesData struct {
	Sites  []moderate.Site
	People map[id.ID]access.Person
	Host   string
}

func (a *Web) sitesData(r *http.Request) (d sitesData, err error) {
	if d.Sites, err = a.s.Sites(r.Context(), viewer(r)); err != nil {
		return d, err
	}
	var ids []id.ID
	for _, s := range d.Sites {
		ids = append(ids, s.Moderator)
	}
	slices.Sort(ids)
	d.People, err = a.opt.People(r.Context(), slices.Compact(ids))
	return d, err
}

// sitesPage shows the list of the filter.
func (a *Web) sitesPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.sitesData(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "sites", d)
}

func (a *Web) sites(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if f.Get("do") == "remove" {
		err = a.s.RemoveSite(r.Context(), viewer(r), f.Get("host"))
	} else {
		err = a.s.AddSite(r.Context(), viewer(r), f.Get("host"))
	}
	if err != nil {
		d, broken := a.sitesData(r)
		if broken != nil {
			return broken
		}
		d.Host = f.Get("host")
		return a.web.Fail(w, r, "sites", d, err)
	}
	return to(w, r, "/moderation/sites")
}
