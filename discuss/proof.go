package discuss

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Proof is the proof of a learner that waits for a check, or that has one. It is about an exercise. Everybody else can check it: they write remarks on its steps, and they give a verdict.
const Proof Kind = "proof"

// Stage says how far the check of a proof is.
type Stage string

// The stages of a proof. The first and the last one are for a proof that needs a reader.
const (
	Waiting  Stage = "waiting"  // no check decides about this version
	Checked  Stage = "checked"  // the checks have a verdict
	Disputed Stage = "disputed" // as many readers say yes as no
)

// Verdict is what a reader says about a proof.
type Verdict string

// The verdicts. A gap is a small thing that is missing, and the idea is right.
const (
	Correct Verdict = "correct"
	Gap     Verdict = "gap"
	Wrong   Verdict = "wrong"
	Unsure  Verdict = "unsure" // the reader cannot tell. It decides nothing
)

// side returns 1 for a proof that holds, -1 for one that does not, and 0 for no decision.
func (v Verdict) side() int {
	switch v {
	case Correct, Gap:
		return 1
	case Wrong:
		return -1
	}
	return 0
}

// fault says that the author of the proof can agree with the verdict, and that this decides. Nobody can do it for a verdict that says that all is right.
func (v Verdict) fault() bool { return v == Gap || v == Wrong }

// The largest numbers of a proof.
const (
	MaxProof   = 20000 // characters in a proof
	MaxRemarks = 50    // remarks in one check
	MaxChecks  = 20    // checks of one version of a proof
)

// Standing is what a proof has more than a question.
type Standing struct {
	Stage   Stage    `json:"stage"`
	Verdict Verdict  `json:"verdict,omitzero"` // of the checks together
	Version int      `json:"version"`          // the version of the proof. Send it back with a check
	Hint    bool     `json:"hint,omitzero"`    // the author read a hint for the exercise
	Steps   []string `json:"steps,omitzero"`   // the HTML of each step, after Finish
}

// Check is what a check has more than a comment.
type Check struct {
	Verdict   Verdict  `json:"verdict"`
	Version   int      `json:"version"`            // the version of the proof that the reader saw
	Old       bool     `json:"old,omitzero"`       // the proof has a newer version
	Confirmed bool     `json:"confirmed,omitzero"` // another reader has the same opinion, or the author agrees
	Remarks   []Remark `json:"remarks"`
}

// Remark is what a reader says about one step of a proof.
type Remark struct {
	Step int    `json:"step"` // from 1
	Text string `json:"text"`
	HTML string `json:"html,omitzero"`
}

// Attempt is the work of a person on an exercise, as the practice has it.
type Attempt struct {
	Exercise ref.Ref
	Text     string // empty when the person cannot give this work to other people
	Hint     bool   // the person read a hint
}

type standing struct {
	Thread  id.ID
	Attempt id.ID
	Version int
	Hint    bool
	Stage   Stage `db:"state"`
	Verdict Verdict
}

const proofs = "SELECT p.thread, p.attempt, p.version, p.hint, p.state, p.verdict FROM discuss_proof p "

type check struct {
	Comment   id.ID
	Thread    id.ID
	Person    id.ID
	Verdict   Verdict
	Version   int
	Confirmed int
}

const checks = "SELECT k.comment, k.thread, k.person, k.verdict, k.version, k.confirmed FROM discuss_check k "

type remark struct {
	Comment id.ID
	Step    int
	Body    string
	HTML    string
}

const remarks = "SELECT r.comment, r.step, r.body, r.html FROM discuss_remark r "

const (
	unchecked  = "EXISTS (SELECT 1 FROM discuss_proof p WHERE p.thread = t.id AND p.state IN ('waiting', 'disputed'))"
	noStanding = "DELETE FROM discuss_proof WHERE thread "
)

