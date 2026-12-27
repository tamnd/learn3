package moderate

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Kind is what a moderator did.
type Kind string

// The actions. The person gets the reason of all but Keep, Note and Look.
const (
	Keep     Kind = "keep"     // nothing is wrong
	Hide     Kind = "hide"     // only the author sees the thing
	Show     Kind = "show"     // the end of Hide
	Remove   Kind = "remove"   // delete the thing
	Picture  Kind = "picture"  // take the picture of the person away
	Warn     Kind = "warn"     // only write to the person
	Mute     Kind = "mute"     // no new texts for some days
	Unmute   Kind = "unmute"   // the end of Mute
	Close    Kind = "close"    // no account any more
	Open     Kind = "open"     // the end of Close
	Withdraw Kind = "withdraw" // the answer to an appeal: the removal or the warning was wrong
	Stand    Kind = "stand"    // the answer to an appeal: the action was right
	Note     Kind = "note"     // a line for the other moderators
	Look     Kind = "look"     // a moderator opened the case. The program writes it
)

// undo has the actions that a person can appeal, with the action that takes each one back.
var undo = map[Kind]Kind{Hide: Show, Remove: Withdraw, Picture: Withdraw, Warn: Withdraw, Mute: Unmute, Close: Open}

// silent says that the person does not hear of an action.
func (k Kind) silent() bool { return k == Keep || k == Note || k == Look }

// Days has the lengths of a mute that the form offers. Each number up to the largest is correct.
var Days = []int{1, 3, 7, 30, 90}

// Case is all reports about one thing until a moderator acts.
type Case struct {
	ID      id.ID
	Object  ref.Ref
	Author  id.ID // whose thing it is, or the person when the object is a person
	Title   string
	Body    string    // the text at the time of the first report
	Reports int       // how many
	Closed  time.Time // zero while the case is in the queue
}

const caseColumns = "c.id, c.object, c.author, c.title, c.body, c.reports, c.closed"

// Action is a line of the record. No method changes one.
type Action struct {
	ID        id.ID
	CaseID    id.ID
	Moderator id.ID
	Person    id.ID
	Kind      Kind
	Reason    string
	Until     time.Time // the end of a mute
	Answers   id.ID     // the action whose appeal this one answers
}

const actionColumns = "a.id, a.case_id, a.moderator, a.person, a.kind, a.reason, a.until, a.answers"

type appeal struct {
	Action id.ID
	CaseID id.ID
	Person id.ID
	Body   string
	At     time.Time
	Answer id.ID
}

const appealColumns = "p.action, p.case_id, p.person, p.body, p.at, p.answer"

// Asked is an appeal that waits for an answer.
type Asked struct {
	Case   Case
	Action Action
	Text   string
	At     time.Time
	Second bool // another moderator must answer it
}

func (s *Service) staff(v access.Viewer) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in as a moderator")
	}
	if !v.Staff {
		return errStaff
	}
	return nil
}

const pageSize = 50

// Queue returns the cases that wait, the oldest first, and the appeals. A moderator does not see a case about themselves.
func (s *Service) Queue(ctx context.Context, v access.Viewer) (cases []Case, asked []Asked, err error) {
	if err := s.staff(v); err != nil {
		return nil, nil, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		cases, err = tx.All[Case]("SELECT "+caseColumns+" FROM moderate_case c WHERE c.closed = 0 AND c.author <> ? ORDER BY c.id LIMIT ?", v.User, pageSize)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	asked, err = s.asked(ctx, v, "p.person <> ?", v.User)
	return cases, asked, err
}

// Done returns the cases with an action, the newest report first. Before is zero for the first page, and next is zero at the end.
func (s *Service) Done(ctx context.Context, v access.Viewer, before id.ID) (cases []Case, next id.ID, err error) {
	if err := s.staff(v); err != nil {
		return nil, 0, err
	}
	if before <= 0 {
		before = math.MaxInt64
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		cases, err = tx.All[Case]("SELECT "+caseColumns+" FROM moderate_case c WHERE c.closed > 0 AND c.author <> ? AND c.id < ? ORDER BY c.id DESC LIMIT ?", v.User, before, pageSize+1)
		return err
	})
	if len(cases) > pageSize {
		cases = cases[:pageSize]
		next = cases[pageSize-1].ID
	}
	return cases, next, err
}

