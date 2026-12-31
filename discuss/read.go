package discuss

import (
	"cmp"
	"context"
	"html"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The number of things on a page.
const (
	pageSize  = 30 // questions in a list
	talkSize  = 30 // answers on a page of a question, with all their replies
	mostNamed = 20 // questions in the box on the page of a thing
)

// Get returns one question. A hidden or deleted one has no text.
func (s *Service) Get(ctx context.Context, v access.Viewer, x id.ID) (Thread, error) {
	t, err := s.place(ctx, v, x)
	if err != nil {
		return Thread{}, err
	}
	return s.showThread(ctx, v, t)
}

// Query says which questions a list has. The zero value has all of them.
type Query struct {
	About  []ref.Ref // the names of one thing, or of more things
	Open   bool      // only the questions without a marked answer
	By     id.ID     // only the questions of one person
	Before id.ID     // Next of the page before
	Talks  bool      // the talks about prompts, and no questions. Open and By have no meaning then
	Errors bool      // the reports of errors, and no questions. Open means the ones that need work
	Proofs bool      // the proofs that other people check, and no questions. Open means the ones that need a reader
	Near   bool      // the open questions that the viewer can perhaps answer, the oldest one first. Before is the last one of the page before, and the other fields have no meaning then
	All    bool      // the questions, the reports and the proofs. Open has no meaning then

	Channel id.ID // the threads of one channel, and Talks to All have no meaning then. Without it, no thread of a channel is there
}

// List is a page of questions, the one with the newest text first.
type List struct {
	Threads []Thread
	Next    id.ID // give it to the next call as Before. It is zero at the end
}

// List returns the questions that the viewer can read. Questions of people whom the viewer blocked or muted are not there.
func (s *Service) List(ctx context.Context, v access.Viewer, q Query) (List, error) {
	if q.Near {
		return s.nearPage(ctx, v, q.Before)
	}
	if q.Before <= 0 {
		q.Before = math.MaxInt64
	}
	if q.Channel != 0 {
		return s.forumPage(ctx, v, q)
	}
	where, args := "t.active < ?", []any{q.Before}
	if q.By != 0 {
		where, args = where+" AND t.author = ?", append(args, q.By)
	}
	if q.About != nil {
		about, more, err := s.named(ctx, v, q)
		if err != nil {
			return List{}, err
		}
		where, args = where+" AND "+about, append(args, more...)
	}
	kind := "= 'question'"
	switch {
	case q.Talks:
		kind, where = "= 'talk'", where+" AND t.answers > 0"
	case q.All:
		kind = "IN ('question', 'erratum', 'proof')"
	case q.Proofs:
		kind = "= 'proof'"
		if q.Open {
			where += " AND " + unchecked
		}
	case q.Errors:
		kind = "= 'erratum'"
		if q.Open {
			where += " AND " + withErratum + unfinished + ")"
		}
	case q.Open:
		where += " AND t.marked = 0"
	}
	list, err := s.list(ctx, v, kind, where+" ORDER BY t.active DESC LIMIT ?", append(args, pageSize+1)...)
	if err != nil {
		return List{}, err
	}
	list, next := cut(list)
	if q.Talks {
		if list, err = s.enterAll(ctx, v, list); err != nil {
			return List{}, err
		}
	}
	out, err := s.threads(ctx, v, list)
	return List{out, next}, err
}

// cut takes the threads of one page from the ones that a query found, and returns where the next page starts.
func cut(list []thread) ([]thread, id.ID) {
	if len(list) <= pageSize {
		return list, 0
	}
	return list[:pageSize], list[pageSize-1].Active
}

// Named returns the newest questions about some things, or with their names in the text, for a box on the page of a thing. The ones in the language of the viewer come first.
func (s *Service) Named(ctx context.Context, v access.Viewer, things []ref.Ref, limit int) ([]Thread, error) {
	if len(things) == 0 {
		return nil, nil
	}
	about, args, err := s.named(ctx, v, Query{About: things})
	if err != nil {
		return nil, err
	}
	list, err := s.list(ctx, v, "= 'question'", about+" ORDER BY CASE WHEN t.lang = ? THEN 0 ELSE 1 END, t.active DESC LIMIT ?", append(args, v.Lang, min(limit, mostNamed))...)
	if err != nil {
		return nil, err
	}
	return s.threads(ctx, v, list)
}

// named is the condition in SQL for the threads about some things. A question can also name the thing in its text. A report and a proof are about one thing only.
func (s *Service) named(ctx context.Context, v access.Viewer, q Query) (where string, args []any, err error) {
	where, args = "t.about <> '' AND t.about {{in texts}}", []any{db.List(words(q.About))}
	if s.opt.Mentions == nil || q.Talks || q.Errors || q.Proofs || q.All {
		return where, args, nil
	}
	list, err := s.opt.Mentions(ctx, v, q.About)
	if len(list) > 0 {
		where, args = "(("+where+") OR t.id {{in ids}})", append(args, db.List(list))
	}
	return where, args, err
}

// Some returns the questions, reports and proofs with these ids that the viewer can read, the newest one first.
func (s *Service) Some(ctx context.Context, v access.Viewer, ids []id.ID) ([]Thread, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := s.list(ctx, v, "IN ('question', 'erratum', 'proof')", "t.id {{in ids}} ORDER BY t.id DESC", db.List(ids))
	if err != nil {
		return nil, err
	}
	return s.threads(ctx, v, list)
}

// Newest returns the questions in the order in which people asked them, the newest first, for a list with things of other features. People has the ones who asked, and it is nil for the questions of everybody. A page starts after the question Before, and Next is the last question of the page.
func (s *Service) Newest(ctx context.Context, v access.Viewer, people []id.ID, before id.ID) (List, error) {
	if before <= 0 {
		before = math.MaxInt64
	}
	where, args := "t.id < ?", []any{before}
	if people != nil {
		where, args = where+" AND t.author {{in ids}}", append(args, db.List(people))
	}
	list, err := s.list(ctx, v, "= 'question'", where+" ORDER BY t.id DESC LIMIT ?", append(args, pageSize+1)...)
	if err != nil {
		return List{}, err
	}
	var next id.ID
	if len(list) > pageSize {
		list, next = list[:pageSize], list[pageSize-1].ID
	}
	out, err := s.threads(ctx, v, list)
	return List{out, next}, err
}

func words(refs []ref.Ref) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.String()
	}
	return out
}

