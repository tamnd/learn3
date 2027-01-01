package share_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share"
)

type people map[id.ID]access.Person

func (p people) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, x := range ids {
		if one, ok := p[x]; ok {
			out[x] = one
		}
	}
	return out, nil
}

func (people) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }

func (people) Hidden(context.Context, id.ID) ([]id.ID, error) { return nil, nil }

func (people) Blocks(context.Context, id.ID, id.ID) (bool, error) { return false, nil }

var (
	kim, lan, nobody = access.Viewer{User: 1}, access.Viewer{User: 2}, access.Viewer{}
	lines            = ref.Ref{Kind: ref.Section, Key: "math/L1/01-lines"}
)

func sentence(text string) share.Card {
	return share.Card{Kind: share.Sentence, About: lines, Above: "Lines in the plane", Title: text, Under: "1.1 The equation", Tiles: "310", Named: true}
}

func service(t *testing.T, fn func(t *testing.T, d *db.DB, s *share.Service, who people)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ids, err := id.NewSource(0, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		who := people{1: {ID: 1, Handle: "kim", Name: "Kim"}, 2: {ID: 2, Handle: "lan", Name: "Lan"}}
		s, err := share.New(d, share.Options{People: who, IDs: ids, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6}, MayWrite: func(_ context.Context, v access.Viewer) error {
			if v.User == 3 {
				return errs.ErrDenied
			}
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		fn(t, d, s, who)
	}, db.Set{Feature: "share", FS: (*share.Service)(nil).Migrations()})
}

// A link opens one card for everybody until its owner turns it off.
func TestCard(t *testing.T) {
	service(t, func(t *testing.T, d *db.DB, s *share.Service, who people) {
		ctx := t.Context()
		fails := func(err error, kind errs.Kind) {
			t.Helper()
			if err == nil || errs.KindOf(err) != kind {
				t.Errorf("the error is %v, not of the kind %v", err, kind)
			}
		}
		l, err := s.Share(ctx, kim, sentence("A line is an equation."))
		if err != nil || len(l.Secret) < 26 {
			t.Fatal(l, err)
		}
		for _, v := range []access.Viewer{kim, lan, nobody} {
			if got, err := s.Open(ctx, v, l.Secret); err != nil || got.Card != l.Card || got.Author.Name != "Kim" || got.ID != l.ID {
				t.Errorf("%d opens %+v, %v", v.User, got, err)
			}
		}
		var stored string
		if err := d.Read(ctx, func(tx *db.Tx) (err error) {
			stored, err = tx.One[string]("SELECT hash FROM share_link WHERE id = ?", l.ID)
			return err
		}); err != nil || strings.Contains(stored, l.Secret) {
			t.Errorf("the table has %q, %v", stored, err)
		}
		_, err = s.Open(ctx, lan, l.ID.String())
		fails(err, errs.NotFound)
		_, err = s.Share(ctx, nobody, sentence("x"))
		fails(err, errs.SignIn)
		_, err = s.Share(ctx, access.Viewer{User: 3}, sentence("x"))
		fails(err, errs.Denied)
		_, err = s.Share(ctx, kim, sentence(" "))
		fails(err, errs.Invalid)
		_, err = s.Share(ctx, kim, sentence(strings.Repeat("a", share.MaxTitle+1)))
		fails(err, errs.Invalid)
		_, err = s.Share(ctx, kim, share.Card{Kind: "other", Title: "x"})
		fails(err, errs.Invalid)

		second, err := s.Share(ctx, kim, sentence("Two lines meet in one point."))
		if err != nil {
			t.Fatal(err)
		}
		if list, err := s.Links(ctx, kim); err != nil || len(list) != 2 || list[0].ID != second.ID || list[0].Secret != "" {
			t.Errorf("the links are %+v, %v", list, err)
		}
		if list, err := s.Links(ctx, lan); err != nil || len(list) != 0 {
			t.Errorf("another person has %+v, %v", list, err)
		}
		fails(s.Delete(ctx, lan, l.ID), errs.NotFound)
		if err := s.Delete(ctx, kim, l.ID); err != nil {
			t.Fatal(err)
		}
		_, err = s.Open(ctx, kim, l.Secret)
		fails(err, errs.NotFound)

		// The links of a person whose account is closed do not work.
		delete(who, 1)
		_, err = s.Open(ctx, lan, second.Secret)
		fails(err, errs.NotFound)
		if err := d.Write(ctx, func(tx *db.Tx) error { return s.Erase(tx, 1) }); err != nil {
			t.Fatal(err)
		}
		if list, err := s.Links(ctx, kim); err != nil || len(list) != 0 {
			t.Errorf("after the end there are %+v, %v", list, err)
		}
	})
}

// A moderator closes a link for all other people. A report has only the secret, and the case has the id.
func TestCardClosed(t *testing.T) {
	service(t, func(t *testing.T, d *db.DB, s *share.Service, _ people) {
		ctx := t.Context()
		l, err := s.Share(ctx, kim, sentence("A bad word."))
		if err != nil {
			t.Fatal(err)
		}
		secret := ref.Ref{Kind: share.SecretKind, Key: l.Secret}
		if cards, err := s.Resolve(ctx, nobody, []ref.Ref{secret, {Kind: share.SecretKind, Key: "other"}}); err != nil || len(cards) != 1 || cards[secret].URL != share.URL(l.Secret) {
			t.Errorf("the cards are %+v, %v", cards, err)
		}
		card, text, err := s.Copy(ctx, secret)
		if err != nil || card.Author != 1 || card.Ref != ref.Of(share.LinkKind, l.ID) || !strings.Contains(text, "A bad word.") || strings.Contains(card.URL, l.Secret) {
			t.Errorf("the copy is %+v with %q, %v", card, text, err)
		}
		hide := func(on bool) {
			t.Helper()
			if err := d.Write(ctx, func(tx *db.Tx) error { return s.Hide(tx, card.Ref, on) }); err != nil {
				t.Fatal(err)
			}
		}
		hide(true)
		if _, err := s.Open(ctx, lan, l.Secret); errs.KindOf(err) != errs.NotFound {
			t.Errorf("another person gets %v", err)
		}
		if got, err := s.Open(ctx, kim, l.Secret); err != nil || !got.Closed {
			t.Errorf("the author gets %+v, %v", got, err)
		}
		hide(false)
		if _, err := s.Open(ctx, lan, l.Secret); err != nil {
			t.Error(err)
		}
		if err := d.Write(ctx, func(tx *db.Tx) error { return s.Remove(tx, card.Ref) }); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Open(ctx, kim, l.Secret); errs.KindOf(err) != errs.NotFound {
			t.Errorf("after the end the author gets %v", err)
		}
	})
}

// A person has room for a number of links.
func TestCardLimit(t *testing.T) {
	service(t, func(t *testing.T, _ *db.DB, s *share.Service, _ people) {
		for range share.MaxLinks {
			if _, err := s.Share(t.Context(), kim, sentence("x")); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Share(t.Context(), kim, sentence("x")); errs.KindOf(err) != errs.Conflict {
			t.Errorf("one more gives %v", err)
		}
		if _, err := s.Share(t.Context(), lan, sentence("x")); err != nil {
			t.Error(err)
		}
	})
}
