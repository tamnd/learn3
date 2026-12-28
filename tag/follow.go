package tag

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// MaxFollows is how many tags and concepts one person can follow.
const MaxFollows = 200

var (
	errSignIn = errs.New(errs.SignIn, "sign in to follow a tag")
	errNoTag  = errs.New(errs.NotFound, "there is no such tag and no such concept")
)

type follow struct {
	Person id.ID
	Kind   ref.Kind
	Name   string
	Since  time.Time
}

func (f follow) ref() ref.Ref { return ref.Ref{Kind: f.Kind, Key: f.Name} }

func (s *Service) follows(ctx context.Context, person id.ID) (list []follow, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[follow]("SELECT person, kind, name, since FROM tag_follow WHERE person = ? ORDER BY since DESC, name", person)
		return err
	})
	return list, err
}

// cards returns the cards of tags and of concepts that are in the books now.
func (s *Service) cards(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out, err := s.Resolve(ctx, v, slices.DeleteFunc(slices.Clone(refs), func(r ref.Ref) bool { return r.Kind != ref.Tag }))
	refs = slices.DeleteFunc(slices.Clone(refs), func(r ref.Ref) bool { return r.Kind != ref.Concept })
	if err != nil || s.opt.Cards == nil || len(refs) == 0 {
		return out, err
	}
	found, err := s.opt.Cards(access.With(ctx, v), refs)
	for r, c := range found {
		if c.URL != "" {
			out[r] = c
		}
	}
	return out, err
}

// Follow makes the viewer a follower of a free tag or a concept. A program with notifications tells the followers when somebody writes for everybody with this tag. A second call changes nothing.
func (s *Service) Follow(ctx context.Context, v access.Viewer, x ref.Ref) error {
	if !v.SignedIn() {
		return errSignIn
	}
	if x.Kind == ref.Tag {
		t, ok := doc.Tag(x.Key)
		if !ok {
			return errNoTag
		}
		x = t
	}
	found, err := s.cards(ctx, v, []ref.Ref{x})
	if err != nil {
		return err
	}
	c, ok := found[x]
	if !ok {
		return errNoTag
	}
	// The card has the name that the concept has now.
	if has, err := s.Follows(ctx, v, c.Ref); err != nil || has {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM tag_follow WHERE person = ?", v.User)
		if err != nil {
			return err
		}
		if n >= MaxFollows {
			return errs.New(errs.Invalid, "you follow %d tags, and there is no room for more. Take one away first", n)
		}
		_, err = tx.Exec("INSERT INTO tag_follow (person, kind, name, since) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING", v.User, string(c.Ref.Kind), c.Ref.Key, s.opt.Now())
		return err
	})
}

// same returns the rows of the viewer that mean a tag or a concept. A row can have an old name of the concept.
func (s *Service) same(ctx context.Context, v access.Viewer, x ref.Ref) ([]string, error) {
	list, err := s.follows(ctx, v.User)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(f follow) bool { return f.Kind != x.Kind })
	now := x
	names := map[ref.Ref]ref.Card{}
	if x.Kind == ref.Concept {
		refs := []ref.Ref{x}
		for _, f := range list {
			refs = append(refs, f.ref())
		}
		if names, err = s.cards(ctx, v, refs); err != nil {
			return nil, err
		}
		now = cmp.Or(names[x].Ref, x)
	}
	var out []string
	for _, f := range list {
		if f.ref() == x || cmp.Or(names[f.ref()].Ref, f.ref()) == now {
			out = append(out, f.Name)
		}
	}
	return out, nil
}

// Follows says whether the viewer follows a tag or a concept.
func (s *Service) Follows(ctx context.Context, v access.Viewer, x ref.Ref) (bool, error) {
	if !v.SignedIn() {
		return false, nil
	}
	list, err := s.same(ctx, v, x)
	return len(list) > 0, err
}

// Unfollow ends it. For a tag that the viewer does not follow, it does nothing.
func (s *Service) Unfollow(ctx context.Context, v access.Viewer, x ref.Ref) error {
	if !v.SignedIn() {
		return errSignIn
	}
	list, err := s.same(ctx, v, x)
	if err != nil || len(list) == 0 {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM tag_follow WHERE person = ? AND kind = ? AND name {{in texts}}", v.User, string(x.Kind), db.List(list))
		return err
	})
}

// Following returns the tags and the concepts that the viewer follows, by title. A concept that is not in the books any more is not there.
func (s *Service) Following(ctx context.Context, v access.Viewer) ([]ref.Card, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.follows(ctx, v.User)
	if err != nil {
		return nil, err
	}
	refs := make([]ref.Ref, len(list))
	for i, f := range list {
		refs[i] = f.ref()
	}
	found, err := s.cards(ctx, v, refs)
	if err != nil {
		return nil, err
	}
	out := []ref.Card{}
	for _, r := range refs {
		c, ok := found[r]
		if ok && !slices.ContainsFunc(out, func(o ref.Card) bool { return o.Ref == c.Ref }) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b ref.Card) int {
		return cmp.Or(strings.Compare(strings.ToLower(strings.TrimPrefix(a.Title, "#")), strings.ToLower(strings.TrimPrefix(b.Title, "#"))), strings.Compare(a.Ref.Key, b.Ref.Key))
	})
	return out, nil
}

// Followers returns the people who follow one of some tags and concepts. For a concept with old names, a program gives all of them.
func (s *Service) Followers(ctx context.Context, names ...ref.Ref) (list []id.ID, err error) {
	if len(names) == 0 {
		return nil, nil
	}
	where, args := named(names)
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[id.ID]("SELECT DISTINCT u.person FROM tag_follow u WHERE "+where+" ORDER BY u.person", args...)
		return err
	})
	return list, err
}