// list reads threads for a list. The kind is a condition in SQL. A hidden question is only there for its author. The threads of channels are not there, because only the channel says who can read them.
func (s *Service) list(ctx context.Context, v access.Viewer, kind, where string, args ...any) (list []thread, err error) {
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	filter, more := v.Where("t")
	all := slices.Concat([]any{v.User, db.List(hidden)}, more, args)
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.kind "+kind+" AND t.channel = 0 AND t.deleted = 0 AND (t.hidden = 0 OR t.author = ?) AND NOT (t.author {{in ids}}) AND "+filter+" AND "+where, all...)
		return err
	})
	return list, err
}

// hidden returns the people whom the viewer does not see.
func (s *Service) hidden(ctx context.Context, v access.Viewer) ([]id.ID, error) {
	if !v.SignedIn() {
		return []id.ID{}, nil
	}
	list, err := s.opt.People.Hidden(ctx, v.User)
	return append([]id.ID{}, list...), err
}

// unseen returns the people whose texts are not on a page for the viewer. A person who looks after a channel sees all texts in it.
func (s *Service) unseen(ctx context.Context, v access.Viewer, f *Forum) ([]id.ID, error) {
	if f != nil && f.Rights.Delete {
		return []id.ID{}, nil
	}
	return s.hidden(ctx, v)
}

// Answer is an answer with all its replies, the oldest one first.
type Answer struct {
	Comment
	Replies []Comment `json:"replies"`
}

// Talk is a page of a question. The question itself is on each page.
type Talk struct {
	Thread  Thread   `json:"thread"`
	Answers []Answer `json:"answers"`
	Page    int      `json:"page"` // from 1
	Pages   int      `json:"pages"`
}