var (
	errNoProofs = errs.New(errs.Off, "this site has no checks of proofs")
	errNoProof  = errs.Field("text", "the proof has no text")
	errNewProof = errs.New(errs.Conflict, "the proof has a new version. Read it, and look at your remarks again")
	errAsCheck  = errs.New(errs.Invalid, "this text is a check. Change it together with its verdict")
)

// Submission is a proof that its author gives to other people for a check. The text is the one of an attempt.
type Submission struct {
	Attempt id.ID  `json:"attempt"`
	Tried   string `json:"tried"` // what the readers must look at, as a step that the author does not trust
	Lang    string `json:"lang"`  // the language of the proof, as "en"
}

// Attempt returns the work of the viewer that a proof can come from.
func (s *Service) Attempt(ctx context.Context, v access.Viewer, x id.ID) (Attempt, error) {
	switch {
	case s.opt.Attempt == nil:
		return Attempt{}, errNoProofs
	case !v.SignedIn():
		return Attempt{}, errs.New(errs.SignIn, "sign in to write")
	}
	a, err := s.opt.Attempt(access.With(ctx, v), x)
	if err == nil && strings.TrimSpace(a.Text) == "" {
		err = errs.New(errs.Invalid, "only a finished work with a text can go to other people")
	}
	return a, err
}

// Steps returns the HTML of each step of a proof that is not published yet.
func (s *Service) Steps(ctx context.Context, view doc.View, body string) ([]string, error) {
	body, err := text("text", body, MaxProof)
	if err != nil {
		return nil, err
	}
	html, _ := s.draw(Proof, body)
	err = doc.Finish(ctx, s.opt.Cards, view, &html)
	return doc.Steps(html), err
}

// draw makes the HTML of the text of a thread. The one of a proof has marks between its steps.
func (s *Service) draw(kind Kind, body string) (string, *doc.Doc) {
	if kind != Proof {
		return s.render(body)
	}
	d, _ := doc.Parse(body, s.profile)
	html, _ := s.html.RenderSteps(d)
	return html, d
}

// Submit publishes the proof of an attempt. It is a copy, so a later change of one of them does not change the other one. An attempt can be there only once.
func (s *Service) Submit(ctx context.Context, v access.Viewer, n Submission) (Thread, error) {
	if s.opt.Attempt == nil {
		return Thread{}, errNoProofs
	}
	if err := s.mayWrite(ctx, v); err != nil {
		return Thread{}, err
	}
	a, err := s.Attempt(ctx, v, n.Attempt)
	if err != nil {
		return Thread{}, err
	}
	t := thread{Kind: Proof, About: a.Exercise}
	if t.Body, err = text("text", a.Text, MaxProof); err != nil {
		return Thread{}, err
	}
	if t.Tried, err = text("tried", n.Tried, MaxText); err != nil {
		return Thread{}, err
	}
	if t.Lang, err = language(v, n.Lang); err != nil {
		return Thread{}, err
	}
	if _, err := s.About(ctx, v, t.About); err != nil {
		return Thread{}, err
	}
	return s.publish(ctx, v, t, Details{Stage: Waiting, Hint: a.Hint}, func(tx *db.Tx, x id.ID) error {
		k, err := tx.Exec("INSERT INTO discuss_proof (thread, attempt, version, hint, state, verdict) VALUES (?, ?, 1, ?, ?, '') ON CONFLICT DO NOTHING", x, n.Attempt, a.Hint, Waiting)
		if err == nil && k == 0 {
			err = errs.New(errs.Conflict, "this work is with the readers already")
		}
		return err
	})
}

// Submitted returns the proof that came from an attempt of the viewer. It is zero when there is none.
func (s *Service) Submitted(ctx context.Context, v access.Viewer, attempt id.ID) (x id.ID, err error) {
	if !v.SignedIn() {
		return 0, nil
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[id.ID]("SELECT p.thread FROM discuss_proof p JOIN discuss_thread t ON t.id = p.thread WHERE p.attempt = ? AND t.author = ?", attempt, v.User)
		if len(list) > 0 {
			x = list[0]
		}
		return err
	})
	return x, err
}

