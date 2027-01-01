// Package account has the people: sign up, sign in, sessions, profiles, and who follows, mutes and blocks whom.
//
// Other features know a person only by an id.ID and by the interface access.People, which Service has. The space of the followers of a person has the id of that person, so a text for followers is a text for a space.
package account

import (
	"cmp"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// SignUpMode says who can make an account.
type SignUpMode string

// The modes. Invite is the default, because an open site is full of spam before it has moderators.
const (
	Invite SignUpMode = "invite"
	Open   SignUpMode = "open"
	Closed SignUpMode = "closed"
)

// Mode returns who can make an account.
func (s *Service) Mode() SignUpMode { return s.opt.SignUp }

// Options has the settings. The zero value works.
type Options struct {
	SignUp SignUpMode

	// URL is the address of the site, as https://learn.example. A passkey belongs to it, so without it there are no passkeys. It must not change, because the passkeys of another address do not work.
	URL string

	// Site is the name of the site, which a device shows next to a passkey, and which is in each letter.
	Site string

	// Mail sends the letters with links for the sign-in. It needs URL too, and without one of them nobody can have a mail address here. Give it a mail.Queue, because a sender that waits for a mail server would show by its time whether an address has an account.
	Mail mail.Sender

	// Invites is how many invites a member can make in 30 days, 5 when zero. The staff has no limit.
	Invites int

	// Pace is the speed of the follows of a person, because each follow tells somebody. The default is 20 in a minute, and 40 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	// Spaces returns more spaces of a person, as groups. The spaces of the people whom they follow are always there.
	Spaces func(ctx context.Context, person id.ID) ([]id.ID, error)

	// Page returns the HTML of a page on another site. With it and URL, the links on the page of a person get a proof when the other page links back. outside.Client has one that does not connect to the network of the server.
	Page func(ctx context.Context, address string) (string, error)

	// Pictures keeps the pictures of people. Without it, a person has the first letter of the name.
	Pictures *blob.Pictures

	// Erase deletes a person in all features. The job for people who left calls it, so give it App.Erase.
	Erase func(ctx context.Context, person id.ID) error

	// Math shows the formulas in the text of a profile. Without it, they show their source.
	Math doc.Math

	Now func() time.Time
}

// Service has all actions on people.
type Service struct {
	db    *db.DB
	opt   Options
	html  doc.Renderer
	guard *guard
	slots chan struct{} // each password needs 19 MB of memory for a moment
	cost  uint32        // the memory for one password in KB
	keys  *webauthn.WebAuthn
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.SignUp == "" {
		opt.SignUp = Invite
	}
	if opt.Invites == 0 {
		opt.Invites = 5
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 20, Burst: 40}
	}
	opt.Site = cmp.Or(opt.Site, "learn3")
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	s := &Service{db: d, opt: opt, html: doc.Renderer{Math: opt.Math}, guard: newGuard(opt.Now), slots: make(chan struct{}, 4), cost: argonMemory}
	if opt.URL != "" {
		var err error
		if s.opt.URL, err = CheckURL(opt.URL); err != nil {
			return nil, err
		}
		if s.keys, err = newKeys(s.opt.URL, opt.Site); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Name returns "account".
func (s *Service) Name() string { return "account" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// Role is what a person may do for the installation.
type Role uint8

// The roles.
const (
	Member    Role = iota
	Moderator      // reads reports and acts on them
	Owner          // all of it, and gives roles
	Editor         // sorts the reports of errors in the books. The number is in the database, so it comes after the others
)

var roles = []string{Member: "member", Moderator: "moderator", Owner: "owner", Editor: "editor"}

// staff says that a person with the role works for the installation, as a moderator or an owner.
func (r Role) staff() bool { return r == Moderator || r == Owner }

// edits says that a person with the role sorts the reports of errors in the books.
func (r Role) edits() bool { return r == Editor || r.staff() }

// String returns the word of the role, as "owner".
func (r Role) String() string {
	if int(r) < len(roles) {
		return roles[r]
	}
	return "role " + strconv.Itoa(int(r))
}

// MarshalText writes the word.
func (r Role) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText reads the word.
func (r *Role) UnmarshalText(b []byte) error {
	i := slices.Index(roles, string(b))
	if i < 0 {
		return errs.New(errs.Invalid, "a role is member, editor, moderator or owner")
	}
	*r = Role(i)
	return nil
}

// Profile is what a person shows, together with what the viewer has to do with them.
type Profile struct {
	access.Person
	Bio      string    `json:"bio"`
	HTML     string    `json:"html"`
	Role     Role      `json:"role,omitzero"`
	Approves bool      `json:"approves"` // the person accepts each follower
	Since    time.Time `json:"since"`
	Links    []Place   `json:"links,omitzero"`    // the pages of the person on other sites
	Mastodon string    `json:"mastodon,omitzero"` // as @kim@example.social

	Me        bool `json:"me,omitzero"`
	Follows   bool `json:"follows,omitzero"`    // the viewer follows this person
	Asked     bool `json:"asked,omitzero"`      // the viewer asked to follow
	FollowsMe bool `json:"follows_me,omitzero"` // this person follows the viewer
	Muted     bool `json:"muted,omitzero"`
	Blocked   bool `json:"blocked,omitzero"`
}

type user struct {
	ID       id.ID
	Handle   string
	Name     string
	Bio      string
	HTML     string
	Picture  string
	Lang     string
	Zone     string
	Role     Role
	Approves bool
	Password string
	Made     time.Time
	Leaves   time.Time
	Closed   string // the reason of a moderator
	Mastodon string
}

const userColumns = "id, handle, name, bio, html, picture, lang, zone, role, approves, password, made, leaves, closed, mastodon"

func (s *Service) person(u user) access.Person {
	p := access.Person{ID: u.ID, Handle: u.Handle, Name: u.Name}
	if u.Picture != "" {
		p.Picture = PicturePath + u.Picture
	}
	return p
}

// visible is the filter for people who are here. An account that waits for its end, or that a moderator closed, is hidden.
const visible = "leaves = 0 AND closed = ''"

var handleForm = regexp.MustCompile(`^[a-z0-9_]{3,30}$`)

// reserved has names that look like a part of the site or like its staff.
var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields("about account accounts admin administrator api assets biology blob blog chemistry everybody everyone feed group groups help here learn3 library list lists login look math me mod moderator moderators new nobody note notes owner physics post posts practice ref root search security settings signin signup staff static support system tag tags team today user users") {
		reserved[w] = true
	}
}

func cleanHandle(h string) (string, error) {
	h = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), "@"))
	switch {
	case !handleForm.MatchString(h):
		return "", errs.Field("handle", "a user name has 3 to 30 characters of a to z, 0 to 9 and _")
	case reserved[h]:
		return "", errs.Field("handle", "this user name is reserved")
	}
	return h, nil
}

