// Package direct has the conversations between two or more people, outside of all groups: who is in one, who can write first, and which first messages wait for an answer.
//
// The package has no messages. A conversation is a space with its own id, and another package, as chat, keeps the texts of the space. The program tells this package about each new message with Service.Sent, and about the messages that a person read with Service.Read.
//
// The first message of somebody whom a person does not know waits as a request. The person sees its words, and then accepts or refuses it. Until somebody accepts, the sender can write no second message.
package direct

import (
	"cmp"
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	// MaxPeople is the number of people in one conversation, with the one who starts it.
	MaxPeople = 10

	// Kind is the kind of the signal for a page when the conversations of a person changed. The data is a Signal.
	Kind = "direct"

	pageSize = 30
	maxCount = 100
	day      = 24 * time.Hour
)

// Who says who can write to a person without a request.
type Who string

// The choices.
const (
	Followed Who = "followed" // the people whom the person follows. It is the choice of a person who did not choose
	Together Who = "together" // also the people who are in a group with the person
	Anybody  Who = "anybody"
)

// State is what a person said about a conversation.
type State string

// The states.
const (
	In      State = "in"
	Asked   State = "asked"   // the conversation is a request for the person
	Refused State = "refused" // only this person knows it
)

// Text is the beginning of a message.
type Text struct {
	Author access.Person `json:"author"`
	Text   string        `json:"text"`
	At     time.Time     `json:"at"`
}

// Options has what the service needs from the program.
type Options struct {
	// People has the names and the blocks. It is necessary.
	People access.People

	// Follows returns the people whom a person follows.
	Follows func(ctx context.Context, person id.ID) ([]id.ID, error)

	// Together reports whether two people are in one group. Without it, the choice Together is not there.
	Together func(ctx context.Context, a, b id.ID) (bool, error)

	// Texts returns the beginnings of messages, with at most n characters, without the ones that the viewer must not see. It is necessary.
	Texts func(ctx context.Context, v access.Viewer, n int, messages []id.ID) (map[id.ID]Text, error)

	// Answered hears in the transaction that a person accepted or refused a request, so the news about it can go away.
	Answered func(tx *db.Tx, person, space id.ID) error

	// Gone hears in the transaction that the last person left a conversation, so its messages can go away.
	Gone func(tx *db.Tx, space id.ID) error

	// MayWrite returns an error for a person whom a moderator of the site stopped. Without it, everybody may write.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Requests is the number of people who get a request from one person in a day. The default is 20.
	Requests int

	// Pace is the speed of a person. Each change uses 1. The default is 30 in a minute, and 60 at once.
	Pace *pace.Limiter

	// IDs makes the ids. It must be the source of the ids of the messages too, because a conversation shows a person the messages with an id after a moment.
	IDs *id.Source

	// Now is the clock.
	Now func() time.Time
}

// Service has all actions on conversations.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil || opt.Texts == nil || opt.IDs == nil {
		return nil, errs.New(errs.Internal, "direct: the options need People, Texts and IDs")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 30, Burst: 60}
	}
	opt.Requests = cmp.Or(opt.Requests, 20)
	return &Service{d, opt}, nil
}

