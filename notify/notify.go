// Package notify tells a person what happened around them: an answer to their question, a check of their proof, a new follower.
//
// It has one list for each person, and letters with the same things in a digest. It does not know the other features. A program gives it the kinds of events to read and a function that says whom an event is for, so a feature of your own can have notifications too.
//
// The list has no text of a person in it. The names and the titles come from the other features at the moment when somebody reads the list, with the rights of the reader.
package notify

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
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/webpush"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	pageRows  = 100                 // rows that one page of the list looks at
	mostNames = 3                   // people whom one line of the list can name
	mostRows  = 1000                // of one person
	keepRows  = 90 * 24 * time.Hour // as long as the events
	oldNews   = 3 * 24 * time.Hour  // an event that is older has no new line. A site has such events after an update
)

var errSignIn = errs.New(errs.SignIn, "sign in to read your notifications")

// What says what happened.
type What string

// The things that can happen. The comment says what is new, and what it is about.
const (
	Replied   What = "replied"   // a reply, to the text of the person
	Quoted    What = "quoted"    // a post, that quotes the post of the person
	Named     What = "named"     // a text that has the name of the person in it
	Answered  What = "answered"  // an answer, to the question of the person
	Commented What = "commented" // a comment, under the text of the person

	Reviewed  What = "reviewed"  // a check, of the proof of the person. More is the verdict
	Decided   What = "decided"   // a proof of the person whose readers have a verdict together, which is in More, or "disputed"
	Solved    What = "solved"    // the answer of the person, that solved a question
	Agreed    What = "agreed"    // the check of the person, with which the author of the proof agrees
	Confirmed What = "confirmed" // the check of the person, with which another reader agrees
	Differs   What = "differs"   // the check of the person, when the other readers have another opinion
	Sorted    What = "sorted"    // a report of the person, whose new state is in More
	Revised   What = "revised"   // a report of the person, whose text is new in the edition that More names

	Helped What = "helped" // a text of the person that helped somebody

	Followed What = "followed" // a person who follows the person now
	Asked    What = "asked"    // a person who asks to follow the person
	Accepted What = "accepted" // a person who accepted the person as a follower

	Tagged What = "tagged" // a tag or a concept with a new text

	Offered What = "offered" // a question that the person can perhaps answer

	Applied  What = "applied"  // a person who asks to join a group that the person looks after
	Admitted What = "admitted" // a person who let the person into a group
	Ranked   What = "ranked"   // a person who changed what the person may do in a group
	Owns     What = "owns"     // a group that the person owns now
	Removed  What = "removed"  // a message of the person that somebody else deleted. It is about the topic of the message

	Wrote     What = "wrote"     // a message, in a conversation of the person
	Requested What = "requested" // a conversation that somebody began with the person, who did not accept it until now. It has no object

	Sent What = "sent" // a thing that a friend sent, for the list of what the person wants to learn

	Acted What = "acted" // a moderator decided something about the person or a text of theirs
)

// Topic is a set of things that a person switches on and off together.
type Topic string

// The topics, in the order of the settings.
const (
	Replies    Topic = "replies"
	Messages   Topic = "messages" // of the conversations between people, and the things that friends send
	Checks     Topic = "checks"
	Thanks     Topic = "thanks"
	Followers  Topic = "followers"
	Groups     Topic = "groups"
	Tags       Topic = "tags"
	Questions  Topic = "questions"  // one question a day that the person can perhaps answer. It is off until the person wants it
	Moderation Topic = "moderation" // nobody can switch it off
)

// Topics returns all topics, in the order of the settings. A site does not always have all of them, see Service.Topics.
func Topics() []Topic {
	return []Topic{Replies, Messages, Checks, Thanks, Followers, Groups, Tags, Questions, Moderation}
}

var topics = map[What]Topic{
	Replied: Replies, Quoted: Replies, Named: Replies, Answered: Replies, Commented: Replies,
	Reviewed: Checks, Decided: Checks, Agreed: Checks, Confirmed: Checks, Differs: Checks, Sorted: Checks, Revised: Checks,
	Helped: Thanks, Solved: Thanks,
	Followed: Followers, Asked: Followers, Accepted: Followers,
	Applied: Groups, Admitted: Groups, Ranked: Groups, Owns: Groups, Removed: Groups,
	Wrote: Messages, Requested: Messages, Sent: Messages,
	Tagged:  Tags,
	Offered: Questions,
	Acted:   Moderation,
}