func (s *Service) asked(ctx context.Context, v access.Viewer, where string, args ...any) ([]Asked, error) {
	var appeals []appeal
	actions, cases := map[id.ID]Action{}, map[id.ID]Case{}
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if appeals, err = tx.All[appeal]("SELECT "+appealColumns+" FROM moderate_appeal p WHERE p.answer = 0 AND "+where+" ORDER BY p.at LIMIT ?", append(args, pageSize)...); err != nil || len(appeals) == 0 {
			return err
		}
		acts, in := make([]id.ID, len(appeals)), make([]id.ID, len(appeals))
		for i, a := range appeals {
			acts[i], in[i] = a.Action, a.CaseID
		}
		for a, err := range tx.Rows[Action]("SELECT "+actionColumns+" FROM moderate_action a WHERE a.id {{in ids}}", db.List(acts)) {
			if err != nil {
				return err
			}
			actions[a.ID] = a
		}
		for c, err := range tx.Rows[Case]("SELECT "+caseColumns+" FROM moderate_case c WHERE c.id {{in ids}}", db.List(in)) {
			if err != nil {
				return err
			}
			cases[c.ID] = c
		}
		return nil
	})
	if err != nil || len(appeals) == 0 {
		return nil, err
	}
	staff, err := s.opt.People.Staff(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]Asked, len(appeals))
	for i, a := range appeals {
		act := actions[a.Action]
		list[i] = Asked{cases[a.CaseID], act, a.Body, a.At, second(staff, v.User, act)}
	}
	return list, nil
}

// second says that somebody else must answer the appeal, because the viewer took the action and there is another moderator.
func second(staff []id.ID, viewer id.ID, a Action) bool {
	return a.Moderator == viewer && slices.ContainsFunc(staff, func(p id.ID) bool { return p != viewer && p != a.Person })
}

// Said is a report as a moderator sees it.
type Said struct {
	ID     id.ID
	Person id.ID // zero for the filter
	Rule   Rule  // what the filter found
	Reason Reason
	Note   string
}

// File is a case with all that a moderator needs to decide.
type File struct {
	Case
	Card    ref.Card
	Now     string // the text as it is now
	Gone    bool   // the thing is not there any more
	Hidden  bool
	Muted   time.Time // the end of the mute, zero when there is none
	Shut    bool      // the account of the person is closed
	Staff   bool      // the person is a moderator or an owner
	Said    []Said
	Actions []Action // the oldest first
	Asked   []Asked
	Earlier []Case // other cases about the same person, the newest first
	People  map[id.ID]access.Person
}

// Can returns the actions that make sense for the case now.
func (f *File) Can() (list []Kind) {
	if f.Closed.IsZero() {
		list = append(list, Keep)
	}
	if !f.Gone && f.Object.Kind != ref.User {
		if f.Hidden {
			list = append(list, Show)
		} else {
			list = append(list, Hide)
		}
		list = append(list, Remove)
	}
	if f.Object.Kind == ref.User && f.People[f.Author].Picture != "" {
		list = append(list, Picture)
	}
	list = append(list, Warn)
	if !f.Staff {
		switch {
		case f.Shut:
			list = append(list, Open)
		case f.Muted.IsZero():
			list = append(list, Mute, Close)
		default:
			list = append(list, Unmute, Close)
		}
	}
	return append(list, Note)
}

func (s *Service) caseOf(ctx context.Context, v access.Viewer, x id.ID) (Case, error) {
	if err := s.staff(v); err != nil {
		return Case{}, err
	}
	var list []Case
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Case]("SELECT "+caseColumns+" FROM moderate_case c WHERE c.id = ? AND c.author <> ?", x, v.User)
		return err
	})
	if err == nil && len(list) == 0 {
		err = errs.New(errs.NotFound, "this case does not exist")
	}
	if err != nil {
		return Case{}, err
	}
	return list[0], nil
}