// Name returns "direct".
func (s *Service) Name() string { return "direct" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

var (
	errSignIn = errs.New(errs.SignIn, "sign in to write to a person")
	errGone   = errs.New(errs.NotFound, "this conversation does not exist, or you cannot see it")
	errWait   = errs.New(errs.Denied, "wait until somebody accepts your first message")
	errAlone  = errs.New(errs.Denied, "nobody else is in this conversation any more")
)

// Person is another person in a conversation.
type Person struct {
	access.Person
	In bool `json:"in"` // false for a person who did not accept the conversation. A refusal looks the same
}

// Conversation is a conversation as one of its people sees it.
type Conversation struct {
	ID      id.ID    `json:"id"`
	People  []Person `json:"people"` // the others
	Request bool     `json:"request,omitzero"`
	Pair    bool     `json:"pair,omitzero"`    // the viewer and one other person. Nobody can leave it
	Last    *Text    `json:"last,omitzero"`    // the newest message
	New     bool     `json:"new,omitzero"`     // the viewer did not read the newest message
	Waiting bool     `json:"waiting,omitzero"` // the viewer wrote, and nobody accepted it until now
	Write   bool     `json:"write,omitzero"`   // the viewer can write a message

	// Since is the id of the moment from which on the viewer sees the messages.
	Since id.ID `json:"-"`

	last id.ID
}

// Name returns the names of the other people, for a title. It is empty when nobody else is there.
func (c Conversation) Name() string {
	var names []string
	for _, p := range c.People {
		if n := cmp.Or(p.Name, p.Handle); n != "" {
			names = append(names, n)
		}
	}
	return strings.Join(names, ", ")
}

// Empty reports whether the viewer sees no message in it.
func (c Conversation) Empty() bool { return c.last <= c.Since }

// Message is the id of the newest message.
func (c Conversation) Message() id.ID { return c.last }

// mine is a conversation with the row of one person.
type mine struct {
	ID     id.ID
	Pair   bool
	Author id.ID
	Last   id.ID
	State  State
	Since  id.ID
	Seen   id.ID
}

const (
	columns = "s.id, s.pair, s.author, s.last, m.state, m.since, m.seen"
	from    = " FROM direct_space s JOIN direct_member m ON m.space = s.id AND m.person = ? "
)

func find(tx *db.Tx, space, person id.ID) (mine, error) {
	m, err := tx.One[mine]("SELECT "+columns+from+"WHERE s.id = ?", person, space)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return m, err
}

// Member is a person with what they said about a conversation.
type Member struct {
	Person id.ID
	State  State
}

// Members returns all people of a conversation. It is for the program, and not for a page. A space that is no conversation has none.
func (s *Service) Members(ctx context.Context, space id.ID) (out []Member, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		out, err = members(tx, space)
		return err
	})
	return out, err
}

func members(tx *db.Tx, space id.ID) ([]Member, error) {
	return tx.All[Member]("SELECT person, state FROM direct_member WHERE space = ? ORDER BY person", space)
}

// show makes rows ready for the person whose rows they are. The texts of the newest messages have at most n characters.
func (s *Service) show(ctx context.Context, v access.Viewer, rows []mine, n int) ([]Conversation, error) {
	spaces, last := make([]id.ID, len(rows)), []id.ID{}
	for i, r := range rows {
		spaces[i] = r.ID
		if r.Last > r.Since {
			last = append(last, r.Last)
		}
	}
	type other struct {
		Space  id.ID
		Person id.ID
		State  State
	}
	var others []other
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		others, err = tx.All[other]("SELECT space, person, state FROM direct_member WHERE space {{in ids}} AND person <> ? ORDER BY space, person", db.List(spaces), v.User)
		return err
	}); err != nil {
		return nil, err
	}
	var ids []id.ID
	for _, o := range others {
		ids = append(ids, o.Person)
	}
	slices.Sort(ids)
	people, err := s.opt.People.People(ctx, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	var texts map[id.ID]Text
	if n > 0 && len(last) > 0 {
		if texts, err = s.opt.Texts(ctx, v, n, last); err != nil {
			return nil, err
		}
	}
	out := make([]Conversation, len(rows))
	for i, r := range rows {
		c := Conversation{ID: r.ID, People: []Person{}, Request: r.State == Asked, Pair: r.Pair, Since: r.Since, last: r.Last}
		accepted := false
		for _, o := range others {
			if o.Space != r.ID {
				continue
			}
			p, ok := people[o.Person]
			if !ok {
				p = access.Person{ID: o.Person, Gone: true}
			}
			c.People = append(c.People, Person{p, o.State == In})
			accepted = accepted || o.State == In
		}
		if t, ok := texts[r.Last]; ok && !c.Empty() {
			c.Last = &t
		}
		c.New = r.State == In && r.Last > max(r.Seen, r.Since)
		c.Waiting = r.State == In && len(c.People) > 0 && !accepted && r.Last != 0
		c.Write = r.State == In && len(c.People) > 0 && !c.Waiting
		out[i] = c
	}
	return out, nil
}