// Checking is the check of a proof. A person has one check for a proof. A new one takes the place of the old one, whose text stays in the history.
type Checking struct {
	Verdict Verdict  `json:"verdict"`
	Text    string   `json:"text"` // about the whole proof. It can be empty when there are remarks, or when the proof is correct
	Remarks []Remark `json:"remarks"`
	Lang    string   `json:"lang"`
	Proof   int      `json:"proof"`   // the version of the proof that the reader saw
	Version int      `json:"version"` // the version of the check that the reader changes, or 0 for the first one
}

// clean returns the remarks in the order of the steps, without the empty ones.
func clean(list []Remark, steps int) ([]remark, error) {
	var out []remark
	for _, r := range list {
		body, err := text("remarks", r.Text, MaxReply)
		if err != nil {
			return nil, err
		}
		if body == "" {
			continue
		}
		if r.Step < 1 || r.Step > steps {
			return nil, errs.Field("remarks", "the proof has %d steps, and there is no step %d", steps, r.Step)
		}
		out = append(out, remark{Step: r.Step, Body: body})
	}
	slices.SortFunc(out, func(a, b remark) int { return cmp.Compare(a.Step, b.Step) })
	for i := range out {
		if i > 0 && out[i].Step == out[i-1].Step {
			return nil, errs.Field("remarks", "write one remark for a step")
		}
	}
	if len(out) > MaxRemarks {
		return nil, errs.Field("remarks", "a check has at most %d remarks, and yours has %d", MaxRemarks, len(out))
	}
	return out, nil
}

// whole puts the remarks of a check below its text, for the history and for the moderators.
func whole(body string, list []remark) string {
	var b strings.Builder
	b.WriteString(body)
	for _, r := range list {
		b.WriteString("\n\n**" + strconv.Itoa(r.Step) + "**\n\n" + r.Body)
	}
	return strings.TrimSpace(b.String())
}

// Check writes the check of the viewer, or changes it.
func (s *Service) Check(ctx context.Context, v access.Viewer, x id.ID, n Checking) (Comment, error) {
	if err := s.mayWrite(ctx, v); err != nil {
		return Comment{}, err
	}
	t, p, err := s.proof(ctx, v, x)
	switch {
	case err != nil:
		return Comment{}, err
	case t.Hidden:
		return Comment{}, errHidden
	case t.Author == v.User:
		return Comment{}, errs.New(errs.Denied, "another person must check your proof")
	case n.Proof != p.Version:
		return Comment{}, errNewProof
	}
	switch n.Verdict {
	case Correct, Gap, Wrong, Unsure:
	default:
		return Comment{}, errs.Field("verdict", "choose a verdict")
	}
	html := t.HTML
	if t.HTMLVersion != doc.Version {
		html, _ = s.draw(Proof, t.Body)
	}
	list, err := clean(n.Remarks, len(doc.Steps(html)))
	if err != nil {
		return Comment{}, err
	}
	body, err := text("text", n.Text, MaxText)
	if err != nil {
		return Comment{}, err
	}
	if body == "" && len(list) == 0 && n.Verdict != Correct {
		return Comment{}, errs.Field("text", "write a remark on a step, or write here what you found")
	}
	old, was, err := s.mine(ctx, v, x)
	if err != nil {
		return Comment{}, err
	}
	first := old.ID == 0
	c := old
	if first {
		c = comment{ID: s.opt.IDs.Next(), Thread: t.ID, Author: v.User}
	}
	switch {
	case n.Version != old.Version:
		return Comment{}, errChanged
	case !first && was.Version == p.Version && was.Verdict == n.Verdict && body == old.Body && slices.EqualFunc(list, was.remarks, func(a, b remark) bool { return a.Step == b.Step && a.Body == b.Body }):
		return s.showComment(ctx, v, t, old)
	}
	c.Body, c.HTMLVersion = body, doc.Version
	c.Version++
	if !first {
		c.Edited = s.now()
	}
	if first || n.Lang != "" {
		if c.Lang, err = language(v, n.Lang); err != nil {
			return Comment{}, err
		}
	}
	docs := make([]*doc.Doc, 1, len(list)+1)
	c.HTML, docs[0] = s.render(c.Body)
	for i := range list {
		html, d := s.render(list[i].Body)
		list[i].HTML = html
		docs = append(docs, d)
	}
	det := Details{Verdict: n.Verdict, Version: p.Version}
	if det.Mentions, err = s.mentions(ctx, v.User, docs...); err != nil {
		return Comment{}, err
	}
	cost := 1
	if first {
		cost = 2
	}
	if err := s.opt.Pace.Person(v.User, cost); err != nil {
		return Comment{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if first {
			if err := s.newcomer(tx, v, true); err != nil {
				return err
			}
		}
		if err := fits(tx, t, c); err != nil {
			return err
		}
		now, err := tx.All[standing](proofs+"WHERE p.thread = ?", t.ID)
		if err != nil {
			return err
		}
		if len(now) == 0 || now[0].Version != p.Version {
			return errNewProof
		}
		event := "comment.edited"
		if first {
			event = "comment.created"
			err = s.firstCheck(tx, c, n.Verdict, p.Version)
		} else {
			err = nextCheck(tx, c, old, was, n.Verdict, p.Version)
		}
		if err != nil {
			return err
		}
		for _, r := range list {
			if _, err := tx.Exec("INSERT INTO discuss_remark (comment, step, body, html) VALUES (?, ?, ?, ?)", c.ID, r.Step, r.Body, r.HTML); err != nil {
				return err
			}
		}
		if err := count(tx, t.ID); err != nil {
			return err
		}
		if err := s.said(tx, event, v.User, t, c, det, docs...); err != nil {
			return err
		}
		return s.settle(tx, t.ID)
	})
	if err != nil {
		return Comment{}, err
	}
	return s.showComment(ctx, v, t, c)
}

