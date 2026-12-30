package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed" // the common passwords
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
)

// common has the passwords with 10 characters or more from the 100,000 most used ones, in lower case and in order. The list is from SecLists, which has the MIT licence.
//
//go:embed common.txt
var common string

var commonList = sync.OnceValue(func() []string { return strings.Fields(common) })

const (
	minPassword = 10
	maxPassword = 200
)

func checkPassword(p, handle string) error {
	n := utf8.RuneCountInString(p)
	low := strings.ToLower(p)
	_, known := slices.BinarySearch(commonList(), low)
	switch {
	case n < minPassword:
		return errs.Field("password", "a password has at least %d characters", minPassword)
	case n > maxPassword:
		return errs.Field("password", "a password has at most %d characters", maxPassword)
	case known, low == handle, strings.Count(p, p[:1]) == len(p):
		return errs.Field("password", "this password is easy to guess, choose another one")
	}
	return nil
}

// The cost of Argon2id is the one that OWASP gives as a minimum: 19 MB, 2 rounds, 1 thread.
const (
	argonMemory = 19 * 1024
	argonTime   = 2
)

func (s *Service) argon(ctx context.Context, password string, salt []byte, memory, rounds uint32) ([]byte, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
		return argon2.IDKey([]byte(password), salt, rounds, memory, 1, 32), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // it never fails
	key, err := s.argon(ctx, password, salt, s.cost, argonTime)
	if err != nil {
		return "", err
	}
	b := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=1$%s$%s", s.cost, argonTime, b.EncodeToString(salt), b.EncodeToString(key)), nil
}

// noPassword has the same cost as a real one and fits no password.
const noPassword = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func (s *Service) matches(ctx context.Context, stored, password string) (bool, error) {
	var memory, rounds uint32
	var rest string
	if _, err := fmt.Sscanf(stored, "$argon2id$v=19$m=%d,t=%d,p=1$%s", &memory, &rounds, &rest); err != nil {
		return false, fmt.Errorf("account: read a stored password: %w", err)
	}
	a, b, _ := strings.Cut(rest, "$")
	salt, err := base64.RawStdEncoding.DecodeString(a)
	if err != nil {
		return false, err
	}
	want, err := base64.RawStdEncoding.DecodeString(b)
	if err != nil {
		return false, err
	}
	got, err := s.argon(ctx, password, salt, memory, rounds)
	return subtle.ConstantTimeCompare(got, want) == 1, err
}

// guard counts wrong tries. After some of them it closes the key for a time that doubles with each further one.
type guard struct {
	mu    sync.Mutex
	now   func() time.Time
	tries map[string]*tries
}

type tries struct {
	n     int
	last  time.Time
	until time.Time
}

func newGuard(now func() time.Time) *guard { return &guard{now: now, tries: map[string]*tries{}} }

const (
	guardFirst  = 10 * time.Second
	guardMax    = 15 * time.Minute
	guardForget = time.Hour
	guardSize   = 100_000
)

// limits returns the keys of a try and how many wrong tries each one has free. The pair of person and address has few, so a stranger cannot lock out the owner of an account from another address.
func limits(handle, addr string) map[string]int {
	return map[string]int{"p" + handle + " " + addr: 5, "a" + addr: 30, "h" + handle: 100}
}

func (g *guard) wait(handle, addr string) (w time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k := range limits(handle, addr) {
		if t := g.tries[k]; t != nil {
			w = max(w, t.until.Sub(g.now()))
		}
	}
	return w
}

func (g *guard) wrong(handle, addr string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if len(g.tries) > guardSize {
		for k, t := range g.tries {
			if now.Sub(t.last) > guardForget {
				delete(g.tries, k)
			}
		}
	}
	for k, free := range limits(handle, addr) {
		t := g.tries[k]
		if t == nil || now.Sub(t.last) > guardForget {
			t = &tries{}
			g.tries[k] = t
		}
		t.n++
		t.last = now
		if over := t.n - free; over >= 0 {
			t.until = now.Add(min(guardFirst<<min(over, 10), guardMax))
		}
	}
}

