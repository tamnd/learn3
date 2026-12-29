// Package moderate has the reports of people about things and persons, and the work of the moderators: a queue, actions with a reason, a record that nobody can change, and one appeal for each action.
//
// A filter reads each new public text. A link to a site on the list of the moderators, or the same text again and again, puts the text in the queue too.
//
// It works for the things of every feature and knows a thing only by its reference. A feature that has things gives a Things to the options, and with a Hider the moderators can hide and remove its things too.
//
// A moderator has no right to read private things. A report opens one thing for the moderators, and the record says who looked at it.
package moderate

import (
	"context"
	"embed"
	"io/fs"
	"maps"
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

//go:embed migrations/*.sql
var files embed.FS

// Things is a feature with things that people can report.
type Things interface {
	// Copy returns the card and the text of a thing as it is now. It has no filter for a viewer. The error has the kind errs.NotFound when the thing is not there any more.
	Copy(ctx context.Context, object ref.Ref) (card ref.Card, text string, err error)
}

// Hider is a feature whose things a moderator can take away.
type Hider interface {
	Things

	// Hide hides a thing from everybody but its author, or shows it again.
	Hide(tx *db.Tx, object ref.Ref, hide bool) error

	// Remove deletes a thing as if the author did it.
	Remove(tx *db.Tx, object ref.Ref) error
}

// People is what the package needs to know about persons. The package account has it.
type People interface {
	// Anybody returns persons, with those whose account is closed.
	Anybody(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error)

	// Staff returns the moderators and the owners.
	Staff(ctx context.Context) ([]id.ID, error)

	// Shut stops an account for a reason that the person sees. An empty reason opens it again.
	Shut(tx *db.Tx, person id.ID, reason string) error

	// NoPicture takes the picture of a person away.
	NoPicture(tx *db.Tx, person id.ID) error
}

// Options has what the service needs from the program.
type Options struct {
	// People has the persons. It is necessary.
	People People

	// Cards says whether a person can see the thing in a report. It is necessary.
	Cards ref.Lookup

	// Things has the features whose things people can report, by kind.
	Things map[ref.Kind]Things

	// Closed has the kinds whose things are never public. The filter does not ask for their events, so a busy chat gives it no work.
	Closed []ref.Kind

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Service has the actions of the persons and of the moderators.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil || opt.Cards == nil {
		return nil, errs.New(errs.Internal, "moderate: the options need People and Cards")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{d, opt}, nil
}

// Kinds returns the kinds of things that people can report.
func (s *Service) Kinds() []ref.Kind { return slices.Sorted(maps.Keys(s.opt.Things)) }

// Name returns "moderate".
func (s *Service) Name() string { return "moderate" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// Reason says what is wrong with a thing.
type Reason string

// The reasons.
const (
	Spam    Reason = "spam"
	Attack  Reason = "attack"  // on a person
	Adult   Reason = "adult"   // sexual or violent
	Answers Reason = "answers" // gives away solutions to a running course
	Other   Reason = "other"
)

// Reasons has all reasons in the order of the form.
var Reasons = []Reason{Spam, Attack, Adult, Answers, Other}

const (
	maxNote    = 500
	maxText    = 1000 // of a reason and of an appeal
	maxReports = 30   // of one person in a day
)

var (
	errGone  = errs.New(errs.NotFound, "this thing does not exist, or you cannot see it")
	errStaff = errs.New(errs.Denied, "only a moderator can open this page")
)

// Report is what a person says about a thing.
type Report struct {
	Object ref.Ref `json:"object"`
	Reason Reason  `json:"reason"`
	Note   string  `json:"note"` // in the words of the person. It is necessary for the reason "other"
}

// Look returns the card of a thing that a person wants to report.
func (s *Service) Look(ctx context.Context, v access.Viewer, object ref.Ref) (ref.Card, error) {
	card, _, err := s.look(ctx, v, object)
	return card, err
}

func (s *Service) look(ctx context.Context, v access.Viewer, object ref.Ref) (ref.Card, string, error) {
	if !v.SignedIn() {
		return ref.Card{}, "", errs.New(errs.SignIn, "sign in to report something")
	}
	things := s.opt.Things[object.Kind]
	if things == nil {
		return ref.Card{}, "", errGone
	}
	cards, err := s.opt.Cards(access.With(ctx, v), []ref.Ref{object})
	if err != nil {
		return ref.Card{}, "", err
	}
	seen, ok := cards[object]
	if !ok {
		return ref.Card{}, "", errGone
	}
	card, text, err := things.Copy(ctx, object)
	if err != nil {
		return ref.Card{}, "", err
	}
	if card.Author == v.User {
		return ref.Card{}, "", errs.New(errs.Denied, "this is your own, so you cannot report it")
	}
	card.URL = seen.URL
	return card, text, nil
}

// Report puts a thing in the queue of the moderators. All open reports about one thing are one case, and a second report of the same person changes nothing.
func (s *Service) Report(ctx context.Context, v access.Viewer, r Report) error {
	card, text, err := s.look(ctx, v, r.Object)
	if err != nil {
		return err
	}
	r.Note = strings.TrimSpace(r.Note)
	switch {
	case !slices.Contains(Reasons, r.Reason):
		return errs.Field("reason", "choose a reason from the list")
	case r.Reason == Other && r.Note == "":
		return errs.Field("note", "write what is wrong")
	case utf8.RuneCountInString(r.Note) > maxNote:
		return errs.Field("note", "this text has at most %d characters", maxNote)
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM moderate_report WHERE person = ? AND id > ?", v.User, id.At(s.now().Add(-24*time.Hour)))
		if err != nil {
			return err
		}
		if n >= maxReports {
			return errs.New(errs.TooMany, "you sent %d reports in one day. Try again tomorrow", maxReports)
		}
		return s.open(tx, card, text, Said{Person: v.User, Reason: r.Reason, Note: r.Note}, "report:"+string(r.Reason))
	})
}

// open puts a report in the open case about a thing, and makes the case when there is none. The second report of the same person changes nothing. What is the total that counts it.
func (s *Service) open(tx *db.Tx, card ref.Card, text string, r Said, what string) error {
	// The reference of the card has the id of a person, and not a user name that can change.
	_, err := tx.Exec("INSERT INTO moderate_case (id, object, author, title, body, reports, closed) VALUES (?, ?, ?, ?, ?, 0, 0) ON CONFLICT DO NOTHING", s.opt.IDs.Next(), card.Ref, card.Author, card.Title, text)
	if err != nil {
		return err
	}
	c, err := tx.One[id.ID]("SELECT id FROM moderate_case WHERE object = ? AND closed = 0", card.Ref)
	if err != nil {
		return err
	}
	if n, err := tx.Exec("INSERT INTO moderate_report (id, case_id, person, reason, note, rule) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING", s.opt.IDs.Next(), c, r.Person, string(r.Reason), r.Note, string(r.Rule)); err != nil || n == 0 {
		return err
	}
	if _, err := tx.Exec("UPDATE moderate_case SET reports = reports + 1 WHERE id = ?", c); err != nil {
		return err
	}
	if err := s.count(tx, what); err != nil {
		return err
	}
	return event.Append(tx, event.Event{Kind: "moderate.reported", Object: card.Ref, At: s.now()}, nil)
}

// Sent is a report of a person, and what became of it.
type Sent struct {
	ID     id.ID     `json:"id"`
	Object ref.Ref   `json:"object"`
	Title  string    `json:"title"`
	Reason Reason    `json:"reason"`
	Note   string    `json:"note,omitzero"`
	At     time.Time `json:"at"`
	Done   bool      `json:"done"`  // a moderator read it
	Acted  bool      `json:"acted"` // and did something
}

// Sent returns the last reports of the viewer, the newest first.
func (s *Service) Sent(ctx context.Context, v access.Viewer) ([]Sent, error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see your reports")
	}
	return s.sent(ctx, v.User, 50)
}

func (s *Service) sent(ctx context.Context, person id.ID, most int) ([]Sent, error) {
	type row struct {
		ID     id.ID
		Object ref.Ref
		Title  string
		Reason string
		Note   string
		Closed time.Time
		Acts   int
	}
	list := []Sent{}
	return list, s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[row]("SELECT r.id, c.object, c.title, r.reason, r.note, c.closed, (SELECT COUNT(*) FROM moderate_action a WHERE a.case_id = c.id AND a.kind IN ('hide', 'remove', 'warn', 'mute', 'close')) AS acts FROM moderate_report r JOIN moderate_case c ON c.id = r.case_id WHERE r.person = ? ORDER BY r.id DESC LIMIT ?", person, most) {
			if err != nil {
				return err
			}
			list = append(list, Sent{r.ID, r.Object, r.Title, Reason(r.Reason), r.Note, r.ID.Time(), !r.Closed.IsZero(), r.Acts > 0})
		}
		return nil
	})
}