// Comments returns the answers and the replies of the page, for Service.Finish.
func (t *Talk) Comments() (list []*Comment) {
	for i := range t.Answers {
		a := &t.Answers[i]
		list = append(list, &a.Comment)
		for j := range a.Replies {
			list = append(list, &a.Replies[j])
		}
	}
	return list
}

// Talk returns a question with a page of its answers. The marked answer is the first one. For an exercise, hints come next, and the answers that give the solution are at the end. In each of these groups, an answer that helped more people comes first, and then the older one. For a proof, the checks of its current version are the first ones, and all of them are on the first page.
func (s *Service) Talk(ctx context.Context, v access.Viewer, x id.ID, page int) (Talk, error) {
	t, err := s.place(ctx, v, x)
	if err != nil {
		return Talk{}, err
	}
	return s.talk(ctx, v, t, page)
}

func (s *Service) talk(ctx context.Context, v access.Viewer, t thread, page int) (Talk, error) {
	hidden, err := s.unseen(ctx, v, t.forum)
	if err != nil {
		return Talk{}, err
	}
	order, err := s.order(ctx, v, t, hidden)
	if err != nil {
		return Talk{}, err
	}
	out := Talk{Answers: []Answer{}, Pages: max(1, (len(order)+talkSize-1)/talkSize)}
	out.Page = min(max(page, 1), out.Pages)
	if out.Thread, err = s.showThread(ctx, v, t); err != nil {
		return Talk{}, err
	}
	first := (out.Page - 1) * talkSize
	order = order[first:min(first+talkSize, len(order))]
	if len(order) == 0 {
		return out, nil
	}
	var list []comment
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[comment]("SELECT "+comments+" FROM discuss_comment c WHERE c.thread = ? AND (c.id {{in ids}} OR c.reply_to {{in ids}}) AND NOT (c.author {{in ids}}) ORDER BY c.id", t.ID, db.List(order), db.List(order), db.List(hidden))
		return err
	})
	if err != nil {
		return Talk{}, err
	}
	shown, err := s.comments(ctx, v, t, list)
	if err != nil {
		return Talk{}, err
	}
	out.Answers = make([]Answer, len(order))
	at := map[id.ID]int{}
	for i, x := range order {
		at[x], out.Answers[i].Replies = i, []Comment{}
	}
	for _, c := range shown {
		if c.ReplyTo == 0 {
			out.Answers[at[c.ID]].Comment = c
		} else if a := &out.Answers[at[c.ReplyTo]]; !c.Hidden || c.Text != "" {
			a.Replies = append(a.Replies, c)
		}
	}
	return out, nil
}

// order returns the answers of a question, or the comments of a room, in the order of the page. Comments have the order of time.
func (s *Service) order(ctx context.Context, v access.Viewer, t thread, hidden []id.ID) ([]id.ID, error) {
	type answer struct {
		ID, Author id.ID
		Gives      Gives
		Hidden     bool
		Replies    int
		Current    bool // a check of the current version of a proof
		helped     int
	}
	var list []answer
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[answer]("SELECT c.id, c.author, c.gives, c.hidden, (SELECT COUNT(*) FROM discuss_comment r WHERE r.thread = c.thread AND r.reply_to = c.id) AS replies, (SELECT COUNT(*) FROM discuss_check k JOIN discuss_proof p ON p.thread = k.thread AND p.version = k.version WHERE k.comment = c.id) AS current FROM discuss_comment c WHERE c.thread = ? AND c.reply_to = 0 AND NOT (c.author {{in ids}}) ORDER BY c.id", t.ID, db.List(hidden))
		return err
	})
	if err != nil {
		return nil, err
	}
	// A hidden answer needs a place only for its replies.
	list = slices.DeleteFunc(list, func(a answer) bool { return a.Hidden && a.Replies == 0 && (a.Author != v.User || !v.SignedIn()) })
	if s.opt.Helped != nil && len(list) > 1 && t.Kind == Question {
		refs := make([]ref.Ref, len(list))
		for i, a := range list {
			refs[i] = ref.Of(ref.Comment, a.ID)
		}
		helped, err := s.opt.Helped(access.With(ctx, v), refs)
		if err != nil {
			return nil, err
		}
		for i := range list {
			list[i].helped = helped[refs[i]]
		}
	}
	group := func(a answer) int {
		switch {
		case a.Current || t.Kind == Question && a.ID == t.Marked:
			return 0
		case a.Gives == Hint:
			return 1
		case a.Gives == Solution:
			return 3
		}
		return 2
	}
	slices.SortStableFunc(list, func(a, b answer) int {
		return cmp.Or(cmp.Compare(group(a), group(b)), cmp.Compare(b.helped, a.helped))
	})
	out := make([]id.ID, len(list))
	for i, a := range list {
		out[i] = a.ID
	}
	return out, nil
}

