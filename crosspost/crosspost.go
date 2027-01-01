// Package crosspost sends a post of a person to their accounts on Bluesky and Mastodon, when they ask for it.
//
// A person allows it once for each network. The key for the other account is encrypted with the key of the server, which is not in the database. Each post asks again, so nothing goes out by itself. What goes out is what a visitor of the site can read: the text, and a link to the page here.
package crosspost

import (
	"context"
	"embed"
	"io/fs"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/outside"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Network is the place of an account.
type Network string

// The networks that take posts from a server.
const (
	Bluesky  Network = "bluesky"
	Mastodon Network = "mastodon"
)

// Title is the name for people.
func (n Network) Title() string {
	if n == Bluesky {
		return "Bluesky"
	}
	return "Mastodon"
}

// Networks returns all networks.
func Networks() []Network { return []Network{Bluesky, Mastodon} }

// Problem says why something did not work.
type Problem string

// The problems of an account and of a post.
const (
	Key     Problem = "key"     // the network does not take the key any more, so the person must allow it again
	Refused Problem = "refused" // the network does not want this post
	Down    Problem = "down"    // the network did not answer for a day
)

// Account is the account of a person on another network.
type Account struct {
	Network Network   `json:"network"`
	Host    string    `json:"host"` // the server that has the account
	Name    string    `json:"name"` // as @kim.bsky.social or @kim@example.social
	Made    time.Time `json:"made"`
	Problem Problem   `json:"problem,omitzero"`
}

// URL is the page of the account.
func (a Account) URL() string {
	if a.Network == Bluesky {
		return "https://bsky.app/profile/" + a.Name[1:]
	}
	name, _, _ := strings.Cut(a.Name[1:], "@")
	return "https://" + a.Host + "/@" + name
}

// Text is a thing as a visitor sees it.
type Text struct {
	Words   string // the text of the person, without marks
	URL     string // the full address of the page here
	Title   string // of the page, for the card below the post
	About   string // one more line for the card, or empty
	Picture []byte // a PNG for the card, or empty
	Lang    string // as "en"
}

// Sent is a thing that went to another network, or that waits for it.
type Sent struct {
	ID      id.ID   `json:"id"`
	Network Network `json:"network"`
	Thing   ref.Ref `json:"thing"`
	URL     string  `json:"url,omitzero"` // of the post there, empty while it waits and when it did not work
	Problem Problem `json:"problem,omitzero"`
}

// Made is the time when the person sent it.
func (s Sent) Made() time.Time { return s.ID.Time() }

// Options has what the service needs from the program.
type Options struct {
	// Key has the 32 bytes that encrypt the keys of the other accounts. Keep it out of the database and out of its backups.
	//
	// Without Key, URL or Client the service is off, see On.
	Key []byte

	// Site is the name that a server of Mastodon shows to the person, and it is necessary when the service is on. URL is the address of the site.
	Site, URL string

	// Back is the page to which a server of Mastodon sends a person back, as "/settings/networks/mastodon/back". It is necessary when the service is on.
	Back string

	// Client makes the requests.
	Client *outside.Client

	// Text returns a thing as a visitor sees it, and false when a visitor cannot open it. It is necessary when the service is on.
	Text func(ctx context.Context, thing ref.Ref) (Text, bool, error)

	// IDs makes the ids. All features of one app share it. It is necessary.
	IDs *id.Source

	Pace *pace.Limiter
	Now  func() time.Time
}

// Service keeps the accounts and sends the posts.
type Service struct {
	db   *db.DB
	opt  Options
	on   bool
	seal seal // only when the service is on
}

// New makes the service.
func New(d *db.DB, opt Options) (*Service, error) {
	s := &Service{db: d, on: len(opt.Key) > 0 && opt.URL != "" && opt.Client != nil}
	if opt.IDs == nil || s.on && (opt.Site == "" || opt.Back == "" || opt.Text == nil) {
		return nil, errs.New(errs.Internal, "crosspost: the options need IDs, and Site, Back and Text when the service is on")
	}
	if s.on {
		var err error
		if s.seal, err = newSeal(opt.Key); err != nil {
			return nil, err
		}
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 3, Burst: 10}
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	s.opt = opt
	return s, nil
}

// On reports whether the service can send posts. A service that is off still has its tables, so that the site can export and delete what it has about a person, and a later address of the site needs no migration.
func (s *Service) On() bool { return s.on }

var errOff = errs.New(errs.Off, "this site does not post to other networks")

// Name returns "crosspost".
func (s *Service) Name() string { return "crosspost" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// Jobs returns the work that deletes old lines, and the one that sends the posts when the service is on.
func (s *Service) Jobs() []job.Job {
	list := []job.Job{{Name: "crosspost.clean", When: job.Daily(3, 50), Run: s.clean}}
	if s.on {
		list = append(list, job.Job{Name: "crosspost.send", When: job.Every(time.Minute), Run: s.Deliver})
	}
	return list
}

// keep is how long the list of a person has a post.
const keep = 90 * 24 * time.Hour

func (s *Service) clean(ctx context.Context) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM crosspost_ask WHERE ends < ?", s.now()); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM crosspost_post WHERE id < ? AND look = 0", id.At(s.now().Add(-keep)))
		return err
	})
}

