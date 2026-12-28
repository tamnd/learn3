package discussweb

import (
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

func (a *Web) proofs(w http.ResponseWriter, r *http.Request) error {
	return a.list(w, r, "proofs", discuss.Query{Proofs: true, Open: r.URL.Query().Get("all") == ""})
}

// Proofs returns the links between the work on an exercise and the checks of proofs, as HTML for the end of that work. The attempt is zero when the viewer cannot give it to other people.
func (a *Web) Proofs(r *http.Request, exercise ref.Ref, attempt id.ID) (template.HTML, error) {
	ctx, v := r.Context(), viewer(r)
	if !a.opt.Proofs || !v.SignedIn() {
		return "", nil
	}
	var d struct{ Give, Mine, List string }
	if attempt != 0 {
		x, err := a.s.Submitted(ctx, v, attempt)
		if err != nil {
			return "", err
		}
		if x != 0 {
			d.Mine = "/threads/" + x.String()
		} else {
			d.Give = "/questions/proofs/new?attempt=" + attempt.String()
		}
	}
	names, err := a.names(ctx, exercise)
	if err != nil {
		return "", err
	}
	waiting, err := a.s.Unchecked(ctx, v, names, 1)
	if err != nil {
		return "", err
	}
	if len(waiting) > 0 {
		d.List = "/questions/proofs?about=" + url.QueryEscape(exercise.String())
	}
	return a.web.Part(r, "proofs", d)
}

// giving is the form that gives a proof to the readers, and the one that changes it.
type giving struct {
	Attempt id.ID
	Card    *ref.Card
	Steps   []step // the proof as the readers see it
	Text    string // only for a change
	Tried   string

	Preview, PreviewTried string

	Edit    *discuss.Thread // the proof that the form changes
	Version int
	Changed bool
}

// Editor describes the field for the proof.
func (d giving) Editor() ui.Editor {
	return ui.Editor{Name: "text", Text: d.Text, Profile: "answer", Max: discuss.MaxProof, Preview: d.Preview}
}

// EditorTried describes the field for what the readers must look at.
func (d giving) EditorTried() ui.Editor {
	return ui.Editor{Name: "tried", Text: d.Tried, Profile: "answer", Max: discuss.MaxText, Preview: d.PreviewTried}
}

// giving reads the attempt that the proof comes from. When the readers have it already, it returns the address of the proof.
func (a *Web) giving(r *http.Request, s string) (d giving, there string, err error) {
	ctx, v := r.Context(), viewer(r)
	if d.Attempt, err = number(s); err != nil {
		return d, "", err
	}
	if d.Attempt == 0 {
		return d, "", errPage
	}
	x, err := a.s.Submitted(ctx, v, d.Attempt)
	if err != nil {
		return d, "", err
	}
	if x != 0 {
		return d, "/threads/" + x.String(), nil
	}
	work, err := a.s.Attempt(ctx, v, d.Attempt)
	if err != nil {
		return d, "", err
	}
	if d.Card, err = a.s.About(ctx, v, work.Exercise); err != nil {
		return d, "", err
	}
	html, err := a.s.Steps(ctx, a.view(r), work.Text)
	d.Steps = steps(html)
	return d, "", err
}

func (a *Web) givePage(w http.ResponseWriter, r *http.Request) error {
	d, there, err := a.giving(r, r.URL.Query().Get("attempt"))
	switch {
	case err != nil:
		return err
	case there != "":
		return to(w, r, there)
	}
	return a.web.Show(w, r, "give", d)
}

func (a *Web) give(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, there, err := a.giving(r, f.Get("attempt"))
	switch {
	case err != nil:
		return err
	case there != "":
		return to(w, r, there)
	}
	d.Tried = lines(f.Get("tried"))
	if f.Get("do") == "preview" {
		return a.previewGive(w, r, d)
	}
	t, err := a.s.Submit(r.Context(), viewer(r), discuss.Submission{Attempt: d.Attempt, Tried: d.Tried, Lang: a.u.Lang(r)})
	if err != nil {
		return a.web.Fail(w, r, "give", d, err)
	}
	return to(w, r, t.URL()+"?done=give")
}

func (a *Web) previewGive(w http.ResponseWriter, r *http.Request, d giving) (err error) {
	if d.Edit != nil {
		html, err := a.s.Steps(r.Context(), a.view(r), d.Text)
		if err != nil {
			return a.web.Fail(w, r, "give", d, err)
		}
		d.Preview = strings.Join(html, "")
	}
	if d.PreviewTried, err = a.s.Preview(r.Context(), a.view(r), d.Tried); err != nil {
		return a.web.Fail(w, r, "give", d, err)
	}
	return a.web.Show(w, r, "give", d)
}

func (a *Web) changeProof(w http.ResponseWriter, r *http.Request, f url.Values, t *discuss.Thread) error {
	d := giving{Text: lines(f.Get("text")), Tried: lines(f.Get("tried")), Card: t.Card, Edit: t}
	d.Version, _ = strconv.Atoi(f.Get("version")) // zero is an old version, and the service says so
	if f.Get("do") == "preview" {
		return a.previewGive(w, r, d)
	}
	if _, err := a.s.Change(r.Context(), viewer(r), t.ID, discuss.Change{Text: &d.Text, Tried: &d.Tried, Version: d.Version}); err != nil {
		if errs.KindOf(err) == errs.Conflict {
			d.Changed, d.Version = true, t.Version
		}
		return a.web.Fail(w, r, "give", d, err)
	}
	return to(w, r, t.URL()+"?done=edit")
}

// step is one step of a proof with what the readers say about it.
type step struct {
	N       int
	HTML    string
	Text    string // what the viewer writes about it in the form for a check
	Remarks []note
}

// note is a remark on a step.
type note struct {
	Author access.Person
	Lang   string
	Check  id.ID
	HTML   string
}

func steps(html []string) []step {
	out := make([]step, len(html))
	for i, h := range html {
		out[i] = step{N: i + 1, HTML: h}
	}
	return out
}

// proof is the page of a proof. The answers of the talk are the comments that are no checks.
type proof struct {
	talk
	Closed  bool // the proof can give the solution of an exercise away that the viewer did not finish
	Open    bool // the address leads into the closed part
	Checks  []answer
	Old     []answer // the checks of an older version
	OldOpen bool
	Check   string // the address of the form for a check, or empty
	Again   bool   // the viewer checked an older version
	Did     bool   // the viewer checked this version
}

// proof makes the page of a proof ready.
func (a *Web) proof(r *http.Request, t discuss.Talk, open id.ID) (d proof, err error) {
	if d.talk, err = a.texts(r, t, open); err != nil {
		return d, err
	}
	closed, err := a.closed(r, t.Thread)
	if err != nil {
		return d, err
	}
	q := &d.Question
	d.Closed, d.Open = closed && !q.Mine, r.URL.Query().Has("open") || r.URL.Query().Has("page")
	if q.Proof != nil {
		q.Steps = steps(q.Proof.Steps)
	}
	all := d.Answers
	d.Answers = nil
	for _, c := range all {
		switch {
		case c.Check == nil:
			d.Answers = append(d.Answers, c)
		case c.Check.Old:
			d.Old = append(d.Old, c)
			d.OldOpen = d.OldOpen || leads(c, open)
		default:
			d.Checks = append(d.Checks, c)
			for _, m := range c.Check.Remarks {
				if m.Step <= len(q.Steps) {
					s := &q.Steps[m.Step-1]
					s.Remarks = append(s.Remarks, note{c.Author, c.Lang, c.ID, m.HTML})
				}
			}
		}
	}
	if !viewer(r).SignedIn() || q.Mine || q.Removed || q.Hidden {
		return d, nil
	}
	d.Check = q.URL() + "/check"
	mine, err := a.s.MyCheck(r.Context(), viewer(r), q.ID)
	if mine != nil && mine.Check != nil {
		d.Again, d.Did = mine.Check.Old, !mine.Check.Old
	}
	return d, err
}

// leads says that an address with the id open leads to a check or to a reply to it.
func leads(c answer, open id.ID) bool {
	for _, one := range c.Replies {
		if one.ID == open {
			return true
		}
	}
	return c.ID == open
}

// checking is the form for the check of a proof.
type checking struct {
	Thread  discuss.Thread
	Steps   []step
	Verdict discuss.Verdict
	Text    string
	Preview string
	Proof   int     // the version of the proof on the page
	Version int     // the version of the check that the form changes, or 0
	Again   bool    // that check is about an older version of the proof
	Was     *answer // the check of an older version, or the one from another window
}

// Editor describes the field for the whole proof.
func (d checking) Editor() ui.Editor {
	return ui.Editor{Name: "text", Text: d.Text, Profile: "answer", Max: discuss.MaxText, Preview: d.Preview}
}

// Most returns the largest number of characters in a remark.
func (d checking) Most() int { return discuss.MaxReply }

// checking returns the empty form for the proof of the address, and the check that the viewer wrote before.
func (a *Web) checking(r *http.Request) (d checking, mine *discuss.Comment, err error) {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return d, nil, err
	}
	ctx, v := r.Context(), viewer(r)
	t, err := a.s.Get(ctx, v, x)
	switch {
	case err != nil:
		return d, nil, err
	case t.Proof == nil:
		return d, nil, errPage
	case t.Author.ID == v.User:
		return d, nil, errs.New(errs.Denied, "another person must check your proof")
	}
	if mine, err = a.s.MyCheck(ctx, v, x); err != nil {
		return d, nil, err
	}
	var more []*discuss.Comment
	if mine != nil {
		more = append(more, mine)
		d.Version, d.Again = mine.Version, mine.Check.Old
	}
	err = a.s.Finish(ctx, a.view(r), []*discuss.Thread{&t}, more...)
	d.Thread, d.Steps, d.Proof = t, steps(t.Proof.Steps), t.Proof.Version
	return d, mine, err
}

