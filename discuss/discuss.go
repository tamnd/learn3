// Package discuss has the questions of learners, the threads of a channel, the comments under a thing, the talks about the prompts of a text, the reports of errors in a book, and the proofs that other people check. A question can be about a thing, as an exercise, and it has answers, replies to them, and one answer that the asker marks.
//
// A talk has two levels. An answer belongs to the question, and a reply belongs to an answer. A reply to a reply is in the same list, so nobody has to follow a tree.
package discuss

import (
	"cmp"
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Options has what the service needs from the program.
type Options struct {
	// People has the authors. It is necessary.
	People access.People

	// Cards gives the title and the address of a reference. Without it, a reference shows its own words, and a question can be about any thing.
	Cards ref.Lookup

	// Places returns what the viewer of the context can see of some spots: the thing with its author, and the words of the prompt. A spot that is not there, or that the viewer cannot see, is absent. Without it, there are only questions.
	Places func(ctx context.Context, spots []Spot) (map[Spot]Place, error)

	// Passage returns the text of a thing in the current edition of its book, for a report of an error. Without it, there are no reports.
	Passage func(ctx context.Context, thing ref.Ref, lang string) (Passage, error)

	// Attempt returns the work of the viewer of the context on an exercise, for a proof that other people check. Without it, there are no checks of proofs.
	Attempt func(ctx context.Context, attempt id.ID) (Attempt, error)

	// Helped says how many people an answer helped. Answers that helped more people come first. Without it, the oldest one is the first.
	Helped func(ctx context.Context, answers []ref.Ref) (map[ref.Ref]int, error)

	// Mentions returns the threads whose texts name one of some things, the newest ones first. Then a list about a thing has the questions that only name it too. Without it, the list has the questions that somebody asked about the thing.
	Mentions func(ctx context.Context, v access.Viewer, things []ref.Ref) ([]id.ID, error)

	// Concepts returns the concepts that some things are about, with their current names: a concept itself, the ones of an exercise, and the ones that a section defines. The concepts of the first thing come first. Together with Known, it gives a person the open questions that they can perhaps answer. The program needs the event bus for it.
	Concepts func(ctx context.Context, things []ref.Ref) ([]ref.Ref, error)

	// Known returns the concepts that the viewer knows, each one with all its names.
	Known func(ctx context.Context, v access.Viewer) ([]ref.Ref, error)

	// Forums returns a channel with threads as the viewer sees it. A channel that is not there, that has no threads, or that the viewer cannot see, is the zero Forum. Without it, there are only threads that everybody can read. The program needs the event bus for it.
	Forums func(ctx context.Context, v access.Viewer, channel id.ID) (Forum, error)

	// Subject is the subject of a label in a text that does not name one, as "math".
	Subject string

	// Math shows the formulas. Without it, they show their source.
	Math doc.Math

	// MayWrite returns an error for a person who cannot write now, as moderate.Service.MayWrite does. Without it, everybody with an account can.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Newcomers has the limits for new accounts, Limits when nil.
	Newcomers *Newcomers

	// Pace is the speed of a person. A new text uses 2, and an edit and a mark use 1. The default is 20 in a minute, and 40 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Service has all actions on questions and their answers.
type Service struct {
	db      *db.DB
	opt     Options
	profile doc.Profile
	html    doc.Renderer
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil {
		return nil, errs.New(errs.Internal, "discuss: the option People is missing")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Newcomers == nil {
		opt.Newcomers = &Limits
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 20, Burst: 40}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{db: d, opt: opt, profile: doc.Answer.In(opt.Subject), html: doc.Renderer{Math: opt.Math}}, nil
}

// Name returns "discuss".
func (s *Service) Name() string { return "discuss" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// The largest numbers.
const (
	MaxTitle   = 160   // characters in the title of a question
	MaxText    = 10000 // characters in a question, in what the asker tried, and in an answer
	MaxReply   = 2000  // characters in a reply
	MaxAnswers = 500   // answers to one question
	MaxReplies = 200   // replies to one answer
)

// Kind says what a thread is.
type Kind string

// Question is a thread with answers, and the asker can mark one of them.
const Question Kind = "question"

// Room says that a thread is a room: the comments under a thing, or the talk about a prompt.
func (k Kind) Room() bool { return k == Under || k == Prompt }

// Gives says how much of the solution an answer has. Only an answer to a question about an exercise needs it.
type Gives string

// What an answer gives.
const (
	Hint     Gives = "hint"
	Solution Gives = "solution"
)

// Thread is a question or a room as one viewer sees it. A room has no author and no text. Its title is the one of the thing, and its HTML has the prompt.
type Thread struct {
	ID        id.ID         `json:"id,omitzero"` // zero for a room without comments
	Kind      Kind          `json:"kind"`
	Author    access.Person `json:"author,omitzero"`
	About     ref.Ref       `json:"about,omitzero"` // the thing that the question is about
	Card      *ref.Card     `json:"card,omitzero"`  // the card of About, after Finish
	N         int           `json:"n,omitzero"`     // the number of the prompt, for a talk
	Title     string        `json:"title"`
	Heading   string        `json:"title_html"`
	Text      string        `json:"text"`
	HTML      string        `json:"html"`
	Tried     string        `json:"tried,omitzero"` // what the asker tried, or what the readers of a proof must look at
	TriedHTML string        `json:"tried_html,omitzero"`
	Lang      string        `json:"lang,omitzero"`

	Answers int       `json:"answers"`
	Marked  id.ID     `json:"marked,omitzero"` // the answer that the asker marked
	At      time.Time `json:"at,omitzero"`
	Active  id.ID     `json:"active"`  // the newest thing in the talk. The lists are in this order, and the id has its time
	Version int       `json:"version"` // from 1. Send it back with an edit
	Edited  time.Time `json:"edited,omitzero"`
	Removed bool      `json:"removed,omitzero"` // only the answers are left
	Hidden  bool      `json:"hidden,omitzero"`  // a moderator hid it. Its author still sees it, and other people see a place with no text
	Owner   id.ID     `json:"owner,omitzero"`   // the author of the thing, for a room
	Closed  bool      `json:"closed,omitzero"`  // nobody can write a new answer or comment
	Error   *Report   `json:"error,omitzero"`   // for a report of an error in a book
	Proof   *Standing `json:"proof,omitzero"`   // for a proof that other people check
	Private bool      `json:"private,omitzero"` // not everybody can open the thing that the room is under, as a shared note
	Channel id.ID     `json:"channel,omitzero"` // the channel of a group that the thread is in. Without it, everybody can read the thread
	May     *May      `json:"may,omitzero"`     // what the viewer can do, for a thread in a channel
}

// URL returns the address of the page.
func (t Thread) URL() string {
	if t.Kind.Room() {
		return Spot{t.About, t.N}.URL()
	}
	return address(t.ID)
}

// Spot returns where a room is.
func (t Thread) Spot() Spot { return Spot{t.About, t.N} }

func address(thread id.ID) string { return "/threads/" + thread.String() }

// Comment is an answer, or a reply to one.
type Comment struct {
	ID      id.ID         `json:"id"`
	Thread  id.ID         `json:"thread"`
	ReplyTo id.ID         `json:"reply_to,omitzero"` // the answer, for a reply
	Author  access.Person `json:"author,omitzero"`
	Gives   Gives         `json:"gives,omitzero"`
	Text    string        `json:"text"`
	HTML    string        `json:"html"`
	Lang    string        `json:"lang,omitzero"`

	Marked  bool      `json:"marked,omitzero"` // the asker marked it
	At      time.Time `json:"at"`
	Version int       `json:"version"`
	Edited  time.Time `json:"edited,omitzero"`
	Removed bool      `json:"removed,omitzero"` // only the replies are left
	Hidden  bool      `json:"hidden,omitzero"`  // as in Thread
	Check   *Check    `json:"check,omitzero"`   // for the check of a proof
}

type thread struct {
	ID     id.ID
	Author id.ID
	access.Audience
	Kind        Kind
	About       ref.Ref
	Place       int
	Channel     id.ID
	Closed      bool
	Title       string
	Body        string
	Tried       string
	HTML        string
	TriedHTML   string
	HTMLVersion int `db:"html_v"`
	Lang        string
	Marked      id.ID
	Answers     int
	Active      id.ID
	Version     int
	Edited      time.Time
	Hidden      bool
	Deleted     time.Time

	owner id.ID     // the author of the thing, for a room
	card  *ref.Card // the thing, for a room
	quiet bool      // the viewer can only read, for a room
	forum *Forum    // what the viewer can do in the channel, after inForum
}

const threads = "t.id, t.author, t.aud, t.aud_id, t.kind, t.about, t.place, t.channel, t.closed, t.title, t.body, t.tried, t.html, t.tried_html, t.html_v, t.lang, t.marked, t.answers, t.active, t.version, t.edited, t.hidden, t.deleted"

type comment struct {
	ID          id.ID
	Thread      id.ID
	ReplyTo     id.ID
	Author      id.ID
	Gives       Gives
	Body        string
	HTML        string
	HTMLVersion int `db:"html_v"`
	Lang        string
	Version     int
	Edited      time.Time
	Hidden      bool
	Deleted     time.Time
}

const comments = "c.id, c.thread, c.reply_to, c.author, c.gives, c.body, c.html, c.html_v, c.lang, c.version, c.edited, c.hidden, c.deleted"

var (
	errGone    = errs.New(errs.NotFound, "this page does not exist, or you cannot see it")
	errNoText  = errs.New(errs.NotFound, "this text does not exist, or you cannot see it")
	errChanged = errs.New(errs.Conflict, "the text changed after you opened it. Look at the new text and try again")
	errHidden  = errs.New(errs.Denied, "a moderator hid this, so nobody can answer it")
)

// text cleans a text and checks its length.
func text(field, text string, most int) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\r\n", "\n"))
	if n := utf8.RuneCountInString(text); n > most {
		return "", errs.Field(field, "this text has at most %d characters, and yours has %d", most, n)
	}
	return text, nil
}

func (s *Service) render(text string) (string, *doc.Doc) {
	d, _ := doc.Parse(text, s.profile)
	html, _ := s.html.Render(d)
	return html, d
}

// heading returns the title as HTML. It has formulas and no links, because the title itself is a link in a list.
func (s *Service) heading(title string) string {
	d, _ := doc.Parse(title, doc.Line)
	return s.html.Start(d, 4*MaxTitle)
}

// plain returns a title without marks.
func plain(title string) string {
	d, _ := doc.Parse(title, doc.Line)
	return d.Text()
}

func (s *Service) mayWrite(ctx context.Context, v access.Viewer) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to write")
	}
	if s.opt.MayWrite == nil {
		return nil
	}
	return s.opt.MayWrite(ctx, v)
}

// language returns the language of a new text.
func language(v access.Viewer, lang string) (string, error) {
	if len(lang) > 8 {
		return "", errs.Field("lang", "a language is a short word, as en or vi")
	}
	if lang == "" {
		return v.Lang, nil
	}
	return lang, nil
}

// mentions returns the people in a text, without the author and without people who blocked the author.
func (s *Service) mentions(ctx context.Context, author id.ID, docs ...*doc.Doc) (list []id.ID, err error) {
	var handles []string
	for _, d := range docs {
		for _, r := range d.Refs() {
			if h, ok := strings.CutPrefix(r.Key, "@"); ok && r.Kind == ref.User {
				handles = append(handles, h)
			}
		}
	}
	if len(handles) == 0 {
		return nil, nil
	}
	found, err := s.opt.People.Handles(ctx, handles)
	if err != nil {
		return nil, err
	}
	for _, h := range handles {
		person := found[h]
		if person == 0 || person == author || slices.Contains(list, person) {
			continue
		}
		blocks, err := s.opt.People.Blocks(ctx, author, person)
		if err != nil {
			return nil, err
		}
		if !blocks {
			list = append(list, person)
		}
	}
	return list, nil
}

// Details is the data of the events: thread.created, thread.edited and thread.deleted for a question, a report or a proof, thread.sorted and thread.revised for a report, proof.checked for a proof with a new verdict, comment.created, comment.edited, comment.deleted and comment.marked for an answer, a check or a reply, and check.confirmed for a check that is confirmed, or that is not confirmed any more. The event forum.shifted is only for this package.
type Details struct {
	Kind         Kind    `json:"kind,omitzero"`
	Thread       id.ID   `json:"thread,omitzero"`
	Asker        id.ID   `json:"asker,omitzero"`         // the person who asked, or the author of the thing that the comments are under
	Answer       id.ID   `json:"answer,omitzero"`        // the answer that a reply belongs to
	AnswerAuthor id.ID   `json:"answer_author,omitzero"` // the author of that answer
	Under        ref.Ref `json:"under,omitzero"`         // the thing that a comment is under, when there is no question
	Mentions     []id.ID `json:"mentions,omitzero"`      // people in the text. An edit has all of them, not only the new ones
	State        State   `json:"state,omitzero"`         // the new state of a report
	Edition      string  `json:"edition,omitzero"`       // the edition that changed the text of a report
	Stage        Stage   `json:"stage,omitzero"`         // the new stage of a proof
	Verdict      Verdict `json:"verdict,omitzero"`       // the verdict of a check, or of all checks of a proof. It is empty when they do not agree, and when the proof was deleted
	Version      int     `json:"version,omitzero"`       // the version of the proof that the verdict is for
	Hint         bool    `json:"hint,omitzero"`          // the author of the proof read a hint
	Confirmed    bool    `json:"confirmed,omitzero"`     // the check is confirmed now
}

// about returns the things and the tags in texts, and more things. Each one is there once.
func about(docs []*doc.Doc, more ...ref.Ref) (list []ref.Ref) {
	add := func(r ref.Ref) {
		if !r.IsZero() && !slices.Contains(list, r) {
			list = append(list, r)
		}
	}
	for _, d := range docs {
		for _, r := range d.Refs() {
			add(r)
		}
		for _, t := range d.Tags() {
			add(ref.Ref{Kind: ref.Tag, Key: t})
		}
	}
	for _, r := range more {
		add(r)
	}
	return list
}

// asked writes an event about a question. Other features keep a copy of the audience, as the table of tags, and nobody can see a hidden question.
func (s *Service) asked(tx *db.Tx, kind string, actor id.ID, t thread, det Details, docs ...*doc.Doc) error {
	det.Kind = t.Kind
	e := event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.Thread, t.ID), Author: t.Author, Audience: t.Audience, At: s.now()}
	if t.Hidden {
		e.Audience = access.Audience{}
	}
	if docs != nil {
		e.About = about(docs, t.About)
	}
	return event.Append(tx, e, det)
}