// Locate returns the address of the question or the room that has a text, and the number of its page.
func (s *Service) Locate(ctx context.Context, v access.Viewer, x id.ID) (address string, page int, err error) {
	c, t, err := s.both(ctx, v, x)
	if err != nil {
		return "", 0, err
	}
	hidden, err := s.unseen(ctx, v, t.forum)
	if err != nil {
		return "", 0, err
	}
	order, err := s.order(ctx, v, t, hidden)
	if err != nil {
		return "", 0, err
	}
	return Thread{ID: t.ID, Kind: t.Kind, About: t.About, N: t.Place}.URL(), max(0, slices.Index(order, cmp.Or(c.ReplyTo, c.ID)))/talkSize + 1, nil
}

// Comment returns one answer or reply.
func (s *Service) Comment(ctx context.Context, v access.Viewer, x id.ID) (Comment, error) {
	c, t, err := s.both(ctx, v, x)
	if err != nil {
		return Comment{}, err
	}
	if c.Hidden && (c.Author != v.User || !v.SignedIn()) {
		return Comment{}, errNoText
	}
	return s.showComment(ctx, v, t, c)
}

func (s *Service) showThread(ctx context.Context, v access.Viewer, t thread) (Thread, error) {
	list, err := s.threads(ctx, v, []thread{t})
	if err != nil {
		return Thread{}, err
	}
	return list[0], nil
}