// Told is an action of a moderator as the person sees it. It does not name the moderator.
type Told struct {
	ID     id.ID     `json:"id"`
	Kind   Kind      `json:"kind"`
	Reason string    `json:"reason"`
	Object ref.Ref   `json:"object"`
	Title  string    `json:"title"`
	Text   string    `json:"text,omitzero"` // of the thing, when the moderator removed it
	Until  time.Time `json:"until,omitzero"`
	At     time.Time `json:"at"`

	Appeal   string `json:"appeal,omitzero"`   // what the person wrote against it
	Answered bool   `json:"answered,omitzero"` // another action is the answer
	Open     bool   `json:"open,omitzero"`     // the person can still ask for another look
}

// Told returns what moderators did about the viewer, the newest first.
func (s *Service) Told(ctx context.Context, v access.Viewer) ([]Told, error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see what the moderators wrote to you")
	}
	return s.told(ctx, v.User, 100)
}

func (s *Service) told(ctx context.Context, person id.ID, most int) ([]Told, error) {
	type row struct {
		ID     id.ID
		Kind   string
		Reason string
		Until  time.Time
		Object ref.Ref
		Title  string
		Body   string
	}
	list := []Told{}
	return list, s.db.Read(ctx, func(tx *db.Tx) error {
		appeals := map[id.ID]appeal{}
		for a, err := range tx.Rows[appeal]("SELECT "+appealColumns+" FROM moderate_appeal p WHERE p.person = ?", person) {
			if err != nil {
				return err
			}
			appeals[a.Action] = a
		}
		for r, err := range tx.Rows[row]("SELECT a.id, a.kind, a.reason, a.until, c.object, c.title, c.body FROM moderate_action a JOIN moderate_case c ON c.id = a.case_id WHERE a.person = ? AND a.kind NOT IN ('keep', 'note', 'look') ORDER BY a.id DESC LIMIT ?", person, most) {
			if err != nil {
				return err
			}
			t := Told{ID: r.ID, Kind: Kind(r.Kind), Reason: r.Reason, Object: r.Object, Title: r.Title, Until: r.Until, At: r.ID.Time()}
			if t.Kind == Remove {
				t.Text = r.Body
			}
			a, asked := appeals[r.ID]
			t.Appeal, t.Answered, t.Open = a.Body, a.Answer != 0, !asked && undo[t.Kind] != ""
			list = append(list, t)
		}
		return nil
	})
}