func (g *guard) right(handle, addr string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.tries, "p"+handle+" "+addr)
	delete(g.tries, "h"+handle)
}

// Device is where a person signs in from.
type Device struct {
	Address string // for the limit of tries, and not stored
	Name    string // the browser and the system, for the list of sessions
}

// SignUpReq is what a new person gives.
type SignUpReq struct {
	Handle   string `json:"handle"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Lang     string `json:"lang,omitzero"`
	Invite   string `json:"invite,omitzero"`
	Year     int    `json:"year"` // the year of birth, which is not stored
}

// minAge is the lowest age in years that is enough in all countries of the EU.
const minAge = 16

// SignUp makes an account and signs the person in. The token is the session.
func (s *Service) SignUp(ctx context.Context, r SignUpReq, dev Device) (p access.Person, token string, err error) {
	if s.opt.SignUp == Closed {
		return p, "", errs.New(errs.Off, "this site takes no new accounts")
	}
	if s.opt.SignUp == Invite && r.Invite == "" {
		return p, "", errs.Field("invite", "you need an invite from a member")
	}
	switch year := s.now().Year(); {
	case r.Year < year-130 || r.Year > year:
		return p, "", errs.Field("year", "write the year of your birth with four digits")
	case year-r.Year <= minAge:
		// A year does not say whether the birthday was already, so the person must be old enough on each day of this year.
		return p, "", errs.New(errs.Denied, "you can read everything here without an account. A parent can follow your progress later")
	}
	u, err := s.prepare(ctx, r)
	if err != nil {
		return p, "", err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if s.opt.SignUp == Invite {
			if err := s.useInvite(tx, r.Invite); err != nil {
				return err
			}
		}
		if err := s.insert(tx, u); err != nil {
			return err
		}
		token, err = s.newSession(tx, u.ID, dev)
		return err
	})
	return s.person(u), token, err
}

// prepare checks the fields of a new person and makes the row.
func (s *Service) prepare(ctx context.Context, r SignUpReq) (u user, err error) {
	u = user{ID: s.opt.IDs.Next(), Made: s.now()}
	if u.Handle, err = cleanHandle(r.Handle); err != nil {
		return u, err
	}
	if strings.TrimSpace(r.Name) == "" {
		r.Name = u.Handle
	}
	if u.Name, err = cleanName(r.Name); err != nil {
		return u, err
	}
	if r.Lang == "en" || r.Lang == "vi" { // an empty language means that the browser of the person says it
		u.Lang = r.Lang
	}
	if err := checkPassword(r.Password, u.Handle); err != nil {
		return u, err
	}
	u.Password, err = s.hash(ctx, r.Password)
	return u, err
}

func (s *Service) insert(tx *db.Tx, u user) error {
	if err := s.free(tx, u.Handle, u.ID); err != nil {
		return err
	}
	_, err := tx.Exec("INSERT INTO account_user (id, handle, name, bio, html, picture, lang, role, approves, password, made, leaves, closed) VALUES (?, ?, ?, '', '', '', ?, ?, 0, ?, ?, 0, '')",
		u.ID, u.Handle, u.Name, u.Lang, u.Role, u.Password, u.Made)
	if err != nil {
		return err
	}
	return s.event(tx, "account.created", u.ID, u.ID)
}

// Add makes an account without an invite, for the host. It is how the first owner gets in.
func (s *Service) Add(ctx context.Context, handle, name, password string, role Role) (access.Person, error) {
	u, err := s.prepare(ctx, SignUpReq{Handle: handle, Name: name, Password: password})
	if err != nil {
		return access.Person{}, err
	}
	u.Role = role
	return s.person(u), s.db.Write(ctx, func(tx *db.Tx) error { return s.insert(tx, u) })
}

// SetRole gives a person a role. The caller checks who may do this.
func (s *Service) SetRole(ctx context.Context, person id.ID, role Role) error {
	return s.exec(ctx, "UPDATE account_user SET role = ? WHERE id = ?", role, person)
}

// wrongSignIn is the answer to a wrong name and to a wrong password.
var wrongSignIn = errs.New(errs.SignIn, "the user name or the password is wrong")

// SignIn checks a password and starts a session. A person who left and comes back in time has the account again.
func (s *Service) SignIn(ctx context.Context, handle, password string, dev Device) (token string, err error) {
	u, err := s.enter(ctx, handle, password, dev)
	if err != nil {
		return "", err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		token, err = s.start(tx, u, dev)
		return err
	})
	return token, err
}

// start makes a session for a person who showed who they are.
func (s *Service) start(tx *db.Tx, u user, dev Device) (token string, err error) {
	if u.Closed != "" {
		return "", errs.New(errs.Denied, "a moderator closed this account: %s", u.Closed)
	}
	if !u.Leaves.IsZero() {
		// The job deletes only accounts whose time is over, so one of the two wins.
		n, err := tx.Exec("UPDATE account_user SET leaves = 0 WHERE id = ? AND leaves > ?", u.ID, s.now())
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", wrongSignIn
		}
	}
	return s.newSession(tx, u.ID, dev)
}

// enter returns the person with a name and a password, open or closed.
func (s *Service) enter(ctx context.Context, handle, password string, dev Device) (user, error) {
	handle = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
	if len(handle) > 30 {
		handle = handle[:30]
	}
	if w := s.guard.wait(handle, dev.Address); w > 0 {
		return user{}, errs.Later(w, "too many wrong tries. Wait %s and try again", w.Round(time.Second))
	}
	u, err := s.byHandle(ctx, handle)
	if err != nil {
		return user{}, err
	}
	// The work is the same when the person does not exist, so the time of the answer does not say it.
	stored := u.Password
	if stored == "" {
		stored = noPassword
	}
	ok, err := s.matches(ctx, stored, password)
	if err != nil {
		return user{}, err
	}
	if !ok || u.ID == 0 {
		s.guard.wrong(handle, dev.Address)
		return user{}, wrongSignIn
	}
	s.guard.right(handle, dev.Address)
	return u, nil
}

// byHandle returns an empty user when there is none.
func (s *Service) byHandle(ctx context.Context, handle string) (u user, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[user]("SELECT "+userColumns+" FROM account_user WHERE handle = ?", handle)
		if len(list) > 0 {
			u = list[0]
		}
		return err
	})
	return u, err
}

const (
	keepSession = 60 * 24 * time.Hour // without use
	seenStep    = time.Hour           // how exact the time of the last use is
	maxDevice   = 200
	maxSessions = 50
)

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Service) newSession(tx *db.Tx, person id.ID, dev Device) (string, error) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // it never fails
	token := base64.RawURLEncoding.EncodeToString(b)
	name := strings.ToValidUTF8(dev.Name[:min(len(dev.Name), maxDevice)], "")
	// The oldest sessions end when there are too many.
	if err := endSessions(tx, "person = ? AND id NOT IN (SELECT id FROM account_session WHERE person = ? ORDER BY seen DESC LIMIT ?)", person, person, maxSessions-1); err != nil {
		return "", err
	}
	_, err := tx.Exec("INSERT INTO account_session (id, hash, person, device, made, seen) VALUES (?, ?, ?, ?, ?, ?)",
		s.opt.IDs.Next(), tokenHash(token), person, name, s.now(), s.now())
	return token, err
}

// Session is a browser or a program where a person is signed in.
type Session struct {
	ID     id.ID     `json:"id"`
	Device string    `json:"device"`
	Made   time.Time `json:"made"`
	Seen   time.Time `json:"seen"`
	Here   bool      `json:"here,omitzero" db:"-"` // the session of this request
}

// Open returns what the person of a session token may read. With a wrong or old token it returns an error of the kind SignIn.
func (s *Service) Open(ctx context.Context, token string) (v access.Viewer, err error) {
	type row struct {
		Person  id.ID
		Lang    string
		Zone    string
		Role    Role
		Session id.ID
		Seen    time.Time
	}
	var r row
	err = s.view(ctx, &v, func(tx *db.Tx) error {
		list, err := tx.All[row]("SELECT u.id AS person, u.lang, u.zone, u.role, t.id AS session, t.seen FROM account_session t JOIN account_user u ON u.id = t.person WHERE t.hash = ? AND t.seen > ? AND "+visible, tokenHash(token), s.now().Add(-keepSession))
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return errs.New(errs.SignIn, "sign in again")
		}
		r = list[0]
		v = access.Viewer{User: r.Person, Staff: r.Role.staff(), Editor: r.Role.edits(), Session: r.Session, Lang: r.Lang, Zone: r.Zone}
		v.Spaces, err = circles(tx, r.Person)
		return err
	})
	if err != nil {
		return access.Viewer{}, err
	}
	if s.now().Sub(r.Seen) > seenStep {
		if err := s.exec(ctx, "UPDATE account_session SET seen = ? WHERE id = ?", s.now(), r.Session); err != nil {
			return access.Viewer{}, err
		}
	}
	return v, nil
}

// Sole returns what the only person of a site may read, for a site without a sign-in. With no account it returns an error of the kind NotFound, and with more than one an error of the kind Conflict, because then nobody knows who asks.
func (s *Service) Sole(ctx context.Context) (v access.Viewer, err error) {
	type row struct {
		ID   id.ID
		Lang string
		Zone string
		Role Role
	}
	err = s.view(ctx, &v, func(tx *db.Tx) error {
		list, err := tx.All[row]("SELECT id, lang, zone, role FROM account_user WHERE " + visible + " ORDER BY id LIMIT 2")
		if err != nil {
			return err
		}
		switch len(list) {
		case 0:
			return errs.New(errs.NotFound, "this site has no account")
		case 2:
			return errs.New(errs.Conflict, "this site has accounts of more than one person")
		}
		v = access.Viewer{User: list[0].ID, Staff: list[0].Role.staff(), Editor: list[0].Role.edits(), Lang: list[0].Lang, Zone: list[0].Zone}
		v.Spaces, err = circles(tx, v.User)
		return err
	})
	return v, err
}

// ViewerOf returns what a person may read, for work that no request of the person started, as a letter. It has no session, so it is not for a change in the name of the person. The error has the kind NotFound when the person is not here any more.
func (s *Service) ViewerOf(ctx context.Context, person id.ID) (v access.Viewer, err error) {
	type row struct {
		Lang string
		Zone string
		Role Role
	}
	err = s.view(ctx, &v, func(tx *db.Tx) error {
		list, err := tx.All[row]("SELECT lang, zone, role FROM account_user WHERE id = ? AND "+visible, person)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return errs.New(errs.NotFound, "there is no such person")
		}
		v = access.Viewer{User: person, Staff: list[0].Role.staff(), Editor: list[0].Role.edits(), Lang: list[0].Lang, Zone: list[0].Zone}
		v.Spaces, err = circles(tx, person)
		return err
	})
	return v, err
}

// view runs fn, which fills v, and adds the spaces of the other features. With an error, v is empty.
func (s *Service) view(ctx context.Context, v *access.Viewer, fn func(*db.Tx) error) error {
	err := s.db.Snapshot(ctx, func(ctx context.Context) error {
		if err := s.db.Read(ctx, fn); err != nil || s.opt.Spaces == nil {
			return err
		}
		more, err := s.opt.Spaces(ctx, v.User)
		v.Spaces = append(v.Spaces, more...)
		return err
	})
	if err != nil {
		*v = access.Viewer{}
	}
	return err
}

// SignOut ends the session of a token.
func (s *Service) SignOut(ctx context.Context, token string) error {
	return s.db.Write(ctx, func(tx *db.Tx) error { return endSessions(tx, "hash = ?", tokenHash(token)) })
}

// endSessions deletes sessions and ends their live streams.
func endSessions(tx *db.Tx, where string, args ...any) error {
	list, err := tx.All[id.ID]("DELETE FROM account_session WHERE "+where+" RETURNING id", args...)
	if err != nil {
		return err
	}
	for _, x := range list {
		if err := live.EndSession(tx, x); err != nil {
			return err
		}
	}
	return nil
}

// Sessions returns the sessions of a person, the last used one first.
func (s *Service) Sessions(ctx context.Context, person, here id.ID) (list []Session, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Session]("SELECT id, device, made, seen FROM account_session WHERE person = ? AND seen > ? ORDER BY seen DESC, id DESC", person, s.now().Add(-keepSession))
		return err
	})
	for i := range list {
		list[i].Here = list[i].ID == here
	}
	return list, err
}

// EndSession ends one session of a person.
func (s *Service) EndSession(ctx context.Context, person, session id.ID) error {
	return s.db.Write(ctx, func(tx *db.Tx) error { return endSessions(tx, "id = ? AND person = ?", session, person) })
}

// SetPassword changes the password and ends all other sessions.
func (s *Service) SetPassword(ctx context.Context, person, session id.ID, old, password string, dev Device) error {
	u, err := s.check(ctx, person, old, dev)
	if err != nil {
		return err
	}
	h, err := s.newHash(ctx, u, password)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error { return newPassword(tx, u.ID, h, session) })
}

// check compares the password of a person who is signed in, before a step that a thief of the session must not take.
func (s *Service) check(ctx context.Context, person id.ID, password string, dev Device) (u user, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		u, err = tx.One[user]("SELECT "+userColumns+" FROM account_user WHERE id = ?", person)
		return err
	})
	if err != nil {
		return u, err
	}
	if w := s.guard.wait(u.Handle, dev.Address); w > 0 {
		return u, errs.Later(w, "too many wrong tries. Wait %s and try again", w.Round(time.Second))
	}
	ok, err := s.matches(ctx, u.Password, password)
	if err == nil && !ok {
		s.guard.wrong(u.Handle, dev.Address)
		err = errs.Field("old", "this is not your password")
	}
	return u, err
}

// ResetPassword gives a person a new password, and ends all sessions, tokens and passkeys, because another person may have made them. For the same reason it removes the mail address. It is for the host.
func (s *Service) ResetPassword(ctx context.Context, handle, password string) error {
	u, err := s.byHandle(ctx, handle)
	if err != nil {
		return err
	}
	if u.ID == 0 {
		return errs.New(errs.NotFound, "there is no person with this user name")
	}
	h, err := s.newHash(ctx, u, password)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := newPassword(tx, u.ID, h, 0); err != nil {
			return err
		}
		return forgetAddress(tx, u.ID)
	})
}

// newHash checks a new password of a person and returns what the database keeps of it.
func (s *Service) newHash(ctx context.Context, u user, password string) (string, error) {
	if err := checkPassword(password, u.Handle); err != nil {
		return "", err
	}
	return s.hash(ctx, password)
}

// newPassword stores a password and ends all sessions except one. With no session to keep, the tokens and the passkeys end too.
func newPassword(tx *db.Tx, person id.ID, hash string, keep id.ID) error {
	if _, err := tx.Exec("UPDATE account_user SET password = ? WHERE id = ?", hash, person); err != nil {
		return err
	}
	if keep == 0 {
		for _, table := range []string{"account_token", "account_key"} {
			if _, err := tx.Exec("DELETE FROM "+table+" WHERE person = ?", person); err != nil {
				return err
			}
		}
	}
	return endSessions(tx, "person = ? AND id <> ?", person, keep)
}

func signOutAll(tx *db.Tx, person id.ID) error {
	if _, err := tx.Exec("DELETE FROM account_token WHERE person = ?", person); err != nil {
		return err
	}
	return endSessions(tx, "person = ?", person)
}
