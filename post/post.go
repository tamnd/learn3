// Package post has the short texts of people: posts, replies, quotes and their timelines.
//
// A post has an audience. A reply always has the audience of the talk that it is in, so a person who can read a talk can read all of it.
package post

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
	"github.com/tamnd/learn3/blob"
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

	// Follows returns the people whom a person follows, for the timeline Following. Without it, the timeline has only the posts of the person.
	Follows func(ctx context.Context, person id.ID) ([]id.ID, error)

	// Cards gives the title and the address of a reference. Without it, a reference shows its own words.
	Cards ref.Lookup

	// Channels returns a channel for news as a viewer sees it. The channel is empty when there is none for this viewer. Without it, all posts are posts of people.
	Channels func(ctx context.Context, v access.Viewer, channel id.ID) (Channel, error)

	// Subject is the subject of a label in a text that does not name one, as "math".
	Subject string

	// Math shows the formulas. Without it, they show their source.
	Math doc.Math

	// Pictures keeps the pictures. Without it, posts have no pictures.
	Pictures *blob.Pictures

	// MayWrite returns an error for a person who cannot write now, as moderate.Service.MayWrite does. Without it, everybody with an account can.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Newcomers has the limits for new accounts, Limits when nil.
	Newcomers *Newcomers

	// Pace is the speed of a person. A new text uses 2, and an edit and a vote use 1. The default is 20 in a minute, and 40 at once.
	Pace *pace.Limiter

	// Looks says that a viewer is a moderator with a report about a post, as moderate.Service.Looks does. Then the viewer can see its pictures.
	Looks func(ctx context.Context, v access.Viewer, object ref.Ref) (bool, error)

	// Done returns the numbers of a chapter or a book that a person read to its end, and nil when the person did not. Without it, there are no posts of the kind Finished.
	Done func(ctx context.Context, v access.Viewer, thing ref.Ref) (*Facts, error)

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Service has all actions on posts.
type Service struct {
	db      *db.DB
	opt     Options
	profile doc.Profile
	html    doc.Renderer
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil {
		return nil, errs.New(errs.Internal, "post: the option People is missing")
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
	return &Service{db: d, opt: opt, profile: doc.Post.In(opt.Subject), html: doc.Renderer{Math: opt.Math}}, nil
}

// Done returns the numbers of a chapter or a book that the viewer read to its end. When they did not, the result is an error with the text for them.
func (s *Service) Done(ctx context.Context, v access.Viewer, thing ref.Ref) (*Facts, error) {
	if s.opt.Done == nil {
		return nil, errs.Field("kind", "this site does not know what you finished")
	}
	f, err := s.opt.Done(ctx, v, thing)
	if err == nil && f == nil {
		err = errs.Field("about", "you did not read all of this yet")
	}
	return f, err
}

// Name returns "post".
func (s *Service) Name() string { return "post" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// Audience is the word for who can read a post.
type Audience string

// The audiences.
const (
	Everybody Audience = "everybody"
	Followers Audience = "followers" // the people who follow the author of the first post of the talk
	Group     Audience = "group"     // the people who can read the channel
)

// audience returns the word for an audience of the post.
func (p row) audience(a access.Audience) Audience {
	switch {
	case p.Channel != 0:
		return Group
	case a.Level == access.Public:
		return Everybody
	}
	return Followers
}

// Post is a post as one viewer sees it.
type Post struct {
	ID       id.ID         `json:"id"`
	Kind     Kind          `json:"kind,omitzero"`  // what the post is about says which section or book
	Facts    *Facts        `json:"facts,omitzero"` // for the kind Finished
	Author   access.Person `json:"author,omitzero"`
	Audience Audience      `json:"audience"`
	Text     string        `json:"text"`
	HTML     string        `json:"html"`
	Lang     string        `json:"lang,omitzero"`
	Pictures []Picture     `json:"pictures,omitzero"`

	Channel id.ID    `json:"channel,omitzero"` // the channel of a group that the post is in
	Place   *Channel `json:"-"`                // this channel
	May     *May     `json:"may,omitzero"`     // what the viewer can do there

	About ref.Ref   `json:"about,omitzero"` // the thing that the post is about
	Card  *ref.Card `json:"card,omitzero"`  // the card of About or of the first content that the text names, after Finish
	Quote *Quote    `json:"quote,omitzero"`
	Poll  *Poll     `json:"poll,omitzero"`

	Root    id.ID          `json:"root,omitzero"`     // the first post of the talk, for a reply
	ReplyTo id.ID          `json:"reply_to,omitzero"` // the post that this one answers
	Answers *access.Person `json:"answers,omitzero"`  // the author of that post
	Replies int            `json:"replies"`           // all replies in the talk, or for a reply its direct answers

	At      time.Time `json:"at"`
	Version int       `json:"version"` // from 1. Send it back with an edit
	Edited  time.Time `json:"edited,omitzero"`
	Removed bool      `json:"removed,omitzero"` // only the place in the talk is left
	Hidden  bool      `json:"hidden,omitzero"`  // a moderator hid it. Its author still sees it, and other people see a place with Removed
}

// Quote is another post in a box, with the text that it had when it was quoted.
type Quote struct {
	ID       id.ID         `json:"id,omitzero"`
	Author   access.Person `json:"author,omitzero"`
	Text     string        `json:"text,omitzero"`
	HTML     string        `json:"html,omitzero"`
	Pictures []Picture     `json:"pictures,omitzero"`
	At       time.Time     `json:"at,omitzero"`
	Poll     bool          `json:"poll,omitzero"`    // the post has a poll
	Changed  bool          `json:"changed,omitzero"` // the author changed the text later
	Hidden   bool          `json:"hidden,omitzero"`  // the post was deleted, or the viewer cannot see it. All other fields are empty
}

// Page is a part of a timeline, the newest post first.
type Page struct {
	Posts []Post
	Next  id.ID // give it to the next call. It is zero at the end
}

type row struct {
	ID     id.ID
	Author id.ID
	access.Audience
	Body         string
	HTML         string
	HTMLVersion  int `db:"html_v"`
	About        ref.Ref
	Quote        id.ID
	QuoteVersion int
	ReplyTo      id.ID
	Root         id.ID
	Channel      id.ID
	Lang         string
	Replies      int
	Version      int
	Edited       time.Time
	Deleted      time.Time
	Kind         Kind
	Facts        string

	place *Channel // the channel for the viewer, after readable
}

const columns = "p.id, p.author, p.aud, p.aud_id, p.body, p.html, p.html_v, p.about, p.quote, p.quote_version, p.reply_to, p.root, p.channel, p.lang, p.replies, p.version, p.edited, p.deleted, p.kind, p.facts"

var (
	errGone  = errs.New(errs.NotFound, "this post does not exist, or you cannot see it")
	errOther = errs.New(errs.Denied, "only the author can change a post")
)

// by says that the viewer wrote the post.
func (p row) by(v access.Viewer) bool { return v.SignedIn() && p.Author == v.User }

// MaxText is the largest number of characters in a post.
const MaxText = 2000

// clean checks a text and makes its HTML.
func (s *Service) clean(text string) (string, string, *doc.Doc, error) {
	text = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\r\n", "\n"))
	if n := utf8.RuneCountInString(text); n > MaxText {
		return "", "", nil, errs.Field("text", "a post has at most %d characters, and this one has %d", MaxText, n)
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

// Draft is a new post.
type Draft struct {
	Text     string   `json:"text"`
	Kind     Kind     `json:"kind"`     // understood, with a section in about, or finished, with a chapter or a book in about
	Audience Audience `json:"audience"` // everybody when it is empty. A reply has the audience of its talk, and a post in a channel the one of the channel
	Channel  id.ID    `json:"channel"`  // a channel for news. A reply is in the channel of its talk
	ReplyTo  id.ID    `json:"reply_to"`
	Quote    id.ID    `json:"quote"`
	About    ref.Ref  `json:"about"`
	Lang     string   `json:"lang"` // the language of the text, as "en"
	Pictures []Attach `json:"pictures"`
	Poll     *Ask     `json:"poll"`
}

// Details is the data of the events post.created, post.edited and post.deleted.
type Details struct {
	Root        id.ID   `json:"root,omitzero"`
	ReplyTo     id.ID   `json:"reply_to,omitzero"`
	ReplyAuthor id.ID   `json:"reply_author,omitzero"`
	Quote       id.ID   `json:"quote,omitzero"`
	QuoteAuthor id.ID   `json:"quote_author,omitzero"`
	Mentions    []id.ID `json:"mentions,omitzero"` // people in the text. An edit has all of them, not only the new ones
}

// Create publishes a post.
func (s *Service) Create(ctx context.Context, v access.Viewer, n Draft) (Post, error) {
	if !v.SignedIn() {
		return Post{}, errs.New(errs.SignIn, "sign in to write a post")
	}
	if err := s.mayWrite(ctx, v); err != nil {
		return Post{}, err
	}
	text, html, d, err := s.clean(n.Text)
	if err != nil {
		return Post{}, err
	}
	pictures, alts, err := s.attach(n.Pictures)
	if err != nil {
		return Post{}, err
	}
	choices, err := s.ask(n, text)
	if err != nil {
		return Post{}, err
	}
	facts, err := s.sort(ctx, v, n, text)
	if err != nil {
		return Post{}, err
	}
	if text == "" && n.Quote == 0 && len(pictures) == 0 && n.Kind != Finished {
		return Post{}, errs.Field("text", "the post is empty")
	}
	if len(n.Lang) > 8 {
		return Post{}, errs.Field("lang", "a language is a short word, as en or vi")
	}
	if n.Lang == "" {
		n.Lang = v.Lang
	}
	p := row{ID: s.opt.IDs.Next(), Author: v.User, Body: text, HTML: html, HTMLVersion: doc.Version, About: n.About, Lang: n.Lang, Version: 1, Kind: n.Kind, Facts: facts}
	var det Details
	switch n.Audience {
	case Everybody, "":
		p.Audience = access.Everybody
	case Followers:
		p.Audience = access.In(v.User)
	default:
		return Post{}, errs.Field("audience", "the audience is everybody or followers")
	}
	if n.ReplyTo != 0 {
		to, err := s.one(ctx, v, n.ReplyTo)
		if err != nil {
			return Post{}, err
		}
		if to.hidden() {
			return Post{}, errs.New(errs.Denied, "a moderator hid this post, so nobody can answer it")
		}
		p.ReplyTo, p.Root, p.Audience, p.Channel, p.place = to.ID, to.ID, to.Audience, to.Channel, to.place
		if to.Root != 0 {
			p.Root = to.Root
			// The person who started the talk can keep others out of it.
			if err := s.mayAnswer(ctx, v, to); err != nil {
				return Post{}, err
			}
		}
		det.Root, det.ReplyTo, det.ReplyAuthor = p.Root, p.ReplyTo, to.Author
	} else if n.Channel != 0 {
		c, err := s.Channel(ctx, v, n.Channel)
		if err != nil {
			return Post{}, err
		}
		p.Channel, p.place, p.Audience = c.ID, &c, c.Audience
	}
	if err := p.silent(); err != nil {
		return Post{}, err
	}
	if n.Quote != 0 {
		q, err := s.one(ctx, v, n.Quote)
		if err != nil {
			return Post{}, err
		}
		p.Quote, p.QuoteVersion = q.ID, q.Version
		det.Quote, det.QuoteAuthor = q.ID, q.Author
	}
	if !n.About.IsZero() {
		if _, err := s.About(ctx, v, n.About); err != nil {
			return Post{}, err
		}
	}
	if det.Mentions, err = s.mentions(ctx, v.User, d); err != nil {
		return Post{}, err
	}
	if err := s.opt.Pace.Person(v.User, 2); err != nil {
		return Post{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := s.newcomer(tx, v, p); err != nil {
			return err
		}
		if err := s.guard(tx, p.place); err != nil {
			return err
		}
		if p.ReplyTo != 0 {
			// Somebody can delete the post while the answer is on its way.
			n, err := tx.Exec("UPDATE post_post SET replies = replies + 1 WHERE id = ? AND deleted = 0", p.ReplyTo)
			if err != nil {
				return err
			}
			if n == 0 {
				return errGone
			}
			if p.Root != p.ReplyTo {
				if _, err := tx.Exec("UPDATE post_post SET replies = replies + 1 WHERE id = ?", p.Root); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec("INSERT INTO post_post (id, author, aud, aud_id, body, html, html_v, about, quote, quote_version, reply_to, root, channel, lang, replies, version, edited, deleted, kind, facts) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 1, 0, 0, ?, ?)",
			p.ID, p.Author, p.Level, p.Space, p.Body, p.HTML, p.HTMLVersion, p.About, p.Quote, p.QuoteVersion, p.ReplyTo, p.Root, p.Channel, p.Lang, p.Kind, p.Facts)
		if err != nil {
			return err
		}
		if err := s.take(tx, p.ID, p.Author, pictures, alts); err != nil {
			return err
		}
		if len(choices) > 0 {
			if err := s.open(tx, p.ID, choices, n.Poll.Days); err != nil {
				return err
			}
		}
		return s.event(tx, "post.created", v.User, p, d, det)
	})
	if err != nil {
		return Post{}, err
	}
	return s.show(ctx, v, p)
}

// About returns the card of a thing that a post can be about. It is nil when the program has no cards.
func (s *Service) About(ctx context.Context, v access.Viewer, about ref.Ref) (*ref.Card, error) {
	if s.opt.Cards == nil {
		return nil, nil
	}
	cards, err := s.opt.Cards(access.With(ctx, v), []ref.Ref{about})
	if err != nil {
		return nil, err
	}
	c, ok := cards[about]
	if !ok {
		return nil, errs.Field("about", "this thing does not exist, or you cannot see it")
	}
	return &c, nil
}

// Preview returns the HTML of a text that is not a post yet.
func (s *Service) Preview(ctx context.Context, view doc.View, text string) (string, error) {
	_, html, _, err := s.clean(text)
	if err != nil {
		return "", err
	}
	return html, doc.Finish(ctx, s.opt.Cards, view, &html)
}

// mayAnswer checks the first post of a talk. A talk whose first post was deleted goes on.
func (s *Service) mayAnswer(ctx context.Context, v access.Viewer, to row) error {
	if to.tends() {
		return nil
	}
	r, err := s.row(ctx, to.Root)
	if err != nil || r.Author == 0 {
		return err
	}
	blocks, err := s.opt.People.Blocks(ctx, v.User, r.Author)
	if err == nil && blocks {
		err = errGone
	}
	return err
}

// mentions returns the people in a text, without the author and without people who blocked the author.
func (s *Service) mentions(ctx context.Context, author id.ID, d *doc.Doc) (list []id.ID, err error) {
	var handles []string
	for _, r := range d.Refs() {
		if h, ok := strings.CutPrefix(r.Key, "@"); ok && r.Kind == ref.User {
			handles = append(handles, h)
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

func (s *Service) event(tx *db.Tx, kind string, actor id.ID, p row, d *doc.Doc, det Details) error {
	e := event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.Post, p.ID), Author: p.Author, Audience: p.Audience, At: s.now()}
	if d != nil {
		e.About = d.Refs()
		for _, t := range d.Tags() {
			e.About = append(e.About, ref.Ref{Kind: ref.Tag, Key: t})
		}
		if !p.About.IsZero() && !slices.Contains(e.About, p.About) {
			e.About = append(e.About, p.About)
		}
	}
	return event.Append(tx, e, det)
}

// Edit has the new text of a post, and the version that the author saw.
type Edit struct {
	Text    string   `json:"text"`
	Alts    []string `json:"alts"` // new descriptions of all pictures. Without it, they stay as they are
	Version int      `json:"version"`
}

// Edit changes the text of a post. The old text stays in the history, which everybody who sees the post can read. A new description of a picture takes the place of the old one.
func (s *Service) Edit(ctx context.Context, v access.Viewer, post id.ID, e Edit) (Post, error) {
	text, html, d, err := s.clean(e.Text)
	if err != nil {
		return Post{}, err
	}
	p, err := s.mine(ctx, v, post)
	if err != nil {
		return Post{}, err
	}
	if err := p.silent(); err != nil {
		return Post{}, err
	}
	if err := s.mayWrite(ctx, v); err != nil {
		return Post{}, err
	}
	pictures, err := s.attached(ctx, []id.ID{p.ID})
	if err != nil {
		return Post{}, err
	}
	alts, err := newAlts(pictures, e.Alts)
	if err != nil {
		return Post{}, err
	}
	polls, err := s.polls(ctx, v, []row{p})
	if err != nil {
		return Post{}, err
	}
	switch {
	case text == "" && p.Quote == 0 && len(pictures) == 0 && p.Kind != Finished, text == "" && polls[p.ID] != nil:
		return Post{}, errs.Field("text", "the post is empty")
	case text == p.Body && alts == nil:
		return s.show(ctx, v, p)
	case e.Version != p.Version:
		return Post{}, errs.New(errs.Conflict, "the post changed after you opened it. Look at the new text and try again")
	}
	if p.Kind == Understood {
		if err := sentence(text); err != nil {
			return Post{}, err
		}
	}
	det := Details{Root: p.Root, ReplyTo: p.ReplyTo, Quote: p.Quote}
	if det.Mentions, err = s.mentions(ctx, v.User, d); err != nil {
		return Post{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Post{}, err
	}
	since := p.Edited
	if since.IsZero() {
		since = p.ID.Time()
	}
	now := s.now()
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		for i, alt := range alts {
			if _, err := tx.Exec("UPDATE post_picture SET alt = ? WHERE post = ? AND n = ?", alt, p.ID, pictures[i].N); err != nil {
				return err
			}
		}
		if text == p.Body {
			return s.event(tx, "post.edited", v.User, p, d, det)
		}
		n, err := tx.Exec("UPDATE post_post SET body = ?, html = ?, html_v = ?, version = version + 1, edited = ? WHERE id = ? AND version = ? AND deleted = 0", text, html, doc.Version, now, p.ID, p.Version)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.New(errs.Conflict, "the post changed after you opened it. Look at the new text and try again")
		}
		if _, err := tx.Exec("INSERT INTO post_version (post, n, body, html, html_v, at) VALUES (?, ?, ?, ?, ?, ?)", p.ID, p.Version, p.Body, p.HTML, p.HTMLVersion, since); err != nil {
			return err
		}
		return s.event(tx, "post.edited", v.User, p, d, det)
	})
	if err != nil {
		return Post{}, err
	}
	if text != p.Body {
		p.Body, p.HTML, p.HTMLVersion, p.Edited = text, html, doc.Version, now
		p.Version++
	}
	return s.show(ctx, v, p)
}

// Delete deletes a post, its pictures and its history. When somebody answered it, its place stays in the talk with no text and no name. A person who looks after a channel can delete the posts of others there.
func (s *Service) Delete(ctx context.Context, v access.Viewer, post id.ID) error {
	p, err := s.one(ctx, v, post)
	if err == nil && !p.tends() && !p.by(v) {
		err = errOther
	}
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error { return s.remove(tx, v.User, p) })
}

// remove deletes a post for its author or for a moderator.
func (s *Service) remove(tx *db.Tx, actor id.ID, p row) error {
	// The number of replies can change after the first look, so the SQL decides what stays.
	n, err := tx.Exec("DELETE FROM post_post WHERE id = ? AND deleted = 0 AND replies = 0", p.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		n, err = tx.Exec(empty+" WHERE id = ? AND deleted = 0", s.now(), p.ID)
		if err != nil || n == 0 {
			return err
		}
	}
	for _, table := range []string{"post_version", "post_hidden"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE post = ?", p.ID); err != nil {
			return err
		}
	}
	if err := s.drop(tx, p.ID); err != nil {
		return err
	}
	if err := s.close(tx, p.ID); err != nil {
		return err
	}
	if p.ReplyTo != 0 {
		if _, err := tx.Exec("UPDATE post_post SET replies = replies - 1 WHERE id = ? OR id = ?", p.ReplyTo, p.Root); err != nil {
			return err
		}
	}
	return s.event(tx, "post.deleted", actor, p, nil, Details{Root: p.Root, ReplyTo: p.ReplyTo, Quote: p.Quote})
}

// empty takes everything of its author out of a post, and leaves its place.
const empty = "UPDATE post_post SET author = 0, body = '', html = '', about = '', quote = 0, quote_version = 0, lang = '', edited = 0, deleted = ?"

func (s *Service) row(ctx context.Context, post id.ID) (p row, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		p, err = tx.One[row]("SELECT "+columns+" FROM post_post p WHERE p.id = ?", post)
		return err
	})
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return p, err
}

// one returns a post that the viewer can read and answer.
func (s *Service) one(ctx context.Context, v access.Viewer, post id.ID) (row, error) {
	p, err := s.row(ctx, post)
	if err != nil {
		return p, err
	}
	can, err := s.readable(ctx, v, &p, p.Audience)
	if err != nil {
		return row{}, err
	}
	if !p.Deleted.IsZero() || !can {
		return row{}, errGone
	}
	if v.SignedIn() && v.User != p.Author && !p.tends() {
		blocks, err := s.opt.People.Blocks(ctx, v.User, p.Author)
		if err != nil {
			return row{}, err
		}
		if blocks {
			return row{}, errGone
		}
	}
	return p, nil
}

// mine returns a post that the viewer wrote.
func (s *Service) mine(ctx context.Context, v access.Viewer, post id.ID) (row, error) {
	p, err := s.one(ctx, v, post)
	if err == nil && !p.by(v) {
		return row{}, errOther
	}
	return p, err
}

// Get returns one post.
func (s *Service) Get(ctx context.Context, v access.Viewer, post id.ID) (Post, error) {
	p, err := s.one(ctx, v, post)
	if err != nil {
		return Post{}, err
	}
	return s.show(ctx, v, p)
}

func (s *Service) show(ctx context.Context, v access.Viewer, p row) (Post, error) {
	list, err := s.posts(ctx, v, []row{p}, nil)
	if err != nil {
		return Post{}, err
	}
	if list[0].Removed {
		return Post{}, errGone
	}
	return list[0], nil
}

// Version is one text of a post in time.
type Version struct {
	N    int       `json:"n"`
	Text string    `json:"text"`
	HTML string    `json:"html"`
	At   time.Time `json:"at"`
}

// Versions returns all texts of a post, the first one first and the current one last.
func (s *Service) Versions(ctx context.Context, v access.Viewer, post id.ID) (list []Version, err error) {
	p, err := s.Get(ctx, v, post)
	if err != nil {
		return nil, err
	}
	old, err := s.versions(ctx, "post = ? AND n < ?", post, p.Version)
	if err != nil {
		return nil, err
	}
	for _, o := range old {
		list = append(list, Version{N: o.N, Text: o.Body, HTML: o.HTML, At: o.At})
	}
	at := p.Edited
	if at.IsZero() {
		at = p.At
	}
	return append(list, Version{N: p.Version, Text: p.Text, HTML: p.HTML, At: at}), nil
}

type version struct {
	Post        id.ID
	N           int
	Body        string
	HTML        string
	HTMLVersion int `db:"html_v"`
	At          time.Time
}

func (s *Service) versions(ctx context.Context, where string, args ...any) (list []version, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[version]("SELECT post, n, body, html, html_v, at FROM post_version WHERE "+where+" ORDER BY post, n", args...)
		return err
	})
	for i, o := range list {
		list[i].HTML = s.fresh(o.Body, o.HTML, o.HTMLVersion)
	}
	return list, err
}

