// Package ref has the one form of a reference that all parts of learn3 share.
//
// A reference is a kind and a key, as "stmt:math/thm:rank-nullity" or "post:01k3v9q2m7xa4". The feature that owns a kind turns its references into cards with a title and a link.
package ref

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tamnd/learn3/id"
)

// Kind is the kind of a thing, in lower case letters.
type Kind string

// The kinds of content. The key starts with the subject, as "math/A1".
const (
	Volume    Kind = "volume"
	Section   Kind = "section"
	Concept   Kind = "concept"
	Statement Kind = "stmt"
	Exercise  Kind = "exercise"
)

// The kinds of things that people make. The key is an id.
const (
	User    Kind = "user"
	Post    Kind = "post"
	Note    Kind = "note"
	Article Kind = "article"
	Thread  Kind = "thread"
	Comment Kind = "comment"
	Path    Kind = "path"
	Attempt Kind = "attempt"
	// Flashcard is a card for the review. Its name is not Card, because that is the type with a title and a link.
	Flashcard Kind = "card"
	Group     Kind = "group"
	Channel   Kind = "channel"
	Topic     Kind = "topic"
	Message   Kind = "message"
	// Conversation is one between some people, outside of all groups. Its messages have the kind Message too.
	Conversation Kind = "conversation"
	List         Kind = "list"
	// Entry is a note or an article on the shelf of a group.
	Entry Kind = "entry"
	// Meeting is one meeting of a group.
	Meeting Kind = "meeting"
)

// Tag is a free tag. The key is the word.
const Tag Kind = "tag"

const maxKey = 200

// Ref points to one thing. The zero value points to nothing.
type Ref struct {
	Kind Kind
	Key  string
}

// ErrText is the error for text that is not a reference.
var ErrText = errors.New("not a reference")

// Of returns the reference of a thing with an id.
func Of(k Kind, i id.ID) Ref { return Ref{Kind: k, Key: i.String()} }

// IsZero reports whether r points to nothing.
func (r Ref) IsZero() bool { return r == Ref{} }

// String returns "kind:key".
func (r Ref) String() string {
	if r.IsZero() {
		return ""
	}
	return string(r.Kind) + ":" + r.Key
}

// ID returns the id in the key, or false when the key is not an id.
func (r Ref) ID() (id.ID, bool) {
	i, err := id.Parse(r.Key)
	return i, err == nil
}

// Subject returns the subject of a content reference, as "math".
func (r Ref) Subject() string {
	switch r.Kind {
	case Volume, Section, Concept, Statement, Exercise:
		s, _, _ := strings.Cut(r.Key, "/")
		return s
	}
	return ""
}

// Parse reads "kind:key". The key can have more colons.
func Parse(s string) (Ref, error) {
	k, key, ok := strings.Cut(s, ":")
	if !ok || !validKind(k) || !validKey(key) {
		return Ref{}, fmt.Errorf("%w: %q", ErrText, s)
	}
	return Ref{Kind: Kind(k), Key: key}, nil
}

func validKind(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	for _, c := range s {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

func validKey(s string) bool {
	if s == "" || len(s) > maxKey || !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if unicode.IsSpace(c) || !unicode.IsPrint(c) || strings.ContainsRune(`"'<>\`, c) {
			return false
		}
	}
	return true
}

// MarshalText makes a reference a string in JSON.
func (r Ref) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText reads the text form. An empty text is the zero reference.
func (r *Ref) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		*r = Ref{}
		return nil
	}
	v, err := Parse(string(b))
	if err != nil {
		return err
	}
	*r = v
	return nil
}

// Value stores a reference as text. The zero reference is an empty text.
func (r Ref) Value() (driver.Value, error) { return r.String(), nil }

// Scan reads a reference from a text column.
func (r *Ref) Scan(v any) error {
	switch v := v.(type) {
	case nil:
		*r = Ref{}
		return nil
	case string:
		return r.UnmarshalText([]byte(v))
	case []byte:
		return r.UnmarshalText(v)
	}
	return fmt.Errorf("%w: a column of type %T", ErrText, v)
}

// Card is what a page needs to show a reference.
type Card struct {
	Ref      Ref    `json:"ref"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitzero"`
	URL      string `json:"url"`

	// Author wrote the thing, and is zero when nobody did. It is for other features, so it is not in an answer.
	Author id.ID `json:"-"`

	// Helps says that the thing is an answer to somebody, so a reader can say that it helped.
	Helps bool `json:"-"`
}

// Heading is the title when it stands alone. The name of a concept starts with a small letter, because a card puts it into a sentence too.
func (c Card) Heading() string {
	if c.Ref.Kind == Concept {
		return Capital(c.Title)
	}
	return c.Title
}

// Capital gives a text a capital letter at its start. A letter that stands alone, as in "p-adic number", stays small.
func Capital(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	second, _ := utf8.DecodeRuneInString(s[size:])
	if !unicode.IsLower(first) || !unicode.IsLower(second) {
		return s
	}
	return string(unicode.ToUpper(first)) + s[size:]
}

// Lookup turns references into cards for the viewer in the context. A reference that the viewer may not see is absent from the result, as a reference to nothing is.
type Lookup func(ctx context.Context, refs []Ref) (map[Ref]Card, error)
