package discuss

import (
	"context"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/ref"
)

// Erratum is a report of an error in a book. It is about a section, a statement or an exercise. Everybody can read it and write below it, and an editor sorts it.
const Erratum Kind = "erratum"

// State says what the editors did with a report.
type State string

// The states of a report. The first two are for a report that still needs work.
const (
	Open     State = "open"     // no editor looked at it
	Accepted State = "accepted" // the error is there, and the book will change
	Fixed    State = "fixed"    // the text is right now
	Declined State = "declined" // the text was right
)

// Done says that a report needs no more work.
func (s State) Done() bool { return s == Fixed || s == Declined }

// Report is what a report of an error has more than a question.
type Report struct {
	State     State  `json:"state"`
	Edition   string `json:"edition"` // the edition with the error
	Lang      string `json:"lang"`    // the language of the text in the book
	Quote     string `json:"quote,omitzero"`
	QuoteHTML string `json:"quote_html,omitzero"`
	Issue     string `json:"issue,omitzero"`   // the address of an issue at the source of the book
	Changed   string `json:"changed,omitzero"` // the edition that has another text here, until somebody says if it is right
}

// Passage is the text of a thing in the current edition of its book.
type Passage struct {
	Edition string // empty when there is no such book
	Lang    string // the language of the text. It can be another one than the reader wanted
	Text    string // the words, with formulas between dollar signs, as in a quote
	Sum     string // it changes when the text changes. It is empty when the thing is not in this edition
}

// MaxQuote is the number of characters in the words that a report is about.
const MaxQuote = 1000

// quoted is the sum of a report that follows only its quote. A section is long, and a change in another place of it does not matter.
const quoted = "quote"

// sum returns what a later edition is compared with.
func (p Passage) sum(about ref.Ref, quote string) string {
	if about.Kind == ref.Section && quote != "" && strings.Contains(p.Text, quote) {
		return quoted
	}
	return p.Sum
}

// changed says that the text is not the one of the sum any more.
func (p Passage) changed(sum, quote string) bool {
	if sum == quoted {
		return !strings.Contains(p.Text, quote)
	}
	return p.Sum != sum
}

// noErratum takes the words of the reporter out of a report. The state stays.
const noErratum = "UPDATE discuss_erratum SET quote = ''"

// unfinished is the condition for reports that need work.
const unfinished = "e.state IN ('open', 'accepted')"

type erratum struct {
	Thread  id.ID
	Edition string
	Lang    string
	Quote   string
	State   State
	Issue   string
	Sum     string
	Changed string
}

const errata = "SELECT e.thread, e.edition, e.lang, e.quote, e.state, e.issue, e.sum, e.changed FROM discuss_erratum e "

var (
	errNoReports = errs.New(errs.Off, "this site takes no reports of errors in books")
	errNotEditor = errs.New(errs.Denied, "only an editor can sort the reports")
)

// Fault is a new report.
type Fault struct {
	About ref.Ref `json:"about"` // a section, a statement or an exercise
	Quote string  `json:"quote"` // the words with the error. It can be empty
	Lang  string  `json:"lang"`  // the language of the text in the book, as "en"
	Text  string  `json:"text"`  // what is wrong
}

// Report publishes a report of an error in a book.
func (s *Service) Report(ctx context.Context, v access.Viewer, n Fault) (Thread, error) {
	if s.opt.Passage == nil {
		return Thread{}, errNoReports
	}
	if err := s.mayWrite(ctx, v); err != nil {
		return Thread{}, err
	}
	t := thread{Kind: Erratum, About: n.About}
	var err error
	if t.Body, err = text("text", n.Text, MaxText); err != nil {
		return Thread{}, err
	}
	if t.Body == "" {
		return Thread{}, errNoFault
	}
	if n.Quote, err = text("quote", strings.Join(strings.Fields(strings.ReplaceAll(n.Quote, "\x00", "")), " "), MaxQuote); err != nil {
		return Thread{}, err
	}
	lang, err := language(v, n.Lang)
	if err != nil {
		return Thread{}, err
	}
	switch n.About.Kind {
	case ref.Section, ref.Statement, ref.Exercise:
	default:
		return Thread{}, errs.Field("about", "a report is about a section, a statement or an exercise")
	}
	if _, err := s.About(ctx, v, n.About); err != nil {
		return Thread{}, err
	}
	p, err := s.opt.Passage(ctx, n.About, lang)
	if err != nil {
		return Thread{}, err
	}
	if p.Sum == "" {
		return Thread{}, errs.Field("about", "this text is not in the book any more")
	}
	t.Title, t.Lang = caption(n.About, t.Body), v.Lang
	return s.publish(ctx, v, t, Details{State: Open}, func(tx *db.Tx, x id.ID) error {
		_, err := tx.Exec("INSERT INTO discuss_erratum (thread, edition, lang, quote, state, issue, sum, checked, changed) VALUES (?, ?, ?, ?, ?, '', ?, ?, '')",
			x, p.Edition, p.Lang, n.Quote, Open, p.sum(n.About, n.Quote), p.Edition)
		return err
	})
}