// said writes an event about an answer or a reply.
func (s *Service) said(tx *db.Tx, kind string, actor id.ID, t thread, c comment, det Details, docs ...*doc.Doc) error {
	det.Kind, det.Thread, det.Asker, det.Answer = t.Kind, t.ID, cmp.Or(t.Author, t.owner), c.ReplyTo
	if t.Kind == Under {
		det.Under = t.About
	}
	e := event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.Comment, c.ID), Author: c.Author, Audience: t.Audience, At: s.now()}
	if t.Hidden || c.Hidden {
		e.Audience = access.Audience{}
	}
	if docs != nil {
		e.About = about(docs, t.About)
	}
	return event.Append(tx, e, det)
}

// count makes the numbers of threads new after a change of their comments. It also takes a mark away when its answer is not there any more.
func count(tx *db.Tx, list ...id.ID) error {
	const there = "FROM discuss_comment c WHERE c.thread = discuss_thread.id AND c.deleted = 0 AND c.hidden = 0"
	_, err := tx.Exec(`UPDATE discuss_thread SET
		answers = (SELECT COUNT(*) `+there+` AND c.reply_to = 0),
		active = COALESCE((SELECT MAX(c.id) `+there+`), id),
		marked = COALESCE((SELECT c.id `+there+` AND c.id = discuss_thread.marked), 0)
		WHERE id {{in ids}}`, db.List(list))
	return err
}