// threads makes questions ready for a viewer.
func (s *Service) threads(ctx context.Context, v access.Viewer, rows []thread) ([]Thread, error) {
	people := make([]id.ID, len(rows))
	for i, t := range rows {
		people[i] = t.Author
	}
	persons, err := s.people(ctx, people)
	if err != nil {
		return nil, err
	}
	errata, err := s.errata(ctx, rows)
	if err != nil {
		return nil, err
	}
	proofs, err := s.standings(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := make([]Thread, len(rows))
	for i, t := range rows {
		o := Thread{ID: t.ID, Kind: t.Kind, About: t.About, N: t.Place, Answers: t.Answers, Marked: t.Marked, Active: t.Active, Hidden: t.Hidden, Closed: t.Closed, Channel: t.Channel, May: t.may()}
		if t.ID != 0 {
			o.At = t.ID.Time()
		}
		if e, ok := errata[t.ID]; ok {
			o.Error = &Report{State: e.State, Edition: e.Edition, Lang: e.Lang, Issue: e.Issue, Changed: e.Changed}
		}
		if p, ok := proofs[t.ID]; ok {
			o.Proof = &Standing{Stage: p.Stage, Verdict: p.Verdict, Version: p.Version, Hint: p.Hint}
		}
		person, ok := persons[t.Author]
		switch {
		case t.Kind.Room():
			o.Title, o.Heading, o.HTML, o.Card, o.Owner, o.Private = t.Title, html.EscapeString(t.Title), t.HTML, t.card, t.owner, t.Audience != access.Everybody
		case !ok || !t.Deleted.IsZero():
			o.Removed = true
		case !t.Hidden || t.Author == v.User:
			if t.HTMLVersion != doc.Version {
				t.HTML, _ = s.draw(t.Kind, t.Body)
				t.TriedHTML, _ = s.render(t.Tried)
			}
			o.Author, o.Title, o.Heading, o.Text, o.HTML, o.Tried, o.TriedHTML = person, t.Title, s.heading(t.Title), t.Body, t.HTML, t.Tried, t.TriedHTML
			o.Lang, o.Version, o.Edited = t.Lang, t.Version, t.Edited
			if e, ok := errata[t.ID]; ok {
				o.Error.Quote, o.Error.QuoteHTML = e.Quote, s.html.Quote(e.Quote)
			}
		}
		out[i] = o
	}
	return out, nil
}

func (s *Service) people(ctx context.Context, list []id.ID) (map[id.ID]access.Person, error) {
	slices.Sort(list)
	return s.opt.People.People(ctx, slices.Compact(list))
}

func (s *Service) showComment(ctx context.Context, v access.Viewer, t thread, c comment) (Comment, error) {
	list, err := s.comments(ctx, v, t, []comment{c})
	if err != nil {
		return Comment{}, err
	}
	return list[0], nil
}

// comments makes the answers and replies of a question ready for a viewer.
func (s *Service) comments(ctx context.Context, v access.Viewer, t thread, rows []comment) ([]Comment, error) {
	people := make([]id.ID, len(rows))
	for i, c := range rows {
		people[i] = c.Author
	}
	persons, err := s.people(ctx, people)
	if err != nil {
		return nil, err
	}
	judged, err := s.judged(ctx, t, rows)
	if err != nil {
		return nil, err
	}
	out := make([]Comment, len(rows))
	for i, c := range rows {
		o := Comment{ID: c.ID, Thread: c.Thread, ReplyTo: c.ReplyTo, Marked: c.ID == t.Marked, At: c.ID.Time(), Hidden: c.Hidden}
		person, ok := persons[c.Author]
		switch {
		case !ok || !c.Deleted.IsZero():
			o.Removed = true
		case !c.Hidden || c.Author == v.User:
			if c.HTMLVersion != doc.Version {
				c.HTML, _ = s.render(c.Body)
			}
			o.Author, o.Gives, o.Text, o.HTML, o.Lang, o.Version, o.Edited = person, c.Gives, c.Body, c.HTML, c.Lang, c.Version, c.Edited
			if j, ok := judged[c.ID]; ok {
				o.Check = s.shown(j, c.HTMLVersion != doc.Version)
			}
		}
		out[i] = o
	}
	return out, nil
}

// Version is one text of a question or a comment in time.
type Version struct {
	N         int       `json:"n"`
	Title     string    `json:"title,omitzero"` // only for a question
	Heading   string    `json:"title_html,omitzero"`
	Text      string    `json:"text"`
	HTML      string    `json:"html"`
	Tried     string    `json:"tried,omitzero"`
	TriedHTML string    `json:"tried_html,omitzero"`
	Verdict   Verdict   `json:"verdict,omitzero"` // only for a check
	At        time.Time `json:"at"`
}

// Versions returns all texts of a question, the first one first and the current one last.
func (s *Service) Versions(ctx context.Context, v access.Viewer, x id.ID) ([]Version, error) {
	t, err := s.Get(ctx, v, x)
	if err != nil {
		return nil, err
	}
	if t.Version == 0 {
		return nil, errGone
	}
	at := t.Edited
	if at.IsZero() {
		at = t.At
	}
	if t.Kind == Erratum {
		t.Title, t.Heading = "", "" // it comes from the text
	}
	if t.Kind == Proof {
		t.HTML = strings.Join(doc.Steps(t.HTML), "")
	}
	return s.versions(ctx, x, Version{N: t.Version, Title: t.Title, Heading: t.Heading, Text: t.Text, HTML: t.HTML, Tried: t.Tried, TriedHTML: t.TriedHTML, At: at})
}

// CommentVersions returns all texts of an answer or a reply, the first one first and the current one last. The ones of a check have its remarks, below the numbers of the steps.
func (s *Service) CommentVersions(ctx context.Context, v access.Viewer, x id.ID) ([]Version, error) {
	c, err := s.Comment(ctx, v, x)
	if err != nil {
		return nil, err
	}
	at := c.Edited
	if at.IsZero() {
		at = c.At
	}
	last := Version{N: c.Version, Text: c.Text, HTML: c.HTML, At: at}
	if k := c.Check; k != nil {
		list := make([]remark, len(k.Remarks))
		for i, r := range k.Remarks {
			list[i] = remark{Step: r.Step, Body: r.Text}
		}
		last.Verdict, last.Text = k.Verdict, whole(c.Text, list)
		last.HTML, _ = s.render(last.Text)
	}
	out, err := s.versions(ctx, x, last)
	if c.Check != nil {
		for i := range out[:max(0, len(out)-1)] {
			out[i].Verdict, out[i].Title, out[i].Heading = Verdict(out[i].Title), "", ""
		}
	}
	return out, err
}

type version struct {
	Thing id.ID
	N     int
	Title string
	Body  string
	Tried string
	At    time.Time
}

const versions = "SELECT v.thing, v.n, v.title, v.body, v.tried, v.at FROM discuss_version v "

func (s *Service) versions(ctx context.Context, thing id.ID, last Version) ([]Version, error) {
	var old []version
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		old, err = tx.All[version](versions+"WHERE v.thing = ? AND v.n < ? ORDER BY v.n", thing, last.N)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(old)+1)
	for _, o := range old {
		n := Version{N: o.N, Title: o.Title, Text: o.Body, Tried: o.Tried, At: o.At}
		n.HTML, _ = s.render(o.Body)
		n.TriedHTML, _ = s.render(o.Tried)
		if o.Title != "" {
			n.Heading = s.heading(o.Title)
		}
		out = append(out, n)
	}
	return append(out, last), nil
}