func cleanName(n string) (string, error) {
	n = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		// Characters that change the direction of the text could make one name look like another.
		if unicode.IsControl(r) && !unicode.IsSpace(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(n, ""))), " ")
	switch c := utf8.RuneCountInString(n); {
	case c == 0:
		return "", errs.Field("name", "the name is empty")
	case c > 60:
		return "", errs.Field("name", "a name has at most 60 characters")
	}
	return n, nil
}

// hiddenHandle is the form of a user name in the table of old names after its account was deleted.
func hiddenHandle(h string) string {
	sum := sha256.Sum256([]byte("learn3 handle " + h))
	return "#" + hex.EncodeToString(sum[:])
}

// free returns an error when somebody has the user name, or had it in the last year.
func (s *Service) free(tx *db.Tx, handle string, person id.ID) error {
	n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM account_user WHERE handle = ? AND id <> ?) + (SELECT COUNT(*) FROM account_handle WHERE handle {{in texts}} AND person <> ? AND until > ?)",
		handle, person, db.List([]string{handle, hiddenHandle(handle)}), person, s.now())
	if err == nil && n > 0 {
		return &errs.Error{Kind: errs.Conflict, Field: "handle", Msg: "somebody has this user name"}
	}
	return err
}

// People returns the persons that exist.
func (s *Service) People(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := make(map[id.ID]access.Person, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		for u, err := range tx.Rows[user]("SELECT "+userColumns+" FROM account_user WHERE id {{in ids}} AND "+visible, db.List(ids)) {
			if err != nil {
				return err
			}
			out[u.ID] = s.person(u)
		}
		return nil
	})
}