var errNoFault = errs.Field("text", "write what is wrong")

// caption makes the title of a report from its first line. A report about an exercise has none, because it can give the solution away.
func caption(about ref.Ref, body string) string {
	if about.Kind == ref.Exercise {
		return ""
	}
	const most = 100
	for line := range strings.Lines(body) {
		line = strings.TrimLeft(strings.TrimSpace(line), "#>-*+ ")
		if line == "" || strings.HasPrefix(line, "$$") || strings.HasPrefix(line, ":::") || strings.HasPrefix(line, "```") {
			continue
		}
		if utf8.RuneCountInString(line) <= most {
			return line
		}
		// Cut at a space that is not in a formula.
		n, cut, formula := 0, 0, false
		for i, c := range line {
			switch {
			case c == '$' && !strings.HasSuffix(line[:i], `\`):
				formula = !formula
			case c == ' ' && !formula:
				cut = i
			}
			if n++; n > most {
				break
			}
		}
		if cut > 0 {
			return line[:cut] + "…"
		}
	}
	return ""
}

// Sorting is what an editor changes in a report. A field that is nil stays as it is.
type Sorting struct {
	State *State  `json:"state"`
	Issue *string `json:"issue"` // the address of the issue at the source of the book, or nothing
}

// Sort changes the state of a report. Only an editor can do it.
func (s *Service) Sort(ctx context.Context, v access.Viewer, x id.ID, n Sorting) (Thread, error) {
	t, old, err := s.report(ctx, v, x)
	if err != nil {
		return Thread{}, err
	}
	if !v.Editor {
		return Thread{}, errNotEditor
	}
	e := old
	if n.Issue != nil {
		if e.Issue, err = issue(*n.Issue); err != nil {
			return Thread{}, err
		}
	}
	if n.State != nil {
		switch *n.State {
		case Open, Accepted, Fixed, Declined:
			e.State = *n.State
		default:
			return Thread{}, errs.Field("state", "a state is open, accepted, fixed or declined")
		}
	}
	switch {
	case e.State.Done():
		e.Changed = ""
	case old.State.Done():
		// The report waits for a change of the text that is there now.
		if err := s.renew(ctx, t, &e); err != nil {
			return Thread{}, err
		}
	}
	if e == old {
		return s.showThread(ctx, v, t)
	}
	return s.sorted(ctx, v, t, old, e)
}

// Right answers the question if a changed text is right now. The reporter and the editors can answer it. A text that is still wrong waits for the next change.
func (s *Service) Right(ctx context.Context, v access.Viewer, x id.ID, right bool) (Thread, error) {
	t, old, err := s.report(ctx, v, x)
	if err != nil {
		return Thread{}, err
	}
	if !v.Editor && (!v.SignedIn() || t.Author != v.User) {
		return Thread{}, errs.New(errs.Denied, "only the person who sent the report and the editors can do this")
	}
	if old.Changed == "" {
		return s.showThread(ctx, v, t)
	}
	e := old
	e.Changed = ""
	if right {
		e.State = Fixed
	} else if err := s.renew(ctx, t, &e); err != nil {
		return Thread{}, err
	}
	return s.sorted(ctx, v, t, old, e)
}

// report returns a report that the viewer can open.
func (s *Service) report(ctx context.Context, v access.Viewer, x id.ID) (t thread, e erratum, err error) {
	t, err = s.place(ctx, v, x)
	switch {
	case err != nil:
		return t, e, err
	case t.Kind != Erratum || !t.Deleted.IsZero():
		return t, e, errGone
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		e, err = tx.One[erratum](errata+"WHERE e.thread = ?", x)
		return err
	})
	return t, e, err
}

// renew takes the text that is in the book now as the one with the error.
func (s *Service) renew(ctx context.Context, t thread, e *erratum) error {
	e.Changed = ""
	if s.opt.Passage == nil {
		return nil
	}
	p, err := s.opt.Passage(ctx, t.About, e.Lang)
	if err != nil || p.Edition == "" {
		return err
	}
	e.Edition, e.Sum = p.Edition, p.sum(t.About, e.Quote)
	return nil
}

// sorted stores the new state of a report. Another change in the same moment wins.
func (s *Service) sorted(ctx context.Context, v access.Viewer, t thread, old, e erratum) (Thread, error) {
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Thread{}, err
	}
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE discuss_erratum SET state = ?, issue = ?, edition = ?, sum = ?, checked = ?, changed = ? WHERE thread = ? AND state = ? AND issue = ? AND changed = ?",
			e.State, e.Issue, e.Edition, e.Sum, e.Edition, e.Changed, t.ID, old.State, old.Issue, old.Changed)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.New(errs.Conflict, "somebody else sorted this report in the same moment. Look at it again")
		}
		if e.State == old.State {
			return nil
		}
		return s.asked(tx, "thread.sorted", v.User, t, Details{State: e.State})
	})
	if err != nil {
		return Thread{}, err
	}
	return s.showThread(ctx, v, t)
}

// issue checks the address of an issue.
func issue(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(address) > 500 {
		return "", errs.Field("issue", "write the address of the issue, as https://github.com/owner/book/issues/12")
	}
	return u.String(), nil
}

// Reports returns the newest unfinished reports about some things, for the page of a thing.
func (s *Service) Reports(ctx context.Context, v access.Viewer, things []ref.Ref, limit int) ([]Thread, error) {
	if len(things) == 0 || s.opt.Passage == nil {
		return nil, nil
	}
	list, err := s.list(ctx, v, "= 'erratum'", "t.about <> '' AND t.about {{in texts}} AND "+withErratum+unfinished+") ORDER BY t.active DESC LIMIT ?", db.List(words(things)), min(limit, mostNamed))
	if err != nil {
		return nil, err
	}
	return s.threads(ctx, v, list)
}

const withErratum = "EXISTS (SELECT 1 FROM discuss_erratum e WHERE e.thread = t.id AND "

// errata returns the reports of threads.
func (s *Service) errata(ctx context.Context, rows []thread) (map[id.ID]erratum, error) {
	var ids []id.ID
	for _, t := range rows {
		if t.Kind == Erratum {
			ids = append(ids, t.ID)
		}
	}
	out := make(map[id.ID]erratum, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[erratum](errata+"WHERE e.thread {{in ids}}", db.List(ids))
		for _, e := range list {
			out[e.Thread] = e
		}
		return err
	})
}

// headings returns the titles of the things that threads without a title are about.
func (s *Service) headings(ctx context.Context, v access.Viewer, things []ref.Ref) (map[ref.Ref]string, error) {
	out := make(map[ref.Ref]string, len(things))
	if len(things) == 0 || s.opt.Cards == nil {
		return out, nil
	}
	cards, err := s.opt.Cards(access.With(ctx, v), things)
	for r, c := range cards {
		out[r] = c.Heading()
	}
	return out, err
}

// Jobs returns the job that looks for changes in the books.
func (s *Service) Jobs() []job.Job {
	if s.opt.Passage == nil {
		return nil
	}
	return []job.Job{{Name: "discuss.errata", When: job.Every(time.Hour), Run: s.Revise}}
}

// Revise compares the unfinished reports with the current editions of their books. A report whose text changed asks if it is right now.
func (s *Service) Revise(ctx context.Context) error {
	type waiting struct {
		Thread                    id.ID
		About                     ref.Ref
		Lang, Quote, Sum, Checked string
	}
	const page = 200
	editions := map[string]string{} // the current one of each subject
	for after := id.ID(0); ; {
		var list []waiting
		err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
			list, err = tx.All[waiting]("SELECT e.thread, t.about, e.lang, e.quote, e.sum, e.checked FROM discuss_erratum e JOIN discuss_thread t ON t.id = e.thread WHERE "+unfinished+" AND e.changed = '' AND t.deleted = 0 AND e.thread > ? ORDER BY e.thread LIMIT ?", after, page)
			return err
		})
		if err != nil || len(list) == 0 {
			return err
		}
		same := map[string][]id.ID{} // by edition
		for _, w := range list {
			after = w.Thread
			subject := w.About.Subject()
			if e, ok := editions[subject]; ok && (e == "" || e == w.Checked) {
				continue
			}
			p, err := s.opt.Passage(ctx, w.About, w.Lang)
			if err != nil {
				return err
			}
			editions[subject] = p.Edition
			switch {
			case p.Edition == "" || p.Edition == w.Checked:
			case p.changed(w.Sum, w.Quote):
				if err := s.revised(ctx, w.Thread, w.Sum, p.Edition); err != nil {
					return err
				}
			default:
				same[p.Edition] = append(same[p.Edition], w.Thread)
			}
		}
		err = s.db.Write(ctx, func(tx *db.Tx) error {
			for edition, ids := range same {
				if _, err := tx.Exec("UPDATE discuss_erratum SET checked = ? WHERE thread {{in ids}}", edition, db.List(ids)); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
}

// revised notes that an edition has another text for a report, when nobody finished it in the meantime.
func (s *Service) revised(ctx context.Context, x id.ID, sum, edition string) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		t, err := threadRow(tx, x)
		if errs.KindOf(err) == errs.NotFound || err == nil && !t.Deleted.IsZero() {
			return nil
		}
		if err != nil {
			return err
		}
		n, err := tx.Exec("UPDATE discuss_erratum SET checked = ?, changed = ? WHERE thread = ? AND sum = ? AND changed = '' AND state IN ('open', 'accepted')", edition, edition, x, sum)
		if err != nil || n == 0 {
			return err
		}
		e, err := tx.One[erratum](errata+"WHERE e.thread = ?", x)
		if err != nil {
			return err
		}
		return s.asked(tx, "thread.revised", 0, t, Details{State: e.State, Edition: edition})
	})
}

// Quote returns the words of a book as HTML, with their formulas.
func (s *Service) Quote(words string) string { return s.html.Quote(words) }
