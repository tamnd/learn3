package account

import (
	"context"
	"crypto/rand"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Token lets a program act for a person, with the scopes that the person chose.
type Token struct {
	ID     id.ID     `json:"id"`
	Name   string    `json:"name"`
	Scopes []string  `json:"scopes"`
	Made   time.Time `json:"made"`
	Seen   time.Time `json:"seen,omitzero"` // the last use, exact to one hour
	Ends   time.Time `json:"ends"`
}

// TokenPrefix starts each token, so that a program that looks for leaked secrets can find it.
const TokenPrefix = "l3_"

const (
	maxTokens = 50
	maxDays   = 366
)

var scopeForm = regexp.MustCompile(`^[a-z]+:[a-z]+$`)

// NewToken makes a token that works for some days, 366 at most. Only its hash is stored, so this is the only time that the secret is known.
func (s *Service) NewToken(ctx context.Context, person id.ID, name string, scopes []string, days int) (t Token, secret string, err error) {
	if name, err = cleanName(name); err != nil {
		return t, "", err
	}
	if days < 1 || days > maxDays {
		return t, "", errs.Field("days", "a token works for 1 to %d days", maxDays)
	}
	scopes = slices.Compact(slices.Sorted(slices.Values(scopes)))
	if len(scopes) == 0 || len(scopes) > 50 {
		return t, "", errs.Field("scopes", "choose what the token may do")
	}
	for _, scope := range scopes {
		if !scopeForm.MatchString(scope) {
			return t, "", errs.Field("scopes", "%q is not a scope, as notes:read", scope)
		}
	}
	secret = TokenPrefix + rand.Text() + rand.Text()
	t = Token{ID: s.opt.IDs.Next(), Name: name, Scopes: scopes, Made: s.now(), Ends: s.now().AddDate(0, 0, days)}
	return t, secret, s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM account_token WHERE person = ? AND ends > ?", person, s.now())
		if err != nil {
			return err
		}
		if n >= maxTokens {
			return errs.New(errs.TooMany, "you can have %d tokens at most", maxTokens)
		}
		_, err = tx.Exec("INSERT INTO account_token (id, hash, person, name, scopes, made, seen, ends) VALUES (?, ?, ?, ?, ?, ?, 0, ?)",
			t.ID, tokenHash(secret), person, t.Name, strings.Join(scopes, " "), t.Made, t.Ends)
		return err
	})
}

// Tokens returns the tokens of a person that still work.
func (s *Service) Tokens(ctx context.Context, person id.ID) (list []Token, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tokens(tx, person)
		return err
	})
	return slices.DeleteFunc(list, func(t Token) bool { return !t.Ends.After(s.now()) }), err
}

func tokens(tx *db.Tx, person id.ID) ([]Token, error) {
	type row struct {
		ID               id.ID
		Name, Scopes     string
		Made, Seen, Ends time.Time
	}
	rows, err := tx.All[row]("SELECT id, name, scopes, made, seen, ends FROM account_token WHERE person = ? ORDER BY id DESC", person)
	list := make([]Token, len(rows))
	for i, r := range rows {
		list[i] = Token{r.ID, r.Name, strings.Fields(r.Scopes), r.Made, r.Seen, r.Ends}
	}
	return list, err
}

// EndToken takes a token away.
func (s *Service) EndToken(ctx context.Context, person, token id.ID) error {
	return s.exec(ctx, "DELETE FROM account_token WHERE id = ? AND person = ?", token, person)
}

// OpenToken returns what a token may read. The person of a token has no right of the staff through it.
func (s *Service) OpenToken(ctx context.Context, secret string) (v access.Viewer, err error) {
	type row struct {
		Token, Person id.ID
		Lang, Zone    string
		Scopes        string
		Seen          time.Time
	}
	var r row
	err = s.view(ctx, &v, func(tx *db.Tx) error {
		list, err := tx.All[row]("SELECT t.id AS token, u.id AS person, u.lang, u.zone, t.scopes, t.seen FROM account_token t JOIN account_user u ON u.id = t.person WHERE t.hash = ? AND t.ends > ? AND "+visible, tokenHash(secret), s.now())
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return errs.New(errs.SignIn, "this token is wrong or too old")
		}
		r = list[0]
		v = access.Viewer{User: r.Person, Token: true, Scopes: strings.Fields(r.Scopes), Lang: r.Lang, Zone: r.Zone}
		v.Spaces, err = circles(tx, r.Person)
		return err
	})
	if err != nil {
		return access.Viewer{}, err
	}
	if s.now().Sub(r.Seen) > seenStep {
		if err := s.exec(ctx, "UPDATE account_token SET seen = ? WHERE id = ?", s.now(), r.Token); err != nil {
			return access.Viewer{}, err
		}
	}
	return v, nil
}