type state struct {
	Until  time.Time
	Reason string
	Unseen int
}

func (s *Service) state(ctx context.Context, person id.ID) (st state, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[state]("SELECT until, reason, unseen FROM moderate_person WHERE person = ?", person)
		if len(list) > 0 {
			st = list[0]
		}
		return err
	})
	return st, err
}

// Unseen returns how many actions the viewer did not see yet.
func (s *Service) Unseen(ctx context.Context, v access.Viewer) (int, error) {
	if !v.SignedIn() {
		return 0, nil
	}
	st, err := s.state(ctx, v.User)
	return st.Unseen, err
}

// See says that the viewer saw all actions.
func (s *Service) See(ctx context.Context, v access.Viewer) error {
	if n, err := s.Unseen(ctx, v); err != nil || n == 0 {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("UPDATE moderate_person SET unseen = 0 WHERE person = ?", v.User)
		return err
	})
}

// MayWrite returns an error while a moderator stops the texts of the viewer. A feature asks it before it stores a text for other people.
func (s *Service) MayWrite(ctx context.Context, v access.Viewer) error {
	if !v.SignedIn() {
		return nil
	}
	st, err := s.state(ctx, v.User)
	if err != nil || !st.Until.After(s.now()) {
		return err
	}
	return errs.New(errs.Denied, "a moderator stopped your texts until %s UTC: %s", st.Until.UTC().Format("2006-01-02 15:04"), st.Reason)
}

// Appeal asks for another look at an action. A person can do it one time for each action.
func (s *Service) Appeal(ctx context.Context, v access.Viewer, action id.ID, text string) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to ask for another look")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return errs.Field("text", "write why the moderator is wrong")
	}
	if utf8.RuneCountInString(text) > maxText {
		return errs.Field("text", "this text has at most %d characters", maxText)
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		list, err := tx.All[Action]("SELECT "+actionColumns+" FROM moderate_action a WHERE a.id = ? AND a.person = ?", action, v.User)
		if err != nil {
			return err
		}
		if len(list) == 0 || undo[list[0].Kind] == "" {
			return errs.New(errs.NotFound, "there is no action with this number about you")
		}
		n, err := tx.Exec("INSERT INTO moderate_appeal (action, case_id, person, body, at, answer) VALUES (?, ?, ?, ?, ?, 0) ON CONFLICT DO NOTHING", action, list[0].CaseID, v.User, text, s.now())
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.New(errs.Conflict, "you asked for another look before")
		}
		return s.count(tx, "appeal")
	})
}

// AppealClosed is Appeal for a person whose account is closed, about the action that closed it. The caller checked the password.
func (s *Service) AppealClosed(ctx context.Context, person id.ID, text string) error {
	var list []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[id.ID]("SELECT id FROM moderate_action WHERE person = ? AND kind = 'close' ORDER BY id DESC LIMIT 1", person)
		return err
	})
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errs.New(errs.NotFound, "there is no action with this number about you")
	}
	return s.Appeal(ctx, access.Viewer{User: person}, list[0], text)
}