// firstCheck stores the first check of a person for a proof.
func (s *Service) firstCheck(tx *db.Tx, c comment, verdict Verdict, version int) error {
	n, err := tx.One[int]("SELECT COUNT(*) FROM discuss_check WHERE thread = ? AND version = ?", c.Thread, version)
	if err != nil {
		return err
	}
	if n >= MaxChecks {
		return errs.New(errs.Denied, "this proof has %d checks, and there is no room for more", n)
	}
	k, err := tx.Exec("INSERT INTO discuss_check (comment, thread, person, verdict, version, confirmed) VALUES (?, ?, ?, ?, ?, 0) ON CONFLICT DO NOTHING", c.ID, c.Thread, c.Author, verdict, version)
	if err == nil && k == 0 {
		err = errChanged // the person sent the form two times
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO discuss_comment (id, thread, reply_to, author, gives, body, html, html_v, lang, version, edited, hidden, deleted) VALUES (?, ?, 0, ?, '', ?, ?, ?, ?, ?, 0, 0, 0)",
		c.ID, c.Thread, c.Author, c.Body, c.HTML, c.HTMLVersion, c.Lang, c.Version)
	return err
}

// nextCheck puts a new check in the place of an old one.
func nextCheck(tx *db.Tx, c, old comment, was judged, verdict Verdict, version int) error {
	n, err := tx.Exec("UPDATE discuss_comment SET body = ?, html = ?, html_v = ?, lang = ?, version = ?, edited = ? WHERE id = ? AND version = ? AND deleted = 0",
		c.Body, c.HTML, c.HTMLVersion, c.Lang, c.Version, c.Edited, c.ID, old.Version)
	if err != nil {
		return err
	}
	if n == 0 {
		return errChanged
	}
	if err := keep(tx, old.ID, old.Version, string(was.Verdict), whole(old.Body, was.remarks), "", old.Edited); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE discuss_check SET verdict = ?, version = ? WHERE comment = ?", verdict, version, c.ID); err != nil {
		return err
	}
	if verdict != was.Verdict {
		// The author agreed with another verdict.
		if _, err := tx.Exec("UPDATE discuss_thread SET marked = 0 WHERE id = ? AND marked = ?", c.Thread, c.ID); err != nil {
			return err
		}
	}
	_, err = tx.Exec("DELETE FROM discuss_remark WHERE comment = ?", c.ID)
	return err
}

