package crosspost

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/outside"
)

// scopes is what this site may do there: read the name of the account, and write posts.
const scopes = "read:accounts write:statuses"

// waits is the time that a person has to allow it.
const waits = 15 * time.Minute

type app struct {
	Client string
	Secret string
}

// app returns this site as a program on a server of Mastodon. At the first time it asks the server for this.
func (s *Service) app(ctx context.Context, host string) (a app, err error) {
	var list []app
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[app]("SELECT client, secret FROM crosspost_app WHERE host = ? AND back = ?", host, s.back())
		return err
	}); err != nil {
		return a, err
	}
	if len(list) > 0 {
		if secret, err := s.seal.open(list[0].Secret, "app "+host); err == nil {
			return app{list[0].Client, secret}, nil
		}
	}
	var x struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
	}
	form := url.Values{"client_name": {s.opt.Site}, "redirect_uris": {s.back()}, "scopes": {scopes}, "website": {s.opt.URL}}
	if err := s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + host + "/api/v1/apps", Form: form}, &x); err != nil {
		return a, err
	}
	if x.ID == "" || x.Secret == "" || len(x.ID)+len(x.Secret) > 1000 {
		return a, errors.New("crosspost: the server of Mastodon gave no key for this site")
	}
	sealed, err := s.seal.close(x.Secret, "app "+host)
	if err != nil {
		return a, err
	}
	return app{x.ID, x.Secret}, s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO crosspost_app (host, back, client, secret) VALUES (?, ?, ?, ?) ON CONFLICT (host) DO UPDATE SET back = excluded.back, client = excluded.client, secret = excluded.secret", host, s.back(), x.ID, sealed)
		return err
	})
}

// forget deletes the key of this site on a server, so that the next person gets a new one.
func (s *Service) forget(ctx context.Context, host string) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM crosspost_app WHERE host = ?", host)
		return err
	})
}

// Begin returns the address on the server of a person where they allow this site to write posts. The server can be a name, an address, or the full name of the person there.
func (s *Service) Begin(ctx context.Context, v access.Viewer, server string) (address, name string, err error) {
	if !v.SignedIn() {
		return "", "", errs.ErrSignIn
	}
	if !s.on {
		return "", "", errOff
	}
	if i := strings.LastIndexByte(server, '@'); i >= 0 && !strings.Contains(server, "/") {
		server = server[i+1:]
	}
	name, ok := host(server)
	if !ok {
		return "", "", errs.Field("server", "this is not the name of a server, as example.social")
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return "", "", err
	}
	a, err := s.app(ctx, name)
	if err != nil {
		return "", "", errs.Field("server", "this server does not answer as Mastodon does. Look at its name, or try it again later")
	}
	state, proof := word(), word()
	sealed, err := s.seal.close(proof, "ask "+hash(state))
	if err != nil {
		return "", "", err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM crosspost_ask WHERE person = ?", v.User); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO crosspost_ask (hash, person, host, proof, ends) VALUES (?, ?, ?, ?, ?)", hash(state), v.User, name, sealed, s.now().Add(waits))
		return err
	})
	sum := sha256.Sum256([]byte(proof))
	q := url.Values{
		"response_type": {"code"}, "client_id": {a.Client}, "redirect_uri": {s.back()}, "scope": {scopes}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}
	return "https://" + name + "/oauth/authorize?" + q.Encode(), name, err
}

func hash(state string) string {
	h := sha256.Sum256([]byte(state))
	return hex.EncodeToString(h[:])
}

var errAgain = errs.New(errs.Invalid, "this did not work. Begin again")

// Finish takes what the server of Mastodon sent back with the person, and keeps the key. It works one time.
func (s *Service) Finish(ctx context.Context, v access.Viewer, state, code string) error {
	if !v.SignedIn() {
		return errs.ErrSignIn
	}
	if !s.on {
		return errOff
	}
	type waiting struct {
		Host  string
		Proof string
		Ends  time.Time
	}
	var list []waiting
	if err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
		if list, err = tx.All[waiting]("SELECT host, proof, ends FROM crosspost_ask WHERE hash = ? AND person = ?", hash(state), v.User); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM crosspost_ask WHERE hash = ? AND person = ?", hash(state), v.User)
		return err
	}); err != nil {
		return err
	}
	if len(list) == 0 || list[0].Ends.Before(s.now()) || code == "" {
		return errAgain
	}
	host := list[0].Host
	proof, err := s.seal.open(list[0].Proof, "ask "+hash(state))
	if err != nil {
		return errAgain
	}
	a, err := s.app(ctx, host)
	if err != nil {
		return errAgain
	}
	var key struct {
		Token string `json:"access_token"`
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {a.Client}, "client_secret": {a.Secret}, "redirect_uri": {s.back()}, "code": {code}, "code_verifier": {proof}, "scope": {scopes}}
	if err := s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + host + "/oauth/token", Form: form}, &key); err != nil || key.Token == "" || len(key.Token) > 2000 {
		if no, ok := errors.AsType[outside.Refusal](err); ok && no.Key() {
			if err := s.forget(ctx, host); err != nil {
				return err
			}
		}
		return errAgain
	}
	var me struct {
		Name string `json:"username"`
	}
	if err := s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + host + "/api/v1/accounts/verify_credentials", Key: key.Token}, &me); err != nil || !nameForm.MatchString(me.Name) {
		return errAgain
	}
	return s.save(ctx, v.User, Account{Network: Mastodon, Host: host, Name: "@" + me.Name + "@" + host}, key.Token)
}

// revoke ends a key on the server of Mastodon.
func (s *Service) revoke(ctx context.Context, host, key string) error {
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	a, err := s.app(ctx, host)
	if err != nil {
		return err
	}
	return s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + host + "/oauth/revoke", Form: url.Values{"client_id": {a.Client}, "client_secret": {a.Secret}, "token": {key}}}, nil)
}

// maxStatus is the length of the text. Each server of Mastodon has at least 500 characters, and a link counts as 23.
const maxStatus = 470

// toMastodon writes a post with the address of the page here. The server there makes the card itself.
func (s *Service) toMastodon(ctx context.Context, a account, key string, post id.ID, t Text) (string, error) {
	form := url.Values{"status": {strings.TrimSpace(short(t.Words, maxStatus) + "\n\n" + t.URL)}}
	if t.Lang != "" {
		form.Set("language", t.Lang)
	}
	var x struct {
		URL string `json:"url"`
	}
	if err := s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + a.Host + "/api/v1/statuses", Key: key, Once: "learn3-" + post.String(), Form: form}, &x); err != nil {
		return "", err
	}
	if !strings.HasPrefix(x.URL, "https://"+a.Host+"/") || len(x.URL) > 1000 {
		return a.URL(), nil
	}
	return x.URL, nil
}