// sweep deletes the empty places that no text needs: replies, answers without replies, and questions without answers. Then it counts.
func sweep(tx *db.Tx, list ...id.ID) error {
	for _, q := range []string{
		"DELETE FROM discuss_comment WHERE thread {{in ids}} AND deleted > 0 AND reply_to > 0",
		"DELETE FROM discuss_comment WHERE thread {{in ids}} AND deleted > 0 AND NOT EXISTS (SELECT 1 FROM discuss_comment r WHERE r.thread = discuss_comment.thread AND r.reply_to = discuss_comment.id)",
		"DELETE FROM discuss_thread WHERE id {{in ids}} AND deleted > 0 AND NOT EXISTS (SELECT 1 FROM discuss_comment c WHERE c.thread = discuss_thread.id)",
		"DELETE FROM discuss_erratum WHERE thread {{in ids}} AND NOT EXISTS (SELECT 1 FROM discuss_thread t WHERE t.id = discuss_erratum.thread)",
		"DELETE FROM discuss_near WHERE thread {{in ids}} AND NOT EXISTS (SELECT 1 FROM discuss_thread t WHERE t.id = discuss_near.thread AND t.deleted = 0)",
	} {
		if _, err := tx.Exec(q, db.List(list)); err != nil {
			return err
		}
	}
	return count(tx, list...)
}