// File opens a case for a moderator. The first time, the record gets a line about it.
func (s *Service) File(ctx context.Context, v access.Viewer, x id.ID) (*File, error) {
	c, err := s.caseOf(ctx, v, x)
	if err != nil {
		return nil, err
	}
	f, err := s.file(ctx, v, c)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(f.Actions, func(a Action) bool { return a.Kind == Look && a.Moderator == v.User }) {
		if err := s.db.Write(ctx, func(tx *db.Tx) error {
			return s.record(tx, Action{CaseID: c.ID, Moderator: v.User, Person: c.Author, Kind: Look})
		}); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func (s *Service) file(ctx context.Context, v access.Viewer, c Case) (*File, error) {
	f := &File{Case: c}
	last := func(tx *db.Tx, where string, args ...any) (string, error) {
		list, err := tx.All[string]("SELECT a.kind FROM moderate_action a JOIN moderate_case c ON c.id = a.case_id WHERE "+where+" ORDER BY a.id DESC LIMIT 1", args...)
		return strings.Join(list, ""), err
	}
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if f.Said, err = tx.All[Said]("SELECT id, person, rule, reason, note FROM moderate_report WHERE case_id = ? ORDER BY id LIMIT ?", c.ID, pageSize); err != nil {
			return err
		}
		if f.Actions, err = tx.All[Action]("SELECT "+actionColumns+" FROM moderate_action a WHERE a.case_id = ? ORDER BY a.id", c.ID); err != nil {
			return err
		}
		if f.Earlier, err = tx.All[Case]("SELECT "+caseColumns+" FROM moderate_case c WHERE c.author = ? AND c.id <> ? ORDER BY c.id DESC LIMIT 10", c.Author, c.ID); err != nil {
			return err
		}
		kind, err := last(tx, "c.object = ? AND a.kind IN ('hide', 'show')", c.Object)
		if err != nil {
			return err
		}
		f.Hidden = Kind(kind) == Hide
		kind, err = last(tx, "a.person = ? AND a.kind IN ('close', 'open')", c.Author)
		f.Shut = Kind(kind) == Close
		return err
	})
	if err != nil {
		return nil, err
	}
	st, err := s.state(ctx, c.Author)
	if err != nil {
		return nil, err
	}
	if st.Until.After(s.now()) {
		f.Muted = st.Until
	}
	if f.Asked, err = s.asked(ctx, v, "p.case_id = ?", c.ID); err != nil {
		return nil, err
	}
	staff, err := s.opt.People.Staff(ctx)
	if err != nil {
		return nil, err
	}
	f.Staff = slices.Contains(staff, c.Author)
	if things := s.opt.Things[c.Object.Kind]; things != nil {
		f.Card, f.Now, err = things.Copy(ctx, c.Object)
		if f.Gone = errs.KindOf(err) == errs.NotFound && err != nil; err != nil && !f.Gone {
			return nil, err
		}
	} else {
		f.Gone = true
	}
	people := []id.ID{c.Author}
	for _, r := range f.Said {
		people = append(people, r.Person)
	}
	for _, a := range f.Actions {
		people = append(people, a.Moderator)
	}
	slices.Sort(people)
	f.People, err = s.opt.People.Anybody(ctx, slices.Compact(people))
	return f, err
}

// Looks says that a viewer is a moderator who opened a case about a thing. A feature asks it before it shows something private of the thing, as a picture.
func (s *Service) Looks(ctx context.Context, v access.Viewer, object ref.Ref) (yes bool, err error) {
	if !v.SignedIn() || !v.Staff {
		return false, nil
	}
	return yes, s.db.Read(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM moderate_case c JOIN moderate_action a ON a.case_id = c.id WHERE c.object = ? AND c.author <> ? AND a.moderator = ? AND a.kind = 'look'", object, v.User, v.User)
		yes = n > 0
		return err
	})
}

// Order is what a moderator decides.
type Order struct {
	Kind   Kind
	Reason string // the person reads it. For Note it is the line for the other moderators
	Days   int    // for Mute
}

func reason(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errs.Field("reason", "write a reason")
	}
	if utf8.RuneCountInString(text) > maxText {
		return "", errs.Field("reason", "this text has at most %d characters", maxText)
	}
	return text, nil
}

// Act does what a moderator decided about a case. All actions but a note take the case out of the queue. A moderator can act again later.
func (s *Service) Act(ctx context.Context, v access.Viewer, x id.ID, o Order) error {
	c, err := s.caseOf(ctx, v, x)
	if err != nil {
		return err
	}
	f, err := s.file(ctx, v, c)
	if err != nil {
		return err
	}
	if !slices.Contains(f.Can(), o.Kind) {
		return errs.Field("kind", "choose an action from the list")
	}
	if o.Kind != Keep || strings.TrimSpace(o.Reason) != "" {
		if o.Reason, err = reason(o.Reason); err != nil {
			return err
		}
	}
	a := Action{CaseID: c.ID, Moderator: v.User, Person: c.Author, Kind: o.Kind, Reason: o.Reason}
	if o.Kind == Mute {
		if o.Days < 1 || o.Days > Days[len(Days)-1] {
			return errs.Field("days", "a person can be stopped for 1 to %d days", Days[len(Days)-1])
		}
		a.Until = s.now().AddDate(0, 0, o.Days)
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := s.do(tx, c, a); err != nil || o.Kind == Note {
			return err
		}
		_, err := tx.Exec("UPDATE moderate_case SET closed = ? WHERE id = ? AND closed = 0", s.now(), c.ID)
		return err
	})
}

