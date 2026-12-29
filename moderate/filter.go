package moderate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/text/unicode/norm"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Rule is what the filter found in a text. A report by a person has none.
type Rule string

// The rules. The note of the report has the site, or how many times the text is there.
const (
	Linked   Rule = "linked"   // a link to a site on the list
	Repeated Rule = "repeated" // the same text again and again in one day
)

const (
	repeats  = 3  // so many equal texts in one day are too many
	minSame  = 40 // a shorter text without a link can be equal by chance, as "Thank you!"
	maxSites = 2000
	oneDay   = 24 * time.Hour
)

// Subscribe starts the filter. It reads each new public text of the features with a Hider. It takes nothing away: what it finds goes to the queue, and a moderator decides.
func (s *Service) Subscribe(b *event.Bus) {
	var kinds []string
	for k, t := range s.opt.Things {
		if _, ok := t.(Hider); ok && !slices.Contains(s.opt.Closed, k) {
			kinds = append(kinds, string(k)+".created", string(k)+".edited")
		}
	}
	if len(kinds) > 0 {
		b.On("moderate.filter", kinds, s.filter)
	}
}

func (s *Service) filter(ctx context.Context, e event.Event) error {
	// Without a report, the moderators have no right to a text that is not public. An event without a person comes from the work of a moderator, who knows the text.
	things := s.opt.Things[e.Object.Kind]
	if e.Level != access.Public || e.Actor == 0 || things == nil {
		return nil
	}
	staff, err := s.opt.People.Staff(ctx)
	if err != nil || slices.Contains(staff, e.Author) {
		return err
	}
	card, text, err := things.Copy(ctx, e.Object)
	if err != nil {
		if errs.KindOf(err) == errs.NotFound {
			return nil // deleted before the filter came
		}
		return err
	}
	d, _ := doc.Parse(text, doc.Post)
	links := d.Links()
	names := []string{}
	for _, l := range links {
		names = append(names, domains(host(l))...)
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		found, err := s.linked(tx, card.Ref, names)
		if err != nil {
			return err
		}
		// The table gets the text also when a link is wrong with it.
		if n, err := s.repeated(tx, card, text, len(links) > 0, e.At); err != nil {
			return err
		} else if found == nil && n > 0 {
			found = &Said{Rule: Repeated, Note: strconv.Itoa(n)}
		}
		if found == nil {
			return nil
		}
		found.Reason = Spam
		return s.open(tx, card, text, *found, "filter")
	})
}

// linked looks for a site of the list in the text of a thing. A link that a moderator saw in this thing and found correct does not count again.
func (s *Service) linked(tx *db.Tx, object ref.Ref, names []string) (*Said, error) {
	if len(names) == 0 {
		return nil, nil
	}
	sites, err := tx.All[string](`SELECT host FROM moderate_site WHERE host {{in texts}} AND host NOT IN (
		SELECT r.note FROM moderate_case c JOIN moderate_report r ON r.case_id = c.id JOIN moderate_action a ON a.case_id = c.id
		WHERE c.object = ? AND r.person = 0 AND r.rule = ? AND a.kind = 'keep') ORDER BY host LIMIT 1`, db.List(names), object, string(Linked))
	if err != nil || len(sites) == 0 {
		return nil, err
	}
	return &Said{Rule: Linked, Note: sites[0]}, nil
}