// settle finds the verdict of a proof from the checks of its current version, and says which of them are confirmed. It comes after each change of a check, and after count.
//
// The larger side has the verdict, and equal sides make a dispute. When the author agrees with a check that found a fault, that check has the verdict.
func (s *Service) settle(tx *db.Tx, x id.ID) error {
	found, err := tx.All[standing](proofs+"WHERE p.thread = ?", x)
	if err != nil || len(found) == 0 {
		return err
	}
	t, err := threadRow(tx, x)
	if err != nil {
		return err
	}
	votes, err := tx.All[vote](votesOf, x, found[0].Version)
	if err != nil {
		return err
	}
	old, p := found[0], found[0]
	n, sides := map[Verdict]int{}, map[int]int{}
	var agreed Verdict
	for _, k := range votes {
		if k.Hidden {
			continue
		}
		n[k.Verdict]++
		sides[k.Verdict.side()]++
		if k.Comment == t.Marked && k.Verdict.fault() {
			agreed = k.Verdict
		}
	}
	p.Stage, p.Verdict = Checked, agreed
	switch yes, no := sides[1], sides[-1]; {
	case agreed != "":
	case yes == 0 && no == 0:
		p.Stage = Waiting
	case yes == no:
		p.Stage = Disputed
	case no > yes:
		p.Verdict = Wrong
	case n[Correct] > n[Gap]:
		p.Verdict = Correct
	default:
		p.Verdict = Gap
	}
	none := []*doc.Doc{} // the events are about the exercise
	for _, k := range votes {
		side, before := k.Verdict.side(), k.Confirmed
		switch {
		case !k.Hidden && side != 0 && side == p.Verdict.side() && (sides[side] > 1 || k.Comment == t.Marked):
			k.Confirmed = p.Version
		case k.Confirmed == p.Version:
			k.Confirmed = 0
		}
		if k.Confirmed == before {
			continue
		}
		if _, err := tx.Exec("UPDATE discuss_check SET confirmed = ? WHERE comment = ?", k.Confirmed, k.Comment); err != nil {
			return err
		}
		if err := s.said(tx, "check.confirmed", 0, t, comment{ID: k.Comment, Author: k.Person, Hidden: k.Hidden}, Details{Confirmed: k.Confirmed > 0}, none...); err != nil {
			return err
		}
	}
	if p == old {
		return nil
	}
	if _, err := tx.Exec("UPDATE discuss_proof SET state = ?, verdict = ? WHERE thread = ?", p.Stage, p.Verdict, x); err != nil {
		return err
	}
	return s.asked(tx, "proof.checked", 0, t, Details{Stage: p.Stage, Verdict: p.Verdict, Hint: p.Hint, Version: p.Version}, none...)
}

type vote struct {
	check
	Hidden bool
}

const votesOf = "SELECT k.comment, k.thread, k.person, k.verdict, k.version, k.confirmed, c.hidden FROM discuss_check k JOIN discuss_comment c ON c.id = k.comment WHERE k.thread = ? AND k.version = ? ORDER BY k.comment"

// Tally is how a proof stands, with the checks that count for it.
type Tally struct {
	Version int // the version of the proof, or 0 when there is no such proof any more
	Stage   Stage
	Verdict Verdict
	Agreed  bool // the author agreed with the check that has the verdict
	Votes   []Vote
}

// Vote is one check of the current version of a proof.
type Vote struct {
	Comment id.ID
	Person  id.ID
	Verdict Verdict
}

// Sides returns the votes that are for the verdict of the proof and the ones that are against it. A reader who is not sure is on no side.
func (t Tally) Sides() (with, against []Vote) {
	for _, v := range t.Votes {
		switch v.Verdict.side() {
		case 0:
		case t.Verdict.side():
			with = append(with, v)
		default:
			against = append(against, v)
		}
	}
	return with, against
}