// Handles finds people by user name. A name that somebody changed in the last year still leads to them.
func (s *Service) Handles(ctx context.Context, handles []string) (map[string]id.ID, error) {
	out := make(map[string]id.ID, len(handles))
	if len(handles) == 0 {
		return out, nil
	}
	type found struct {
		Handle string
		ID     id.ID
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		list := db.List(handles)
		for f, err := range tx.Rows[found]("SELECT h.handle, u.id FROM account_handle h JOIN account_user u ON u.id = h.person WHERE h.handle {{in texts}} AND h.until > ? AND "+visible+" UNION ALL SELECT handle, id FROM account_user WHERE handle {{in texts}} AND "+visible, list, s.now(), list) {
			if err != nil {
				return err
			}
			out[f.Handle] = f.ID
		}
		return nil
	})
}

// Find returns the id of a person by user name.
func (s *Service) Find(ctx context.Context, handle string) (id.ID, error) {
	handle = strings.ToLower(strings.TrimPrefix(handle, "@"))
	ids, err := s.Handles(ctx, []string{handle})
	if err == nil && ids[handle] == 0 {
		err = errs.New(errs.NotFound, "there is no person with this user name")
	}
	return ids[handle], err
}

// FindAny is Find for the host and for moderators. It finds a person whose account is closed too.
func (s *Service) FindAny(ctx context.Context, handle string) (id.ID, error) {
	u, err := s.byHandle(ctx, strings.ToLower(strings.TrimPrefix(handle, "@")))
	if err == nil && u.ID == 0 {
		err = errs.New(errs.NotFound, "there is no person with this user name")
	}
	return u.ID, err
}

// Kinds returns the kind of a person. In a text, "@kim" is the reference "user:@kim".
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.User} }

// Resolve returns the cards of people, by id or by user name.
func (s *Service) Resolve(ctx context.Context, _ access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	var handles []string
	ids := map[ref.Ref]id.ID{}
	for _, r := range refs {
		if h, ok := strings.CutPrefix(r.Key, "@"); ok {
			handles = append(handles, h)
		} else if i, ok := r.ID(); ok {
			ids[r] = i
		}
	}
	byHandle, err := s.Handles(ctx, handles)
	if err != nil {
		return nil, err
	}
	for h, i := range byHandle {
		ids[ref.Ref{Kind: ref.User, Key: "@" + h}] = i
	}
	list := make([]id.ID, 0, len(ids))
	for _, i := range ids {
		list = append(list, i)
	}
	people, err := s.People(ctx, list)
	if err != nil {
		return nil, err
	}
	out := make(map[ref.Ref]ref.Card, len(ids))
	for r, i := range ids {
		if p, ok := people[i]; ok {
			out[r] = ref.Card{Ref: r, Title: "@" + p.Handle, Subtitle: p.Name, URL: "/@" + p.Handle}
		}
	}
	return out, nil
}

// Edit has the changes of a profile. A nil field stays as it is.
type Edit struct {
	Handle   *string `json:"handle"`
	Name     *string `json:"name"`
	Bio      *string `json:"bio"`
	Lang     *string `json:"lang"`
	Zone     *string `json:"zone"` // the time zone, as Asia/Ho_Chi_Minh. It says when a day begins. An empty one is UTC
	Approves *bool   `json:"approves"`

	Links    *[]string `json:"links"`    // the addresses of the pages of the person on other sites, in the order of the page
	Mastodon *string   `json:"mastodon"` // as @kim@example.social
}

const maxBio = 500

