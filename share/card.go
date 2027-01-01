package share

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json/v2"
	"io/fs"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	// MaxLinks is the largest number of links of one person.
	MaxLinks = 200

	// MaxTitle is the largest number of characters in the large words of a card.
	MaxTitle = 600
)

// Kind says what a card is about.
type Kind string

// The kinds of cards.
const (
	Sentence Kind = "sentence" // what the person understood in a section
	Chapter  Kind = "chapter"  // a chapter that they read to its end. The thing is a section of it
	Book     Kind = "book"     // the same for a book
	Week     Kind = "week"     // the last seven days
)

// Card is what other people see of the learning of a person. The words are in the language of that person.
type Card struct {
	Kind  Kind       `json:"kind"`
	About ref.Ref    `json:"about,omitzero"` // the section, the first page of the chapter, or the book
	Above string     `json:"above,omitzero"` // as the name of the book
	Title string     `json:"title"`          // the sentence, or the name of the chapter
	Under string     `json:"under,omitzero"` // as the name of the section
	Facts string     `json:"facts,omitzero"` // as "7 sections, 9 exercises"
	Tiles string     `json:"tiles,omitzero"` // one digit from 0 to 3 for each section, or for each day of a week
	Says  string     `json:"says,omitzero"`  // the text that the person can send with the link. It is not on the card
	Look  cover.Look `json:"look"`
	Named bool       `json:"named"` // the name and the face of the person are on the card
}

// Link opens one card for everybody who has it.
type Link struct {
	ID     id.ID  `json:"id"`
	Card   Card   `json:"card"`
	Closed bool   `json:"closed,omitzero"` // by a moderator
	Secret string `json:"-"`               // only in the answer of Share, because the server keeps a hash
}

// Made is the time of the link.
func (l Link) Made() time.Time { return l.ID.Time() }

// Shared is a card as a reader of its link sees it. The author is for the program. A page shows them only when the card has the name.
type Shared struct {
	Link
	Author access.Person
}

// SecretKind is the kind of a reference with the secret of a link as its key. LinkKind is the kind of the same link for the moderators, with its id as the key.
const (
	SecretKind ref.Kind = "shown"
	LinkKind   ref.Kind = "sharelink"
)

// URL returns the address of a card.
func URL(secret string) string { return "/s/" + secret }

// Options has what the service needs from the program.
type Options struct {
	// People returns persons. One whose account is closed is not there, and then their links do not work. It is necessary.
	People access.People

	// MayWrite returns an error for a person whom a moderator of the site stopped. Without it, everybody may share.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// IDs makes the ids. All features of one app share it. It is necessary.
	IDs *id.Source

	Pace *pace.Limiter
}

// Service keeps the links.
type Service struct {
	db  *db.DB
	opt Options
}

// New makes the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil || opt.IDs == nil {
		return nil, errs.New(errs.Internal, "share: the options need People and IDs")
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 10, Burst: 30}
	}
	return &Service{d, opt}, nil
}

// Name returns "share".
func (s *Service) Name() string { return "share" }

// Migrations returns the table.
func (s *Service) Migrations() fs.FS { return files }

var errGone = errs.New(errs.NotFound, "this link does not work any more. Ask the person who gave it to you for a new one")

// Share makes a link to a card. It is the only answer with the secret.
func (s *Service) Share(ctx context.Context, v access.Viewer, c Card) (l Link, err error) {
	if !v.SignedIn() {
		return l, errs.ErrSignIn
	}
	if s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return l, err
		}
	}
	c.Title = strings.TrimSpace(c.Title)
	switch c.Kind {
	case Sentence, Chapter, Book, Week:
	default:
		return l, errs.Field("kind", "there is no such card")
	}
	if n := utf8.RuneCountInString(c.Title); n == 0 || n > MaxTitle {
		return l, errs.Field("title", "a card needs some words, and at most %d characters", MaxTitle)
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return l, err
	}
	text, err := json.Marshal(c)
	if err != nil {
		return l, err
	}
	l = Link{ID: s.opt.IDs.Next(), Card: c, Secret: rand.Text()}
	return l, s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM share_link WHERE author = ?", v.User)
		if err != nil {
			return err
		}
		if n >= MaxLinks {
			return errs.New(errs.Conflict, "you have %d links. Delete one of them first", MaxLinks)
		}
		_, err = tx.Exec("INSERT INTO share_link (id, author, hash, card, closed) VALUES (?, ?, ?, ?, 0)", l.ID, v.User, hash(l.Secret), string(text))
		return err
	})
}