// daily says that all things of one day are one line, also when they are about nothing in common.
func (w What) daily() bool { return w == Helped || w == Followed || w == Asked || w == Accepted }

// News is something that happened to one person.
type News struct {
	Person id.ID
	What   What
	About  ref.Ref // what the new thing belongs to, as the question of an answer. Lines about the same thing become one
	Object ref.Ref // the new thing
	Actor  id.ID   // who did it, or zero
	More   string  // as the comment of What says

	// Once is the name of this piece of news. A person gets news with the same name one time. When it is empty, it is the name of the object: a text that is an answer and has the name of the person in it is one piece of news, and an edit of it is none.
	Once string

	// Wait is for news that the person perhaps reads at this moment, as a message in a chat. Its push message goes out with the next run of the job, and only when the person did not see it until then.
	Wait bool

	// Seen is for news that the person already read. It is a line in the list, and no letter and no push message.
	Seen bool
}

// Options has what the service needs from the program.
type Options struct {
	// Kinds has the kinds of events that News understands.
	Kinds []string

	// News says whom an event is for. For one person, the first piece of news about an object counts. It is necessary.
	News func(ctx context.Context, e event.Event) ([]News, error)

	// Without has the topics that this site has no news for. The settings do not show them.
	Without []Topic

	// Offer returns a question that the viewer can perhaps answer, and that is not one of had. The service fills Person, What and Once. Zero news means that there is none today. Without it, the topic Questions is not there.
	Offer func(ctx context.Context, v access.Viewer, had []ref.Ref) (News, error)

	// Next returns what the viewer can learn next, for the reminder that a person can switch on. Without it, there are no reminders.
	Next func(ctx context.Context, v access.Viewer) (Lesson, error)

	// Week returns what the viewer did in the last seven days, for the letter on Sunday. Without it, there is no such letter.
	Week func(ctx context.Context, v access.Viewer) (Work, error)

	// Gone has the kinds of events that say that a thing was deleted, as "post.deleted". The lines about it go away.
	Gone []string

	// Cards gives the names and the addresses of things. It is necessary.
	Cards ref.Lookup

	// People has the names, and whom a person muted or blocked. It is necessary.
	People access.People

	// Viewer returns what a person may read, for work that does not come from a request of the person. An error of the kind NotFound says that the person left. It is necessary.
	Viewer func(ctx context.Context, person id.ID) (access.Viewer, error)

	// Mail sends letters. It needs URL and Address too. Without one of them, there are no letters.
	Mail mail.Sender

	// Address returns the mail address of a person, or an empty string.
	Address func(ctx context.Context, person id.ID) (string, error)

	// Push sends push messages to the browsers of people. It must return at once, as webpush.Queue does. It needs Sessions too. Without one of them, there are no push messages.
	Push webpush.Sender

	// Sessions returns the open sessions of a person, with the names of their browsers. A browser where the person signed out gets no push message.
	Sessions func(ctx context.Context, person id.ID) (map[id.ID]string, error)

	// URL is the address of the site, as https://learn.example.
	URL string

	// Site is the name of the site.
	Site string

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	// Now is the clock.
	Now func() time.Time
}

// Service has all actions on notifications.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.News == nil || opt.Cards == nil || opt.People == nil || opt.Viewer == nil {
		return nil, errs.New(errs.Internal, "notify: the options need News, Cards, People and Viewer")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	opt.Site = cmp.Or(opt.Site, "learn3")
	opt.URL = strings.TrimSuffix(opt.URL, "/")
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{d, opt}, nil
}