// before returns the check that the viewer wrote before, for the page with the form.
func before(c *discuss.Comment) *answer {
	return &answer{Comment: *c, text: text{Only: true}}
}

func (a *Web) checkPage(w http.ResponseWriter, r *http.Request) error {
	d, mine, err := a.checking(r)
	if err != nil {
		return err
	}
	if d.Again {
		d.Was = before(mine) // its remarks are on the steps of another text
	} else if mine != nil {
		d.Verdict, d.Text = mine.Check.Verdict, mine.Text
		for _, m := range mine.Check.Remarks {
			d.remark(m)
		}
	}
	return a.web.Show(w, r, "check", d)
}

// remark puts a remark in the form. One on a step that the proof does not have any more goes in the text about the whole proof.
func (d *checking) remark(m discuss.Remark) {
	if m.Step <= len(d.Steps) {
		d.Steps[m.Step-1].Text = m.Text
	} else if strings.TrimSpace(m.Text) != "" {
		d.Text = strings.TrimSpace(d.Text + "\n\n" + strconv.Itoa(m.Step) + ": " + m.Text)
	}
}

func (a *Web) check(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, mine, err := a.checking(r)
	if err != nil {
		return err
	}
	proof, _ := strconv.Atoi(f.Get("proof")) // zero is an old version, and the service says so
	version, _ := strconv.Atoi(f.Get("version"))
	n := discuss.Checking{Verdict: discuss.Verdict(f.Get("verdict")), Text: lines(f.Get("text")), Lang: a.u.Lang(r), Proof: proof, Version: version}
	count, _ := strconv.Atoi(f.Get("steps"))
	for i := range min(max(count, 0), discuss.MaxProof) {
		if s := lines(f.Get("r" + strconv.Itoa(i+1))); strings.TrimSpace(s) != "" {
			n.Remarks = append(n.Remarks, discuss.Remark{Step: i + 1, Text: s})
		}
	}
	d.Verdict, d.Text = n.Verdict, n.Text
	for _, m := range n.Remarks {
		d.remark(m)
	}
	if proof == d.Proof && version == d.Version && f.Get("do") == "preview" {
		if d.Preview, err = a.s.Preview(r.Context(), a.view(r), d.Text); err != nil {
			return a.web.Fail(w, r, "check", d, err)
		}
		return a.web.Show(w, r, "check", d)
	}
	c, err := a.s.Check(r.Context(), viewer(r), d.Thread.ID, n)
	if err != nil {
		if mine != nil && (d.Again || version != d.Version) {
			d.Was = before(mine)
		}
		return a.web.Fail(w, r, "check", d, err)
	}
	return a.back(w, r, c.ID, "check")
}
