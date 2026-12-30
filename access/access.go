// Package access answers one question for all features: who may read this?
//
// Each row that can be shared has three columns: author, aud and aud_id. Viewer.CanRead checks one row, and Viewer.Where makes the same check in SQL for a list. There is no other filter.
package access

import (
	"context"
	"slices"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Level says how far a thing is shared.
type Level uint8

// The levels.
const (
	Private Level = iota // only the author
	Space                // the author and the members of one space
	Public               // everybody
)

// Audience is who may read a thing. The zero value is private.
//
// A space is a group, a channel, a conversation or a list of followers. The followers of a person are the space with the id of that person.
type Audience struct {
	Level Level `db:"aud"`
	Space id.ID `db:"aud_id"`
}

// Everybody is the audience of a public thing.
var Everybody = Audience{Level: Public}

// In returns the audience of a space.
func In(space id.ID) Audience { return Audience{Level: Space, Space: space} }

// Viewer is who asks. The zero value is a visitor with no account.
type Viewer struct {
	User   id.ID
	Spaces []id.ID // all spaces that the viewer belongs to, with the one of their own followers
	Staff  bool    // the viewer works for this installation
	Editor bool    // the viewer sorts the reports of errors in the books. It is true for the staff too

	Session id.ID  // the session on the site, zero for a token and for a visitor
	Lang    string // the language that the person chose, empty when they did not
	Zone    string // the time zone of the person, as Asia/Ho_Chi_Minh, empty when nobody gave it

	Token  bool     // the request came with an API token
	Scopes []string // what the token allows, as "notes:read"
}

// Zone reports whether a time zone has this name. The empty name is right, because a person can have no zone. The name Local is the zone of the server, and no person means that.
func Zone(name string) bool {
	if name == "Local" || len(name) > 64 {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// Location returns the time zone of the person, or UTC.
func (v Viewer) Location() *time.Location {
	if where, err := time.LoadLocation(v.Zone); err == nil {
		return where
	}
	return time.UTC
}

// SignedIn reports whether the viewer has an account.
func (v Viewer) SignedIn() bool { return v.User != 0 }

// Allows reports whether the request may use a scope. A session on the site has all scopes, and a token has only its own.
func (v Viewer) Allows(scope string) bool { return !v.Token || slices.Contains(v.Scopes, scope) }

// Member reports whether the viewer belongs to a space.
func (v Viewer) Member(space id.ID) bool { return space != 0 && slices.Contains(v.Spaces, space) }

// CanRead reports whether the viewer may read a thing of an author.
//
// Staff have no extra right here. A moderator reads a private thing only through a report, and that has its own log.
func (v Viewer) CanRead(author id.ID, a Audience) bool {
	switch {
	case a.Level == Public:
		return true
	case v.User != 0 && v.User == author:
		return true
	case a.Level == Space:
		return v.Member(a.Space)
	}
	return false
}

// Where returns the same rule as SQL, for the columns author, aud and aud_id of a table or its short name. Put the text in the query, and add the arguments at the same position.
func (v Viewer) Where(table string) (sql string, args []any) {
	if table != "" {
		table += "."
	}
	sql = "(" + table + "aud = 2"
	if v.User != 0 {
		sql += " OR " + table + "author = ?"
		args = append(args, v.User)
	}
	if len(v.Spaces) > 0 {
		sql += " OR (" + table + "aud = 1 AND " + table + "aud_id <> 0 AND " + table + "aud_id {{in ids}})"
		args = append(args, db.List(v.Spaces))
	}
	return sql + ")", args
}

// Text is a text with the people who can read it. A feature gives its texts in this form to a search.
type Text struct {
	Ref    ref.Ref
	Author id.ID
	Audience
	Lang  string // empty when the feature does not know it
	Title string // from doc.Mixed, as the body
	Body  string
	At    id.ID // has the time when it came to its readers. No two texts have the same one
}

type viewerKey struct{}

// With returns a context with the viewer.
func With(ctx context.Context, v Viewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, v)
}

// From returns the viewer of a context. With no viewer it returns a visitor, so a forgotten viewer sees only public things.
func From(ctx context.Context) Viewer {
	v, _ := ctx.Value(viewerKey{}).(Viewer)
	return v
}

// Person is what a feature may show about the author of a thing.
type Person struct {
	ID      id.ID  `json:"id"`
	Handle  string `json:"handle"`
	Name    string `json:"name"`
	Picture string `json:"picture,omitzero"` // an address
	Bot     bool   `json:"bot,omitzero"`
	Gone    bool   `json:"gone,omitzero"` // the account was deleted
}

// People is what a feature may ask about people. The package account has it, and a program with its own accounts can write another one.
type People interface {
	// People returns the persons that exist.
	People(ctx context.Context, ids []id.ID) (map[id.ID]Person, error)
	// Handles finds people by handle, for a mention in a text.
	Handles(ctx context.Context, handles []string) (map[string]id.ID, error)
	// Hidden returns the people whom the viewer blocked or muted, and the people who blocked the viewer.
	Hidden(ctx context.Context, viewer id.ID) ([]id.ID, error)
	// Blocks says whether one of two people blocked the other. A reply, a quote and a mention ask this.
	Blocks(ctx context.Context, a, b id.ID) (bool, error)
}

// Action is something that a member does in a space, as "post" or "manage-messages".
type Action string

// Rules says who may do what in a space. The package group has it. Without it, nobody may write in a space.
type Rules interface {
	Can(ctx context.Context, v Viewer, a Action, space id.ID) (bool, error)
}