// Answer answers an appeal. With agree, the action was wrong and its effect ends. A text that was removed does not come back, but the person still has a copy.
func (s *Service) Answer(ctx context.Context, v access.Viewer, action id.ID, agree bool, why string) error {
	if err := s.staff(v); err != nil {
		return err
	}
	list, err := s.asked(ctx, v, "p.action = ? AND p.person <> ?", action, v.User)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errs.New(errs.NotFound, "this appeal does not exist, or it has an answer")
	}
	q := list[0]
	if q.Second {
		return errs.New(errs.Denied, "you took this action, so another moderator answers")
	}
	if why, err = reason(why); err != nil {
		return err
	}
	a := Action{ID: s.opt.IDs.Next(), CaseID: q.Case.ID, Moderator: v.User, Person: q.Action.Person, Kind: Stand, Reason: why, Answers: action}
	if agree {
		a.Kind = undo[q.Action.Kind]
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE moderate_appeal SET answer = ? WHERE action = ? AND answer = 0", a.ID, action)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.New(errs.NotFound, "this appeal does not exist, or it has an answer")
		}
		if agree {
			if err := s.count(tx, "agreed"); err != nil {
				return err
			}
		}
		err = s.do(tx, q.Case, a)
		if a.Kind == Show && err != nil && errs.KindOf(err) == errs.NotFound {
			// The author deleted the thing after the appeal, so there is nothing to show. The answer still counts.
			err = s.record(tx, a)
		}
		return err
	})
}

// do makes the effect of an action and writes the record.
func (s *Service) do(tx *db.Tx, c Case, a Action) (err error) {
	switch a.Kind {
	case Hide, Show, Remove:
		h, ok := s.opt.Things[c.Object.Kind].(Hider)
		if !ok {
			return errs.Field("kind", "choose an action from the list")
		}
		if a.Kind == Remove {
			err = h.Remove(tx, c.Object)
		} else {
			err = h.Hide(tx, c.Object, a.Kind == Hide)
		}
	case Mute, Unmute:
		_, err = tx.Exec("INSERT INTO moderate_person (person, until, reason, unseen) VALUES (?, ?, ?, 0) ON CONFLICT (person) DO UPDATE SET until = excluded.until, reason = excluded.reason", a.Person, a.Until, a.Reason)
	case Picture:
		err = s.opt.People.NoPicture(tx, a.Person)
	case Close:
		err = s.opt.People.Shut(tx, a.Person, a.Reason)
	case Open:
		err = s.opt.People.Shut(tx, a.Person, "")
	}
	if err != nil {
		return err
	}
	return s.record(tx, a)
}

// record writes the line, counts it, and tells the person.
func (s *Service) record(tx *db.Tx, a Action) error {
	if a.ID == 0 {
		a.ID = s.opt.IDs.Next()
	}
	if _, err := tx.Exec("INSERT INTO moderate_action (id, case_id, moderator, person, kind, reason, until, answers) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", a.ID, a.CaseID, a.Moderator, a.Person, string(a.Kind), a.Reason, a.Until, a.Answers); err != nil {
		return err
	}
	if a.Kind != Look && a.Kind != Note {
		if err := s.count(tx, string(a.Kind)); err != nil {
			return err
		}
	}
	if a.Kind.silent() {
		return nil
	}
	if _, err := tx.Exec("INSERT INTO moderate_person (person, until, reason, unseen) VALUES (?, 0, '', 1) ON CONFLICT (person) DO UPDATE SET unseen = moderate_person.unseen + 1", a.Person); err != nil {
		return err
	}
	// The audience is private, so only the person hears of it. The event does not say who the moderator is.
	return event.Append(tx, event.Event{Kind: "moderate.acted", Object: ref.Of(ref.User, a.Person), Author: a.Person, At: s.now()}, Details{a.ID, a.Kind})
}

// Details is the data of the event moderate.acted.
type Details struct {
	Action id.ID `json:"action"`
	Kind   Kind  `json:"kind"`
}