// Tally returns how a proof stands now, for the program and not for a page: it does not ask who can read the proof. A check that a moderator hid is not in it.
func (s *Service) Tally(ctx context.Context, x id.ID) (out Tally, err error) {
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		found, err := tx.All[standing](proofs+"WHERE p.thread = ?", x)
		if err != nil || len(found) == 0 {
			return err
		}
		t, err := threadRow(tx, x)
		if err != nil {
			return err
		}
		out = Tally{Version: found[0].Version, Stage: found[0].Stage, Verdict: found[0].Verdict}
		list, err := tx.All[vote](votesOf, x, out.Version)
		for _, k := range list {
			if k.Hidden {
				continue
			}
			out.Votes = append(out.Votes, Vote{k.Comment, k.Person, k.Verdict})
			out.Agreed = out.Agreed || k.Comment == t.Marked && k.Verdict.fault()
		}
		return err
	})
}

// again puts a proof with a new text back to the readers. The checks stay, and they say that they are for an old version.
func again(tx *db.Tx, t thread) error {
	if _, err := tx.Exec("UPDATE discuss_thread SET marked = 0 WHERE id = ?", t.ID); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE discuss_proof SET version = ?, state = ?, verdict = '' WHERE thread = ?", t.Version, Waiting, t.ID)
	return err
}

// dropProof takes away what a deleted proof has more than a question. The verdict does not count for its author any more.
func (s *Service) dropProof(tx *db.Tx, actor id.ID, t thread) error {
	if t.Kind != Proof {
		return nil
	}
	if _, err := tx.Exec(noStanding+"= ?", t.ID); err != nil {
		return err
	}
	return s.asked(tx, "proof.checked", actor, t, Details{}, []*doc.Doc{}...)
}

// dropCheck deletes what a check has more than a comment.
func (s *Service) dropCheck(tx *db.Tx, actor id.ID, t thread, c comment) error {
	if t.Kind != Proof {
		return nil
	}
	list, err := tx.All[check](checks+"WHERE k.comment = ?", c.ID)
	if err != nil || len(list) == 0 {
		return err
	}
	for _, q := range []string{"discuss_check", "discuss_remark"} {
		if _, err := tx.Exec("DELETE FROM "+q+" WHERE comment = ?", c.ID); err != nil {
			return err
		}
	}
	if list[0].Confirmed == 0 {
		return nil
	}
	return s.said(tx, "check.confirmed", actor, t, c, Details{}, []*doc.Doc{}...)
}

// agrees checks that the author of a proof can agree with a comment: it is a check of the current version, and it found a fault.
func (s *Service) agrees(ctx context.Context, x id.ID) error {
	return s.db.Read(ctx, func(tx *db.Tx) error {
		all, err := judgements(tx, []id.ID{x})
		j := all[x]
		switch {
		case err != nil:
			return err
		case j.Now == 0 || j.Now != j.Version || !j.Verdict.fault():
			return errs.New(errs.Invalid, "you can agree only with a check of this version that found a fault")
		}
		return nil
	})
}

// proof returns a proof that the viewer can open.
func (s *Service) proof(ctx context.Context, v access.Viewer, x id.ID) (t thread, p standing, err error) {
	t, err = s.place(ctx, v, x)
	switch {
	case err != nil:
		return t, p, err
	case t.Kind != Proof || !t.Deleted.IsZero():
		return t, p, errGone
	}
	all, err := s.standings(ctx, []thread{t})
	return t, all[x], err
}

// standings returns what the proofs of some threads have more than a question.
func (s *Service) standings(ctx context.Context, rows []thread) (map[id.ID]standing, error) {
	var ids []id.ID
	for _, t := range rows {
		if t.Kind == Proof {
			ids = append(ids, t.ID)
		}
	}
	out := make(map[id.ID]standing, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[standing](proofs+"WHERE p.thread {{in ids}}", db.List(ids))
		for _, p := range list {
			out[p.Thread] = p
		}
		return err
	})
}

