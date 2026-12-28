package discuss

import (
	"context"
	"net/url"
	"strconv"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// A room is a thread without a question. It has the comments under a thing, as an article, or the talk about one prompt of a text. Nobody opens it: its row comes with the first comment. The room has no title, no text and no audience of its own. The program gives all of this for each viewer, so a person who cannot open the article cannot read its comments.

// The kinds of a room.
const (
	Under  Kind = "comments" // the comments under a thing
	Prompt Kind = "talk"     // the talk about one prompt in a thing
)

// MaxComments is the number of comments in one room, without the replies.
const MaxComments = 5000

// Spot says where a room is.
type Spot struct {
	About ref.Ref `json:"about"`
	N     int     `json:"n,omitzero"` // the number of the prompt, from 1. It is zero for the comments under the thing
}

// URL returns the address of the page with the comments.
func (s Spot) URL() string {
	address := "/talk?about=" + url.QueryEscape(s.About.String())
	if s.N != 0 {
		address += "&n=" + strconv.Itoa(s.N)
	}
	return address
}

func (s Spot) kind() Kind {
	if s.N == 0 {
		return Under
	}
	return Prompt
}

// Place is what the program knows about a spot.
type Place struct {
	Card     ref.Card        // the thing. Its author can close the comments under it, and delete each of them
	Title    string          // the title of the thing or the words of the prompt, without marks
	HTML     string          // the prompt
	Names    []ref.Ref       // all names of the thing, the old ones too. It can be empty
	Audience access.Audience // who can read the thing, for the events
	Quiet    bool            // the viewer can read the comments, and cannot write one
}

type keyKey struct{}

// WithKey returns a context with the secret of a link. Options.Places can open a thing with it that the viewer cannot open without it, as a shared note.
func WithKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, keyKey{}, key)
}

// Key returns the secret from WithKey, or nothing.
func Key(ctx context.Context) string {
	key, _ := ctx.Value(keyKey{}).(string)
	return key
}

var (
	errNoRoom = errs.New(errs.NotFound, "there is nothing to talk about here, or you cannot see it")
	errClosed = errs.New(errs.Denied, "the comments here are closed")
)

// places returns the spots that the viewer can see.
func (s *Service) places(ctx context.Context, v access.Viewer, spots []Spot) (map[Spot]Place, error) {
	if s.opt.Places == nil || len(spots) == 0 {
		return nil, nil
	}
	return s.opt.Places(access.With(ctx, v), spots)
}

// enter fills what the program knows about a room. It returns an error when the viewer cannot see the thing.
func (s *Service) enter(ctx context.Context, v access.Viewer, t *thread) (Place, error) {
	spot := Spot{t.About, t.Place}
	found, err := s.places(ctx, v, []Spot{spot})
	if err != nil {
		return Place{}, err
	}
	p, ok := found[spot]
	if !ok {
		return p, errNoRoom
	}
	t.fill(p)
	return p, nil
}

func (t *thread) fill(p Place) {
	t.Title, t.HTML, t.Audience, t.owner, t.card, t.quiet = p.Title, p.HTML, p.Audience, p.Card.Author, &p.Card, p.Quiet
}

// room returns the room of a spot. Its id is zero before the first comment.
func (s *Service) room(ctx context.Context, v access.Viewer, spot Spot) (thread, error) {
	t := thread{Kind: spot.kind(), About: spot.About, Place: spot.N}
	p, err := s.enter(ctx, v, &t)
	if err != nil {
		return thread{}, err
	}
	names := append([]ref.Ref{spot.About, p.Card.Ref}, p.Names...)
	var list []thread
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.kind = ? AND t.about <> '' AND t.about {{in texts}} AND t.place = ? ORDER BY t.id LIMIT 1", t.Kind, db.List(words(names)), t.Place)
		return err
	})
	switch {
	case err != nil:
		return thread{}, err
	case len(list) > 0:
		t = list[0]
		t.fill(p)
	case !p.Card.Ref.IsZero():
		t.About = p.Card.Ref // the current name
	}
	return t, nil
}