// Accounts returns the accounts of the viewer on other networks.
func (s *Service) Accounts(ctx context.Context, v access.Viewer) (list []Account, err error) {
	if !v.SignedIn() {
		return nil, errs.ErrSignIn
	}
	return list, s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Account]("SELECT network, host, name, made, problem FROM crosspost_account WHERE person = ? ORDER BY network", v.User)
		return err
	})
}

// save keeps an account. There is one for each network, so a new one takes the place of the old one.
func (s *Service) save(ctx context.Context, person id.ID, a Account, secret string) error {
	secret, err := s.seal.close(secret, box(person, a.Network, a.Host))
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO crosspost_account (person, network, host, name, secret, made) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (person, network) DO UPDATE SET host = excluded.host, name = excluded.name, secret = excluded.secret, made = excluded.made, problem = ''",
			person, a.Network, a.Host, a.Name, secret, s.now())
		return err
	})
}

// box names the place of a key, so that nobody can move a key from one row to another.
func box(person id.ID, n Network, host string) string {
	return "account " + person.String() + " " + string(n) + " " + host
}

type account struct {
	Account
	Secret string
}

func find(tx *db.Tx, person id.ID, n Network) (a account, ok bool, err error) {
	list, err := tx.All[account]("SELECT network, host, name, made, problem, secret FROM crosspost_account WHERE person = ? AND network = ?", person, n)
	if err != nil || len(list) == 0 {
		return a, false, err
	}
	return list[0], true, nil
}

// Remove forgets the key of an account, and the posts that wait for it. It works also when the other network does not answer.
func (s *Service) Remove(ctx context.Context, v access.Viewer, n Network) error {
	if !v.SignedIn() {
		return errs.ErrSignIn
	}
	var a account
	err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
		var ok bool
		if a, ok, err = find(tx, v.User, n); err != nil {
			return err
		}
		if !ok {
			return errs.New(errs.NotFound, "you have no account of this network here")
		}
		if _, err := tx.Exec("DELETE FROM crosspost_post WHERE person = ? AND network = ? AND look <> 0", v.User, n); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM crosspost_account WHERE person = ? AND network = ?", v.User, n)
		return err
	})
	if err == nil && n == Mastodon && s.on {
		if key, err := s.seal.open(a.Secret, box(v.User, n, a.Host)); err == nil {
			_ = s.revoke(ctx, a.Host, key) // The key is gone here in any case, and the person can end it there too.
		}
	}
	return err
}

// Send puts a thing into the queue for some networks of the viewer.
func (s *Service) Send(ctx context.Context, v access.Viewer, thing ref.Ref, to []Network) error {
	if !v.SignedIn() {
		return errs.ErrSignIn
	}
	if !s.on {
		return errOff
	}
	to = slices.Compact(slices.Sorted(slices.Values(to)))
	return s.db.Write(ctx, func(tx *db.Tx) error {
		for _, n := range to {
			if _, ok, err := find(tx, v.User, n); err != nil {
				return err
			} else if !ok {
				return errs.New(errs.NotFound, "you have no account of this network here")
			}
			if _, err := tx.Exec("INSERT INTO crosspost_post (id, person, network, thing, look) VALUES (?, ?, ?, ?, ?)", s.opt.IDs.Next(), v.User, n, thing.String(), s.now()); err != nil {
				return err
			}
		}
		return nil
	})
}

// Sent returns the last posts of the viewer that went to other networks, the newest first.
func (s *Service) Sent(ctx context.Context, v access.Viewer) ([]Sent, error) {
	if !v.SignedIn() {
		return nil, errs.ErrSignIn
	}
	return s.sent(ctx, v.User, 20)
}

func (s *Service) sent(ctx context.Context, person id.ID, most int) (out []Sent, err error) {
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[struct {
			ID      id.ID
			Network Network
			Thing   string
			URL     string
			Problem Problem
		}]("SELECT id, network, thing, url, problem FROM crosspost_post WHERE person = ? ORDER BY id DESC LIMIT ?", person, most) {
			if err != nil {
				return err
			}
			thing, err := ref.Parse(r.Thing)
			if err != nil {
				return err
			}
			out = append(out, Sent{r.ID, r.Network, thing, r.URL, r.Problem})
		}
		return nil
	})
}

// Export writes the accounts, without their keys, and the posts.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	var out struct {
		Accounts []Account `json:"accounts"`
		Posts    []Sent    `json:"posts"`
	}
	var err error
	if out.Accounts, err = s.Accounts(ctx, access.Viewer{User: person}); err != nil {
		return err
	}
	if out.Posts, err = s.sent(ctx, person, 100_000); err != nil || len(out.Accounts)+len(out.Posts) == 0 {
		return err
	}
	return f.JSON("networks.json", out)
}

// Erase deletes all that the service knows about a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, table := range []string{"account", "ask", "post"} {
		if _, err := tx.Exec("DELETE FROM crosspost_"+table+" WHERE person = ?", person); err != nil {
			return err
		}
	}
	return nil
}

// host takes the name of a server from a name or an address. It must be a name of the public internet at the usual port.
func host(text string) (string, bool) {
	u, err := url.Parse(text)
	if err != nil || u.Scheme == "" || u.Host == "" {
		u = &url.URL{Host: text}
	}
	name := lower(u.Host)
	return name, len(name) <= 200 && hostForm.MatchString(name)
}

// back is the full address of Options.Back.
func (s *Service) back() string { return s.opt.URL + s.opt.Back }