// judged is a check with its remarks.
type judged struct {
	check
	Now     int // the version that the proof has now, or 0 when it was deleted
	remarks []remark
}

// judged returns the checks that some comments of a thread are.
func (s *Service) judged(ctx context.Context, t thread, rows []comment) (out map[id.ID]judged, err error) {
	if t.Kind != Proof || len(rows) == 0 {
		return nil, nil
	}
	ids := make([]id.ID, len(rows))
	for i, c := range rows {
		ids[i] = c.ID
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		out, err = judgements(tx, ids)
		return err
	})
	return out, err
}

// judgements returns the checks of some comments.
func judgements(tx *db.Tx, ids []id.ID) (map[id.ID]judged, error) {
	out := map[id.ID]judged{}
	list, err := tx.All[judged]("SELECT k.comment, k.thread, k.person, k.verdict, k.version, k.confirmed, COALESCE((SELECT p.version FROM discuss_proof p WHERE p.thread = k.thread), 0) AS now FROM discuss_check k WHERE k.comment {{in ids}}", db.List(ids))
	if err != nil || len(list) == 0 {
		return out, err
	}
	for _, j := range list {
		out[j.Comment] = j
	}
	notes, err := tx.All[remark](remarks+"WHERE r.comment {{in ids}} ORDER BY r.comment, r.step", db.List(ids))
	for _, r := range notes {
		j := out[r.Comment]
		j.remarks = append(j.remarks, r)
		out[r.Comment] = j
	}
	return out, err
}

// mine returns the check that the viewer wrote for a proof. The id of the comment is zero when there is none.
func (s *Service) mine(ctx context.Context, v access.Viewer, x id.ID) (c comment, j judged, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[comment]("SELECT "+comments+" FROM discuss_comment c JOIN discuss_check k ON k.comment = c.id WHERE k.thread = ? AND k.person = ? AND c.deleted = 0", x, v.User)
		if err != nil || len(list) == 0 {
			return err
		}
		c = list[0]
		all, err := judgements(tx, []id.ID{c.ID})
		j = all[c.ID]
		return err
	})
	return c, j, err
}

// MyCheck returns the check that the viewer wrote for a proof, or nil.
func (s *Service) MyCheck(ctx context.Context, v access.Viewer, x id.ID) (*Comment, error) {
	t, _, err := s.proof(ctx, v, x)
	if err != nil || !v.SignedIn() {
		return nil, err
	}
	c, _, err := s.mine(ctx, v, x)
	if err != nil || c.ID == 0 {
		return nil, err
	}
	out, err := s.showComment(ctx, v, t, c)
	return &out, err
}

// shown returns a check for its readers.
func (s *Service) shown(j judged, render bool) *Check {
	k := &Check{Verdict: j.Verdict, Version: j.Version, Old: j.Version != j.Now, Confirmed: j.Confirmed == j.Version, Remarks: make([]Remark, len(j.remarks))}
	for i, r := range j.remarks {
		if render {
			r.HTML, _ = s.render(r.Body)
		}
		k.Remarks[i] = Remark{r.Step, r.Body, r.HTML}
	}
	return k
}

// Unchecked returns the newest proofs of an exercise that wait for a reader, without the ones of the viewer.
func (s *Service) Unchecked(ctx context.Context, v access.Viewer, things []ref.Ref, limit int) ([]Thread, error) {
	if len(things) == 0 || s.opt.Attempt == nil {
		return nil, nil
	}
	list, err := s.list(ctx, v, "= 'proof'", "t.about <> '' AND t.about {{in texts}} AND t.author <> ? AND "+unchecked+" ORDER BY t.active DESC LIMIT ?", db.List(words(things)), v.User, min(limit, mostNamed))
	if err != nil {
		return nil, err
	}
	return s.threads(ctx, v, list)
}
