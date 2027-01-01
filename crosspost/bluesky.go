package crosspost

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/outside"
)

// Login is what Bluesky needs. The password is an app password, which a person makes in the settings there and can end there at any time.
type Login struct {
	Name     string // as kim.bsky.social
	Password string
	Server   string // empty for the server of Bluesky
}

const blueskyHost = "bsky.social"

// An app password has this form, and the password of the account does not. So nobody can give the password of the account by mistake.
var appPassword = regexp.MustCompile(`^[a-z0-9]{4}(?:-[a-z0-9]{4}){3}$`)

// session is the answer to a sign-in.
type session struct {
	AccessJwt string `json:"accessJwt"`
	DID       string `json:"did"`
	Handle    string `json:"handle"`
}

func (s *Service) session(ctx context.Context, host, name, password string) (x session, err error) {
	err = s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + host + "/xrpc/com.atproto.server.createSession", Value: map[string]string{"identifier": name, "password": password}}, &x)
	if err == nil && (x.AccessJwt == "" || !strings.HasPrefix(x.DID, "did:") || len(x.DID) > 300) {
		err = errors.New("crosspost: the answer to a sign-in has no session")
	}
	return x, err
}

// AddBluesky signs in to Bluesky and keeps the app password.
func (s *Service) AddBluesky(ctx context.Context, v access.Viewer, in Login) error {
	if !v.SignedIn() {
		return errs.ErrSignIn
	}
	if !s.on {
		return errOff
	}
	name := strings.TrimPrefix(lower(in.Name), "@")
	if !hostForm.MatchString(name) || len(name) > 200 {
		return errs.Field("name", "this is not a name on Bluesky, as kim.bsky.social")
	}
	password := lower(in.Password)
	if !appPassword.MatchString(password) {
		return errs.Field("password", "this is not an app password. It has four parts, as abcd-efgh-ijkl-mnop. Do not write the password of your account here")
	}
	server := blueskyHost
	if strings.TrimSpace(in.Server) != "" {
		var ok bool
		if server, ok = host(in.Server); !ok {
			return errs.Field("server", "this is not the name of a server, as example.social")
		}
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	x, err := s.session(ctx, server, name, password)
	if no, ok := errors.AsType[outside.Refusal](err); ok && no.Final() {
		return errs.Field("password", "Bluesky does not know this name with this app password")
	}
	if err != nil {
		return errs.Field("server", "this server does not answer now. Try it again later")
	}
	if handle := lower(x.Handle); hostForm.MatchString(handle) {
		name = handle
	}
	return s.save(ctx, v.User, Account{Network: Bluesky, Host: server, Name: "@" + name}, password)
}

// maxThumb is the largest picture that Bluesky takes for a card.
const maxThumb = 1_000_000

// toBluesky writes a post with a card for the page here, and returns its address.
func (s *Service) toBluesky(ctx context.Context, a account, password string, post id.ID, t Text) (string, error) {
	x, err := s.session(ctx, a.Host, a.Name[1:], password)
	if err != nil {
		return "", err
	}
	card := map[string]any{"uri": t.URL, "title": short(t.Title, 300), "description": short(t.About, 300)}
	if len(t.Picture) > 0 && len(t.Picture) <= maxThumb {
		var up struct {
			Blob any `json:"blob"`
		}
		if err := s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + a.Host + "/xrpc/com.atproto.repo.uploadBlob", Key: x.AccessJwt, Picture: t.Picture}, &up); err != nil {
			return "", err
		}
		if up.Blob != nil {
			card["thumb"] = up.Blob
		}
	}
	const posts = "app.bsky.feed.post"
	record := map[string]any{
		"$type": posts, "text": short(t.Words, 300), "createdAt": post.Time().UTC().Format("2006-01-02T15:04:05.000Z"),
		"embed": map[string]any{"$type": "app.bsky.embed.external", "external": card},
	}
	if t.Lang != "" {
		record["langs"] = []string{t.Lang}
	}
	// The key comes from the id of our row. A second try writes the same record again, and not a second post.
	name := tid(post)
	if err := s.opt.Client.Ask(ctx, outside.Request{Address: "https://" + a.Host + "/xrpc/com.atproto.repo.putRecord", Key: x.AccessJwt, Value: map[string]any{"repo": x.DID, "collection": posts, "rkey": name, "record": record}}, nil); err != nil {
		return "", err
	}
	return "https://bsky.app/profile/" + x.DID + "/post/" + name, nil
}

// tid makes the key of a record from an id: 53 bits for the microseconds and 10 bits that make it different from others of the same time.
func tid(x id.ID) string {
	const letters = "234567abcdefghijklmnopqrstuvwxyz"
	n := uint64(x.Time().UnixNano()/int64(time.Microsecond))&(1<<53-1)<<10 | uint64(x)&(1<<10-1) //nolint:gosec // The bits are what counts.
	var out [13]byte
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = letters[n&31]
		n >>= 5
	}
	return string(out[:])
}