// Name returns "notify".
func (s *Service) Name() string { return "notify" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// HasMail says whether the site can send letters.
func (s *Service) HasMail() bool { return s.opt.Mail != nil && s.opt.Address != nil && s.opt.URL != "" }

// Subscribe reads the events.
func (s *Service) Subscribe(b *event.Bus) {
	if len(s.opt.Kinds) > 0 {
		b.On("notify", s.opt.Kinds, s.hear)
	}
	if len(s.opt.Gone) > 0 {
		b.On("notify.gone", s.opt.Gone, func(ctx context.Context, e event.Event) error {
			return s.exec(ctx, "DELETE FROM notify_item WHERE object = ? OR about = ?", e.Object, e.Object)
		})
	}
	b.On("notify.blocked", []string{"account.blocked"}, func(ctx context.Context, e event.Event) error {
		other, ok := e.Object.ID()
		if !ok {
			return nil
		}
		return s.exec(ctx, "DELETE FROM notify_item WHERE (person = ? AND actor = ?) OR (person = ? AND actor = ?)", e.Actor, other, other, e.Actor)
	})
}

func (s *Service) exec(ctx context.Context, query string, args ...any) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
}

// Signal is the kind of the live signal for a person whose number of new things is another one.
const Signal = "notify"

// change is exec with a signal to the open pages of the person when a row changed.
func (s *Service) change(ctx context.Context, person id.ID, query string, args ...any) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec(query, args...)
		if err != nil || n == 0 {
			return err
		}
		return live.Send(tx, live.Signal{Person: person, Kind: Signal})
	})
}

func (s *Service) hear(ctx context.Context, e event.Event) error {
	list, err := s.opt.News(ctx, e)
	if err != nil {
		return err
	}
	for _, n := range list {
		if err := s.tell(ctx, n, e.At); err != nil {
			return err
		}
	}
	return nil
}

// tell stores a piece of news, when the person wants it and can see what it is about.
func (s *Service) tell(ctx context.Context, n News, at time.Time) error {
	topic, ok := topics[n.What]
	if !ok {
		return errs.New(errs.Internal, "notify: there is no news %q", n.What)
	}
	if n.Person == 0 || n.Person == n.Actor {
		return nil
	}
	n.Once = cmp.Or(n.Once, n.Object.String())
	var known, device bool
	var set Settings
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if known, err = tx.One[bool]("SELECT COUNT(*) FROM notify_item WHERE person = ? AND once = ?", n.Person, n.Once); err != nil || known {
			return err
		}
		if set, _, err = settings(tx, n.Person); err != nil || !s.HasPush() {
			return err
		}
		device, err = tx.One[bool]("SELECT EXISTS (SELECT 1 FROM notify_device WHERE person = ?)", n.Person)
		return err
	})
	if err != nil || known {
		return err
	}
	c := set.Topics[topic]
	mails := map[Mail]int{Digest: 1, Soon: 2}[c.Mail]
	if set.Letters == Never || !s.HasMail() {
		mails = 0
	}
	push := c.Push && device
	if !c.Page && mails == 0 && !push {
		return nil
	}
	if n.Actor != 0 {
		hidden, err := s.opt.People.Hidden(ctx, n.Person)
		if err != nil || slices.Contains(hidden, n.Actor) {
			return err
		}
	}
	v, err := s.opt.Viewer(ctx, n.Person)
	if err != nil {
		if errs.KindOf(err) == errs.NotFound {
			return nil
		}
		return err
	}
	var refs []ref.Ref
	for _, r := range []ref.Ref{n.About, n.Object} {
		if !r.IsZero() && !slices.Contains(refs, r) {
			refs = append(refs, r)
		}
	}
	cards, err := s.opt.Cards(access.With(ctx, v), refs)
	if err != nil || len(cards) < len(refs) {
		return err
	}
	seen := n.Seen || s.now().Sub(at) > oldNews
	if seen {
		mails, push = 0, false
	}
	write := s.exec
	if c.Page && !seen {
		write = func(ctx context.Context, query string, args ...any) error {
			return s.change(ctx, n.Person, query, args...)
		}
	}
	err = write(ctx, "INSERT INTO notify_item (id, person, what, about, object, actor, more, once, at, shown, seen, mail, push) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (person, once) DO NOTHING",
		s.opt.IDs.Next(), n.Person, string(n.What), n.About, n.Object, n.Actor, n.More, n.Once, at, c.Page, seen, mails, push)
	if err != nil || !push || n.Wait || set.quiet(s.now()) {
		return err
	}
	return s.push(ctx, n.Person)
}