// open writes the row of a room, when nobody did it before.
func (s *Service) open(tx *db.Tx, t *thread) error {
	if t.ID != 0 {
		return nil
	}
	x := s.opt.IDs.Next()
	if _, err := tx.Exec("INSERT INTO discuss_thread (id, author, aud, aud_id, kind, about, place, closed, title, body, tried, html, tried_html, html_v, lang, marked, answers, active, version, edited, hidden, deleted) VALUES (?, 0, ?, ?, ?, ?, ?, 0, '', '', '', '', '', 0, '', 0, 0, ?, 1, 0, 0, 0) ON CONFLICT DO NOTHING",
		x, t.Level, t.Space, t.Kind, t.About, t.Place, x); err != nil {
		return err
	}
	var err error
	t.ID, err = tx.One[id.ID]("SELECT id FROM discuss_thread WHERE kind = ? AND about <> '' AND about = ? AND place = ?", t.Kind, t.About, t.Place)
	return err
}

// Room returns the comments of a spot, the oldest one first, in pages. A spot without comments has an empty page.
func (s *Service) Room(ctx context.Context, v access.Viewer, spot Spot, page int) (Talk, error) {
	t, err := s.room(ctx, v, spot)
	if err != nil {
		return Talk{}, err
	}
	return s.talk(ctx, v, t, page)
}

// SayIn publishes a comment or a reply in a room.
func (s *Service) SayIn(ctx context.Context, v access.Viewer, spot Spot, n Say) (Comment, error) {
	if err := s.mayWrite(ctx, v); err != nil {
		return Comment{}, err
	}
	t, err := s.room(ctx, v, spot)
	if err != nil {
		return Comment{}, err
	}
	return s.say(ctx, v, t, n)
}

// Close closes the comments under a thing, or opens them again. Only the author of the thing can do it. The comments that are there stay.
func (s *Service) Close(ctx context.Context, v access.Viewer, spot Spot, closed bool) error {
	t, err := s.room(ctx, v, spot)
	if err != nil {
		return err
	}
	if !t.mine(v) {
		return errs.New(errs.Denied, "only the author of the text can close the comments under it")
	}
	if t.Closed == closed {
		return nil
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := s.open(tx, &t); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE discuss_thread SET closed = ? WHERE id = ?", closed, t.ID)
		return err
	})
}

// mine says that the viewer is the author of the thing that a room is under.
func (t thread) mine(v access.Viewer) bool {
	return t.Kind == Under && v.SignedIn() && t.owner == v.User
}

// Counts returns the number of comments and replies for the prompts of a thing. The caller gives all names of the thing, and must check that the viewer can see it.
func (s *Service) Counts(ctx context.Context, names []ref.Ref) (map[int]int, error) {
	type row struct{ Place, N int }
	var list []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[row]("SELECT t.place, COUNT(*) AS n FROM discuss_thread t JOIN discuss_comment c ON c.thread = t.id WHERE t.kind = ? AND t.about <> '' AND t.about {{in texts}} AND c.deleted = 0 AND c.hidden = 0 GROUP BY t.place", Prompt, db.List(words(names)))
		return err
	})
	out := make(map[int]int, len(list))
	for _, r := range list {
		out[r.Place] = r.N
	}
	return out, err
}

// enterAll fills many rooms for a list, and leaves out the ones that the viewer cannot see.
func (s *Service) enterAll(ctx context.Context, v access.Viewer, list []thread) ([]thread, error) {
	spots := make([]Spot, len(list))
	for i, t := range list {
		spots[i] = Spot{t.About, t.Place}
	}
	found, err := s.places(ctx, v, spots)
	out := list[:0]
	for i, t := range list {
		if p, ok := found[spots[i]]; ok {
			t.fill(p)
			out = append(out, t)
		}
	}
	return out, err
}