type row struct {
	ID     id.ID
	Author id.ID
	Card   string
	Closed bool
}

const columns = "id, author, card, closed"

func (r row) link() (l Link, err error) {
	l = Link{ID: r.ID, Closed: r.Closed}
	return l, json.Unmarshal([]byte(r.Card), &l.Card)
}

// Open returns the card of a secret. The author can open a card that a moderator closed.
func (s *Service) Open(ctx context.Context, v access.Viewer, secret string) (out Shared, err error) {
	var r row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		r, err = tx.One[row]("SELECT "+columns+" FROM share_link WHERE hash = ?", hash(secret))
		return err
	})
	if errs.KindOf(err) == errs.NotFound && err != nil || err == nil && r.Closed && r.Author != v.User {
		return out, errGone
	}
	if err != nil {
		return out, err
	}
	if out.Author, err = s.Person(ctx, r.Author); err != nil {
		return out, err
	}
	out.Link, err = r.link()
	out.Secret = secret
	return out, err
}

// Person returns the person whose name is on a card. The error is the one of a link that does not work when the account is closed.
func (s *Service) Person(ctx context.Context, person id.ID) (p access.Person, err error) {
	people, err := s.opt.People.People(ctx, []id.ID{person})
	if err != nil {
		return p, err
	}
	p, ok := people[person]
	if !ok || p.Gone {
		return p, errGone
	}
	return p, nil
}

// Links returns the links of the viewer, the newest first.
func (s *Service) Links(ctx context.Context, v access.Viewer) ([]Link, error) {
	if !v.SignedIn() {
		return nil, errs.ErrSignIn
	}
	out := []Link{}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[row]("SELECT "+columns+" FROM share_link WHERE author = ? ORDER BY id DESC", v.User) {
			if err != nil {
				return err
			}
			l, err := r.link()
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return nil
	})
}

// Delete switches a link off. It stops at once, and nobody can switch it on again.
func (s *Service) Delete(ctx context.Context, v access.Viewer, link id.ID) error {
	if !v.SignedIn() {
		return errs.ErrSignIn
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("DELETE FROM share_link WHERE id = ? AND author = ?", link, v.User)
		if err == nil && n == 0 {
			err = errs.New(errs.NotFound, "this link does not exist")
		}
		return err
	})
}

func hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// Kinds returns SecretKind, so that a reader of a card can report it.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{SecretKind} }

// Resolve makes cards for the links that the viewer has.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	for _, r := range refs {
		x, err := s.Open(ctx, v, r.Key)
		if errs.KindOf(err) == errs.NotFound && err != nil {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[r] = ref.Card{Ref: r, Title: x.Card.Title, URL: URL(r.Key)}
	}
	return out, nil
}

// Copy returns the words of a card for a report to the moderators.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (card ref.Card, text string, err error) {
	var r row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		r, err = find(tx, object)
		return err
	})
	if err != nil {
		return card, "", err
	}
	l, err := r.link()
	return ref.Card{Ref: ref.Of(LinkKind, r.ID), Title: l.Card.Title, Author: r.Author}, strings.Join([]string{l.Card.Above, l.Card.Title, l.Card.Under, l.Card.Facts}, "\n"), err
}

// find returns a link for the moderators. There is no filter for a viewer.
func find(tx *db.Tx, object ref.Ref) (r row, err error) {
	switch x, ok := object.ID(); {
	case object.Kind == SecretKind:
		r, err = tx.One[row]("SELECT "+columns+" FROM share_link WHERE hash = ?", hash(object.Key))
	case object.Kind == LinkKind && ok:
		r, err = tx.One[row]("SELECT "+columns+" FROM share_link WHERE id = ?", x)
	default:
		return r, errGone
	}
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return r, err
}

// Hide closes a link for all other people, or opens it again.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	r, err := find(tx, object)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE share_link SET closed = ? WHERE id = ?", hide, r.ID)
	return err
}

// Remove deletes a link for a moderator.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	r, err := find(tx, object)
	if err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM share_link WHERE id = ?", r.ID)
	return err
}

// Export writes the cards that a person shared.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	list, err := s.Links(ctx, access.Viewer{User: person})
	if err != nil || len(list) == 0 {
		return err
	}
	type card struct {
		Card
		Made time.Time `json:"made"`
	}
	out := make([]card, len(list))
	for i, l := range list {
		out[i] = card{l.Card, l.Made()}
	}
	return f.JSON("links.json", out)
}

// Erase deletes all links of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM share_link WHERE author = ?", person)
	return err
}