// repeated remembers a text for one day and returns how many things have it, or zero when that is not too many. One open case about a person and a text is sufficient, and a text that a moderator found correct does not count again.
func (s *Service) repeated(tx *db.Tx, card ref.Card, text string, link bool, at time.Time) (int, error) {
	since := s.now().Add(-oneDay)
	text = same(text)
	if n := utf8.RuneCountInString(text); n == 0 || n < minSame && !link || at.Before(since) {
		_, err := tx.Exec("DELETE FROM moderate_text WHERE object = ?", card.Ref)
		return 0, err
	}
	sum := sha256.Sum256([]byte(text))
	hash := hex.EncodeToString(sum[:16])
	if _, err := tx.Exec("INSERT INTO moderate_text (object, hash, author, at) VALUES (?, ?, ?, ?) ON CONFLICT (object) DO UPDATE SET hash = excluded.hash, at = excluded.at", card.Ref, hash, card.Author, at); err != nil {
		return 0, err
	}
	n, err := tx.One[int]("SELECT COUNT(*) FROM moderate_text WHERE hash = ? AND at > ?", hash, since)
	if err != nil || n < repeats {
		return 0, err
	}
	known, err := tx.One[int](`SELECT COUNT(*) FROM moderate_text t JOIN moderate_case c ON c.object = t.object WHERE t.hash = ? AND t.at > ? AND (
		c.closed = 0 AND c.author = ? OR EXISTS (SELECT 1 FROM moderate_action a WHERE a.case_id = c.id AND a.kind = 'keep'))`, hash, since, card.Author)
	if err != nil || known > 0 {
		return 0, err
	}
	return n, nil
}

// same makes texts equal that look equal: without spaces and signs that nobody sees, and in small letters.
func same(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKC.String(text))
}

// host returns the name of the site in an address, in the form that a browser uses. A browser is not strict, so url.Parse would miss addresses that work.
func host(address string) string {
	low := strings.ToLower(address)
	if mail, ok := strings.CutPrefix(low, "mailto:"); ok {
		low, _, _ = strings.Cut(mail, "?")
	} else {
		if _, rest, ok := strings.Cut(low, ":"); ok && (strings.HasPrefix(low, "http:") || strings.HasPrefix(low, "https:")) {
			low = rest
		}
		low = strings.TrimLeft(low, `/\`)
		if i := strings.IndexAny(low, `/\?#`); i >= 0 {
			low = low[:i]
		}
	}
	low = low[strings.LastIndexByte(low, '@')+1:]
	if plain, err := url.PathUnescape(low); err == nil {
		low = plain
	}
	if i := strings.LastIndexByte(low, ':'); i >= 0 && strings.Trim(low[i+1:], "0123456789") == "" {
		low = low[:i]
	}
	if ascii, err := idna.Lookup.ToASCII(low); err == nil {
		low = ascii
	}
	return strings.Trim(low, ".")
}

// domains returns a name and the names above it: a.example.com, example.com, com.
func domains(name string) (list []string) {
	for name != "" {
		list = append(list, name)
		_, name, _ = strings.Cut(name, ".")
	}
	return list
}

// Site is a line of the list of sites. The filter finds links to the site and to all names below it.
type Site struct {
	Host      string
	Moderator id.ID // who added it
	At        time.Time
}

// Sites returns the list in the order of the names.
func (s *Service) Sites(ctx context.Context, v access.Viewer) (list []Site, err error) {
	if err := s.staff(v); err != nil {
		return nil, err
	}
	return list, s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[Site]("SELECT host, moderator, at FROM moderate_site ORDER BY host")
		return err
	})
}

// AddSite puts a site on the list. The address can be the name of the site, or a link to one of its pages. It counts for texts that people write or change from now on.
func (s *Service) AddSite(ctx context.Context, v access.Viewer, address string) error {
	if err := s.staff(v); err != nil {
		return err
	}
	name := strings.TrimPrefix(host(strings.TrimSpace(address)), "www.")
	if !strings.Contains(name, ".") || len(name) > 253 || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-_.") != "" {
		return errs.Field("host", "write the address of a site, as example.com")
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM moderate_site")
		if err != nil {
			return err
		}
		if n >= maxSites {
			return errs.Field("host", "the list has at most %d sites", maxSites)
		}
		n, err = tx.One[int]("SELECT COUNT(*) FROM moderate_site WHERE host {{in texts}}", db.List(domains(name)))
		if err != nil {
			return err
		}
		if n > 0 {
			return errs.Field("host", "this site is on the list")
		}
		_, err = tx.Exec("INSERT INTO moderate_site (host, moderator, at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", name, v.User, s.now())
		return err
	})
}

// RemoveSite takes a site from the list. It is not an error when the site is not there.
func (s *Service) RemoveSite(ctx context.Context, v access.Viewer, name string) error {
	if err := s.staff(v); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM moderate_site WHERE host = ?", name)
		return err
	})
}