// Get returns a conversation in which the viewer is, also as a request.
func (s *Service) Get(ctx context.Context, v access.Viewer, space id.ID) (c Conversation, err error) {
	if !v.SignedIn() {
		return c, errGone
	}
	var m mine
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		m, err = find(tx, space, v.User)
		return err
	}); err != nil {
		return c, err
	}
	if m.State == Refused {
		return c, errGone
	}
	all, err := s.show(ctx, v, []mine{m}, 0)
	if err != nil {
		return c, err
	}
	if c = all[0]; c.Pair && c.Write && len(c.People) == 1 {
		blocked, err := s.opt.People.Blocks(ctx, v.User, c.People[0].ID)
		if err != nil {
			return c, err
		}
		c.Write = !blocked
	}
	return c, nil
}

// Page is a part of a list. Next is the value for before in the next call, and it is zero at the end.
type Page struct {
	Conversations []Conversation
	Next          id.ID
}

// shown is the condition for the conversations in the lists. The ones with a person whom the viewer blocked or muted are not there, but only when nobody else is in them.
const shown = "WHERE m.state = ? AND s.last > m.since AND (s.pair = 0 OR NOT EXISTS (SELECT 1 FROM direct_member o WHERE o.space = s.id AND o.person <> m.person AND o.person {{in ids}}))"

func (s *Service) list(ctx context.Context, v access.Viewer, state State, before id.ID, n int) (p Page, err error) {
	if !v.SignedIn() {
		return p, errSignIn
	}
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	if err != nil {
		return p, err
	}
	if before == 0 {
		before = 1<<63 - 1
	}
	var askers []id.ID // whose conversations are not in the list
	if state == Asked {
		askers = hidden // a person whom the viewer hides cannot ask them, also not together with others
	}
	var rows []mine
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[mine]("SELECT "+columns+from+shown+" AND NOT (s.author {{in ids}}) AND s.last < ? ORDER BY s.last DESC LIMIT ?", v.User, state, db.List(hidden), db.List(askers), before, pageSize+1)
		return err
	}); err != nil {
		return p, err
	}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		p.Next = rows[pageSize-1].Last
	}
	p.Conversations, err = s.show(ctx, v, rows, n)
	return p, err
}

// List returns the conversations of the viewer, the one with the newest message first.
func (s *Service) List(ctx context.Context, v access.Viewer, before id.ID) (Page, error) {
	return s.list(ctx, v, In, before, 100)
}

// Requests returns the conversations that wait for an answer of the viewer, the newest one first. Each has the words of its message, without pictures and links.
func (s *Service) Requests(ctx context.Context, v access.Viewer, before id.ID) (Page, error) {
	return s.list(ctx, v, Asked, before, 500)
}

// Asks reports whether a message is a request that waits for the viewer.
func (s *Service) Asks(ctx context.Context, v access.Viewer, message id.ID) (yes bool, err error) {
	if !v.SignedIn() || message == 0 {
		return false, nil
	}
	return yes, s.db.Read(ctx, func(tx *db.Tx) (err error) {
		yes, err = tx.One[bool]("SELECT EXISTS (SELECT 1"+from+"WHERE m.state = ? AND s.last = ? AND s.last > m.since)", v.User, Asked, message)
		return err
	})
}

// Counts has the numbers for a badge. They stop at 100.
type Counts struct {
	New      int `json:"new"`      // conversations with a message that the person did not read
	Requests int `json:"requests"` // requests that wait
}

// Count returns the numbers of the viewer.
func (s *Service) Count(ctx context.Context, v access.Viewer) (c Counts, err error) {
	if !v.SignedIn() {
		return c, nil
	}
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	if err != nil {
		return c, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if c.New, err = tx.One[int]("SELECT COUNT(*) FROM (SELECT 1"+from+shown+" AND s.last > m.seen LIMIT ?) x", v.User, In, db.List(hidden), maxCount); err != nil {
			return err
		}
		c.Requests, err = tx.One[int]("SELECT COUNT(*) FROM (SELECT 1"+from+shown+" AND NOT (s.author {{in ids}}) LIMIT ?) x", v.User, Asked, db.List(hidden), db.List(hidden), maxCount)
		return err
	})
	return c, err
}
