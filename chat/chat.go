// Package chat has the short messages that people write to each other in a channel.
//
// A space is a channel or a conversation of some people. A conversation has one list of messages. A channel has topics, and each message is in one topic. A person who writes without a topic writes in the topic of the day. The package does not know who is in a channel and what each person may do there: the program says it with the option Place, and the service asks it before it shows or changes something.
//
//	talk, err := chat.New(d, chat.Options{People: accounts, Place: place})
//	m, err := talk.Send(ctx, viewer, channel, chat.Draft{Name: "Exercise 4", Text: "Who has the second step?"})
package chat

import (
	"context"
	"embed"
	"io/fs"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// The limits.
const (
	MaxText   = 8000 // characters in a message
	MaxName   = 80   // characters in the name of a topic
	MaxNonce  = 64   // bytes in the word that a client makes for a message
	MaxUnread = 99   // the largest number of unread messages that the service counts
	MaxHooks  = 10   // webhooks of a channel
	MaxHook   = 40   // characters in the name of a webhook
	MaxHere   = 200  // people in a group that shows who is there and who writes
)

const (
	pageSize  = 50 // messages
	topicSize = 30 // topics
	fewWords  = 80 // characters of a message in a list
)

// Rights has what a viewer may do in a space.
type Rights struct {
	Read    bool `json:"read"`    // see the space
	History bool `json:"history"` // read what came before the person joined
	Write   bool `json:"write"`
	Start   bool `json:"start"`   // start a topic with a name
	Move    bool `json:"move"`    // move the messages of others to another topic
	Resolve bool `json:"resolve"` // mark the topics of others as done
	Delete  bool `json:"delete"`  // delete the messages of others
	Hooks   bool `json:"hooks"`   // make and delete webhooks
}

// Place is a space as one viewer sees it.
type Place struct {
	ID       id.ID
	Name     string
	About    string          // some words about it
	Audience access.Audience // everybody who can read the texts
	Rights   Rights
	Since    id.ID // the id of the moment when the viewer joined. Zero for a person who only looks, and this person has no unread messages

	// People has the people of a conversation, and it is empty for a channel. A conversation has one topic, without a name. Its signals go to these people, because nobody else can know that it is there.
	People []access.Person

	// Crowd is how many people a channel is for. When it is zero or more than MaxHere, nobody sees who is there.
	Crowd int

	// Waiting says that the viewer wrote in a conversation and nobody accepted it until now. The viewer then has no right to write.
	Waiting bool
}

// Direct reports whether the space is a conversation and not a channel.
func (p Place) Direct() bool { return len(p.People) > 0 }

// silent is the error for a viewer without the right to write.
func (p Place) silent() error {
	if p.Direct() {
		return errSilent
	}
	return errWrite
}

// floor is the id below which the viewer sees nothing.
func (p Place) floor() id.ID {
	if p.Rights.History {
		return 0
	}
	return p.Since
}

// from is the id from which a topic is unread that the viewer never opened.
func (p Place) from() id.ID {
	if p.Since == 0 {
		return math.MaxInt64
	}
	return p.Since
}

// Options has what the service needs from the program.
type Options struct {
	// People has the authors. It is necessary.
	People access.People

	// Place returns a space for a viewer. A space that does not exist, or that the viewer cannot see, gives an error of the kind NotFound. It is necessary.
	Place func(ctx context.Context, v access.Viewer, space id.ID) (Place, error)

	// Cards gives the title and the address of a reference. Without it, a reference shows its own words.
	Cards ref.Lookup

	// Known says which sections of the library a person read. A message about another section is covered for this person until a click opens it. Without it, no message is covered. It needs Cards.
	Known func(ctx context.Context, v access.Viewer, sections []ref.Ref) (map[ref.Ref]bool, error)

	// Subject is the subject of a label in a text that does not name one, as "math".
	Subject string

	// Math shows the formulas. Without it, they show their source.
	Math doc.Math

	// MayWrite returns an error for a person who cannot write now, as moderate.Service.MayWrite does. Without it, everybody with an account can.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Read hears that a person read some topics, each one up to a message. It is in the transaction that keeps this, so an error undoes it. The program can then take away the news about these messages.
	Read func(tx *db.Tx, person id.ID, marks []Mark) error

	// Sent hears of each new message in a conversation. It is in the transaction that writes the message, so an error stops the message.
	Sent func(tx *db.Tx, space, author, message id.ID) error

	// Deleted hears that messages of a conversation went away, with the newest one that is left, or zero. It is in the same transaction too.
	Deleted func(tx *db.Tx, space, last id.ID) error

	// Live returns the hub that knows who has a chat open. Without it, nobody sees who is there and who writes.
	Live func() *live.Hub

	// Pace is the speed of a person. A message uses 1. The default is 30 in a minute, and 30 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Mark is the newest message that a person read in a topic.
type Mark struct {
	Space   id.ID `db:"-"`
	Topic   id.ID
	Message id.ID `db:"last"`
}

// Service has the messages.
type Service struct {
	db      *db.DB
	opt     Options
	profile doc.Profile
	html    doc.Renderer
	typing  *pace.Limiter // for the signals that a person writes
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil || opt.Place == nil {
		return nil, errs.New(errs.Internal, "chat: the option People or Place is missing")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 30, Burst: 30}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{db: d, opt: opt, profile: doc.Message.In(opt.Subject), html: doc.Renderer{Math: opt.Math}, typing: &pace.Limiter{PerMinute: 30, Burst: 10}}, nil
}

// Name returns "chat".
func (s *Service) Name() string { return "chat" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

var (
	errSignIn = errs.New(errs.SignIn, "sign in to write a message")
	errGone   = errs.New(errs.NotFound, "this message does not exist, or you cannot see it")
	errTopic  = errs.New(errs.NotFound, "this topic does not exist, or you cannot see it")
	errWrite  = errs.New(errs.Denied, "you cannot write in this channel")
	errSilent = errs.New(errs.Denied, "you cannot write in this conversation")
	errPlace  = errs.New(errs.NotFound, "this channel does not exist, or you cannot see it")
)

// place asks the program for a space.
func (s *Service) place(ctx context.Context, v access.Viewer, space id.ID) (Place, error) {
	p, err := s.opt.Place(ctx, v, space)
	if err == nil && !p.Rights.Read {
		err = errPlace
	}
	return p, err
}

// Place returns a space as the viewer sees it.
func (s *Service) Place(ctx context.Context, v access.Viewer, space id.ID) (Place, error) {
	return s.place(ctx, v, space)
}

type topicRow struct {
	ID       id.ID
	Space    id.ID
	Author   id.ID
	Name     string
	About    ref.Ref
	Day      string
	Messages int
	Last     id.ID
	Resolved time.Time
	Moved    id.ID
}

const topicColumns = "t.id, t.space, t.author, t.name, t.about, t.day, t.messages, t.last, t.resolved, t.moved"

type messageRow struct {
	ID          id.ID
	Space       id.ID
	Topic       id.ID
	Author      id.ID
	Reply       id.ID
	Body        string
	HTML        string
	HTMLVersion int `db:"html_v"`
	Version     int
	Edited      time.Time
	Deleted     time.Time
	Held        time.Time // a moderator of the site hid it
	Section     ref.Ref   // what it is about
}

func (m messageRow) part() part { return part{m.Space, m.Author, m.Section} }

const messageColumns = "m.id, m.space, m.topic, m.author, m.reply, m.body, m.html, m.html_v, m.version, m.edited, m.deleted, m.held, m.section"

// clean checks a text and makes its HTML.
func (s *Service) clean(text string) (string, string, *doc.Doc, error) {
	text = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\r\n", "\n"))
	if text == "" {
		return "", "", nil, errs.Field("text", "the message is empty")
	}
	if n := utf8.RuneCountInString(text); n > MaxText {
		return "", "", nil, errs.Field("text", "a message has at most %d characters, and this one has %d", MaxText, n)
	}
	d, _ := doc.Parse(text, s.profile)
	html, _ := s.html.Render(d)
	return text, html, d, nil
}

// fresh returns the stored HTML, or makes it again when an older version of the program made it.
func (s *Service) fresh(body, html string, version int) string {
	if version == doc.Version {
		return html
	}
	d, _ := doc.Parse(body, s.profile)
	html, _ = s.html.Render(d)
	return html
}

// words returns the first words of a text in one line, with at most n characters.
func (s *Service) words(body string, n int) string {
	d, _ := doc.Parse(body, s.profile)
	words := []rune(strings.Join(strings.Fields(d.Text()), " "))
	if len(words) <= n {
		return string(words)
	}
	cut := string(words[:n])
	if i := strings.LastIndexByte(cut, ' '); i > len(cut)/2 {
		cut = cut[:i]
	}
	return cut + "…"
}