// posts makes rows ready for a viewer: the people, the quotes, and what each reply answers. A row whose author is not here any more becomes an empty place, and so does a post in a channel that the viewer cannot read. Hidden has the people whom the viewer does not see. With nil, posts asks for them when it needs them.
func (s *Service) posts(ctx context.Context, v access.Viewer, rows []row, hidden []id.ID) ([]Post, error) {
	var quotes, answers, people, withPictures []id.ID
	for _, p := range rows {
		people = append(people, p.Author)
		withPictures = append(withPictures, p.ID)
		if p.Quote != 0 {
			quotes = append(quotes, p.Quote)
		}
		if p.ReplyTo != 0 {
			answers = append(answers, p.ReplyTo)
		}
	}
	type answered struct{ ID, Author id.ID }
	quoted, author := map[id.ID]row{}, map[id.ID]id.ID{}
	if len(quotes)+len(answers) > 0 {
		err := s.db.Read(ctx, func(tx *db.Tx) error {
			if len(quotes) > 0 {
				filter, args := v.Where("p")
				list, err := tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.id {{in ids}} AND p.deleted = 0 AND "+filter, append([]any{db.List(quotes)}, args...)...)
				if err != nil {
					return err
				}
				for _, q := range list {
					quoted[q.ID] = q
					withPictures = append(withPictures, q.ID)
					people = append(people, q.Author)
				}
			}
			if len(answers) > 0 {
				list, err := tx.All[answered]("SELECT id, author FROM post_post WHERE id {{in ids}} AND deleted = 0", db.List(answers))
				if err != nil {
					return err
				}
				for _, a := range list {
					author[a.ID] = a.Author
					people = append(people, a.Author)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(quoted) > 0 && hidden == nil && v.SignedIn() {
		var err error
		if hidden, err = s.opt.People.Hidden(ctx, v.User); err != nil {
			return nil, err
		}
	}
	slices.Sort(people)
	persons, err := s.opt.People.People(ctx, slices.Compact(people))
	if err != nil {
		return nil, err
	}
	pictures, err := s.pictures(ctx, withPictures)
	if err != nil {
		return nil, err
	}
	polls, err := s.polls(ctx, v, append(slices.Collect(maps.Values(quoted)), rows...))
	if err != nil {
		return nil, err
	}
	was, err := s.was(ctx, rows)
	if err != nil {
		return nil, err
	}
	places := map[id.ID]*Channel{}
	for _, p := range rows {
		if _, ok := places[p.Channel]; !ok {
			if places[p.Channel], err = s.channel(ctx, v, p); err != nil {
				return nil, err
			}
		}
	}
	out := make([]Post, len(rows))
	for i, p := range rows {
		p.place = places[p.Channel]
		o := Post{ID: p.ID, Audience: p.audience(was[p.ID]), Channel: p.Channel, Place: p.place, May: p.may(v), Hidden: p.hidden(), Root: p.Root, ReplyTo: p.ReplyTo, Replies: p.Replies, At: p.ID.Time()}
		if a, ok := persons[author[p.ReplyTo]]; ok {
			o.Answers = &a
		}
		if person, ok := persons[p.Author]; ok && p.Deleted.IsZero() && (!p.hidden() || p.Author == v.User) && (p.Channel == 0 || p.place != nil) {
			o.Author, o.Text, o.HTML, o.Lang, o.About, o.Version, o.Edited = person, p.Body, s.fresh(p.Body, p.HTML, p.HTMLVersion), p.Lang, p.About, p.Version, p.Edited
			o.Kind, o.Facts = p.Kind, p.facts()
			o.Pictures, o.Poll = pictures[p.ID], polls[p.ID]
			if p.Quote != 0 {
				if o.Quote, err = s.quote(ctx, p, quoted[p.Quote], persons, hidden); err != nil {
					return nil, err
				}
				if !o.Quote.Hidden {
					o.Quote.Pictures, o.Quote.Poll = pictures[p.Quote], polls[p.Quote] != nil
				}
			}
		} else {
			o.Removed = true
		}
		out[i] = o
	}
	return out, nil
}

func (s *Service) quote(ctx context.Context, p, q row, persons map[id.ID]access.Person, hidden []id.ID) (*Quote, error) {
	person, ok := persons[q.Author]
	if !ok || slices.Contains(hidden, q.Author) {
		return &Quote{Hidden: true}, nil
	}
	out := &Quote{ID: q.ID, Author: person, Text: q.Body, HTML: s.fresh(q.Body, q.HTML, q.HTMLVersion), At: q.ID.Time()}
	if q.Version != p.QuoteVersion {
		old, err := s.versions(ctx, "post = ? AND n = ?", q.ID, p.QuoteVersion)
		if err != nil {
			return nil, err
		}
		if len(old) == 1 {
			out.Text, out.HTML, out.Changed = old[0].Body, old[0].HTML, true
		}
	}
	return out, nil
}

// Finish fills the references in posts for the viewer of the context: the titles in the texts, and the cards. The view has the words of the page.
func (s *Service) Finish(ctx context.Context, view doc.View, posts ...*Post) error {
	var refs []ref.Ref
	var texts []*string
	for _, p := range posts {
		texts = append(texts, &p.HTML)
		if p.Quote != nil {
			texts = append(texts, &p.Quote.HTML)
		}
		if !p.About.IsZero() {
			refs = append(refs, p.About)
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
	for _, p := range posts {
		if c, ok := view.Cards[p.About]; ok && !p.About.IsZero() {
			p.Card = &c
		} else if p.About.IsZero() {
			p.Card = named(p.HTML, view.Cards)
		}
	}
	return doc.Finish(ctx, nil, view, texts...)
}

// named returns the card of the first theorem, exercise, section, concept or volume that a reader sees in a text. The names of people and of other posts get no card.
func named(html string, cards map[ref.Ref]ref.Card) *ref.Card {
	for _, r := range doc.Shown(html) {
		if c, ok := cards[r]; ok && r.Subject() != "" {
			return &c
		}
	}
	return nil
}

// FinishVersions fills the references in the texts of a history.
func (s *Service) FinishVersions(ctx context.Context, view doc.View, list []Version) error {
	texts := make([]*string, len(list))
	for i := range list {
		texts[i] = &list[i].HTML
	}
	return doc.Finish(ctx, s.opt.Cards, view, texts...)
}