// Preview returns the HTML of a text that is not published yet.
func (s *Service) Preview(ctx context.Context, view doc.View, body string) (string, error) {
	body, err := text("text", body, MaxText)
	if err != nil {
		return "", err
	}
	html, _ := s.render(body)
	return html, doc.Finish(ctx, s.opt.Cards, view, &html)
}

// Finish fills the references in texts for the viewer of the context, and the cards of the things that the questions are about. It also divides the proofs in their steps. The view has the words of the page.
func (s *Service) Finish(ctx context.Context, view doc.View, list []*Thread, more ...*Comment) error {
	var refs []ref.Ref
	var texts []*string
	for _, t := range list {
		texts = append(texts, &t.HTML, &t.TriedHTML)
		if !t.About.IsZero() && t.Card == nil {
			refs = append(refs, t.About)
		}
	}
	for _, c := range more {
		texts = append(texts, &c.HTML)
		if c.Check != nil {
			for i := range c.Check.Remarks {
				texts = append(texts, &c.Check.Remarks[i].HTML)
			}
		}
	}
	for _, t := range texts {
		refs = append(refs, doc.Marks(*t)...)
	}
	if len(refs) > 0 && s.opt.Cards != nil {
		cards, err := s.opt.Cards(ctx, refs)
		if err != nil {
			return err
		}
		view.Cards = cards
	}
	for _, t := range list {
		if c, ok := view.Cards[t.About]; ok && !t.About.IsZero() && t.Card == nil {
			t.Card = &c
		}
	}
	if err := doc.Finish(ctx, nil, view, texts...); err != nil {
		return err
	}
	for _, t := range list {
		if t.Proof != nil && t.Proof.Steps == nil {
			t.Proof.Steps = doc.Steps(t.HTML)
			t.HTML = strings.Join(t.Proof.Steps, "")
		}
	}
	return nil
}

// FinishVersions fills the references in the texts of a history.
func (s *Service) FinishVersions(ctx context.Context, view doc.View, list []Version) error {
	texts := make([]*string, 0, 2*len(list))
	for i := range list {
		texts = append(texts, &list[i].HTML, &list[i].TriedHTML)
	}
	return doc.Finish(ctx, s.opt.Cards, view, texts...)
}