// Edit changes the profile of a person.
func (s *Service) Edit(ctx context.Context, person id.ID, e Edit) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		u, err := tx.One[user]("SELECT "+userColumns+" FROM account_user WHERE id = ?", person)
		if err != nil {
			return err
		}
		if e.Handle != nil {
			h, err := cleanHandle(*e.Handle)
			if err != nil {
				return err
			}
			if h != u.Handle {
				if err := s.rename(tx, u, h); err != nil {
					return err
				}
				u.Handle = h
				if _, err := tx.Exec("UPDATE account_place SET look = ? WHERE person = ?", s.now(), person); err != nil {
					return err
				}
			}
		}
		if e.Name != nil {
			if u.Name, err = cleanName(*e.Name); err != nil {
				return err
			}
		}
		if e.Bio != nil {
			u.Bio = strings.TrimSpace(*e.Bio)
			if utf8.RuneCountInString(u.Bio) > maxBio {
				return errs.Field("bio", "the text has at most %d characters", maxBio)
			}
			d, _ := doc.Parse(u.Bio, doc.Message)
			u.HTML, _ = s.html.Render(d)
		}
		if e.Lang != nil {
			if *e.Lang != "en" && *e.Lang != "vi" {
				return errs.Field("lang", "the language is en or vi")
			}
			u.Lang = *e.Lang
		}
		if e.Zone != nil {
			if u.Zone = strings.TrimSpace(*e.Zone); !access.Zone(u.Zone) {
				return errs.Field("zone", "there is no time zone with this name")
			}
		}
		if e.Approves != nil {
			u.Approves = *e.Approves
			if !u.Approves {
				// Nobody waits any more when each follower is welcome.
				if _, err := tx.Exec("UPDATE account_follow SET accepted = 1 WHERE person = ? AND accepted = 0", person); err != nil {
					return err
				}
			}
		}
		if e.Links != nil {
			list, err := s.cleanPlaces(*e.Links)
			if err != nil {
				return err
			}
			if err := s.setPlaces(tx, person, list); err != nil {
				return err
			}
		}
		if e.Mastodon != nil {
			if u.Mastodon, err = cleanMastodon(*e.Mastodon); err != nil {
				return err
			}
		}
		_, err = tx.Exec("UPDATE account_user SET handle = ?, name = ?, bio = ?, html = ?, lang = ?, zone = ?, approves = ?, mastodon = ? WHERE id = ?",
			u.Handle, u.Name, u.Bio, u.HTML, u.Lang, u.Zone, u.Approves, u.Mastodon, person)
		return err
	})
}

const (
	keepHandle = 365 * 24 * time.Hour
	maxRenames = 3 // in a year, so that nobody collects names
)

func (s *Service) rename(tx *db.Tx, u user, handle string) error {
	if err := s.free(tx, handle, u.ID); err != nil {
		return err
	}
	n, err := tx.One[int]("SELECT COUNT(*) FROM account_handle WHERE person = ? AND until > ?", u.ID, s.now())
	if err != nil {
		return err
	}
	if n >= maxRenames {
		return &errs.Error{Kind: errs.TooMany, Field: "handle", Msg: "you can change the user name three times in a year"}
	}
	if _, err := tx.Exec("DELETE FROM account_handle WHERE handle {{in texts}}", db.List([]string{handle, u.Handle, hiddenHandle(handle)})); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO account_handle (handle, person, until) VALUES (?, ?, ?)", u.Handle, u.ID, s.now().Add(keepHandle))
	return err
}

// Profile returns the profile of a person for a viewer. A person who blocked the viewer does not exist for them.
func (s *Service) Profile(ctx context.Context, viewer id.ID, handle string) (p Profile, err error) {
	person, err := s.Find(ctx, handle)
	if err != nil {
		return p, err
	}
	return s.ProfileOf(ctx, viewer, person)
}

// ProfileOf is Profile for a person whose id is known. The HTML is as it is stored, so give it to doc.Finish.
func (s *Service) ProfileOf(ctx context.Context, viewer, person id.ID) (p Profile, err error) {
	return p, s.db.Read(ctx, func(tx *db.Tx) error {
		u, err := tx.One[user]("SELECT "+userColumns+" FROM account_user WHERE id = ?", person)
		if err != nil {
			return err
		}
		t, err := tie(tx, viewer, person)
		if err != nil {
			return err
		}
		if t.BlocksMe {
			return errs.New(errs.NotFound, "there is no person with this user name")
		}
		p = Profile{Person: s.person(u), Bio: u.Bio, HTML: u.HTML, Role: u.Role, Approves: u.Approves, Since: u.Made, Mastodon: u.Mastodon, Me: viewer == person,
			Follows: t.Follows, Asked: t.Asked, FollowsMe: t.FollowsMe, Muted: t.Muted, Blocked: t.Blocked}
		p.Links, err = places(tx, person)
		return err
	})
}
