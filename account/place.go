package account

import (
	"context"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Place is a page of a person on another site.
type Place struct {
	URL    string `json:"url"`
	Proved bool   `json:"proved"` // that page links back to the page of the person here, so it is theirs
}

// Name is the address for a reader, as "github.com/kim".
func (p Place) Name() string {
	name := strings.TrimPrefix(p.URL, "https://")
	return strings.TrimSuffix(strings.TrimPrefix(name, "www."), "/")
}

// MaxPlaces is how many pages on other sites a person can show.
const MaxPlaces = 4

const maxPlace = 200

func (s *Service) cleanPlaces(list []string) (out []string, err error) {
	for _, text := range list {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		address, err := s.cleanPlace(text)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, address) {
			out = append(out, address)
		}
	}
	if len(out) > MaxPlaces {
		return nil, errs.Field("links", "you can show at most %d links", MaxPlaces)
	}
	return out, nil
}

// cleanPlace takes only an address that each person can open with https at its usual port, so that nobody can send the server to another service.
func (s *Service) cleanPlace(text string) (string, error) {
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !strings.Contains(strings.Trim(u.Hostname(), "."), ".") || len(text) > maxPlace {
		return "", errs.Field("links", "this is not the address of a page, as https://github.com/kim")
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		return "", errs.Field("links", "this is not the address of a page, as https://github.com/kim")
	}
	u.Host, u.Fragment = strings.ToLower(u.Host), ""
	if u.Path == "" {
		u.Path = "/"
	}
	if here, err := url.Parse(s.opt.URL); err == nil && here.Host == u.Host {
		return "", errs.Field("links", "this page is on this site. Give the address of a page on another site")
	}
	return u.String(), nil
}

var mastodonName = regexp.MustCompile(`^@?(\w(?:[\w.-]*\w)?)@((?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z](?:[a-z0-9-]*[a-z0-9])?)$`)

// cleanMastodon takes a name, as @kim@example.social, or the address of the profile, as https://example.social/@kim.
func cleanMastodon(text string) (string, error) {
	if text = strings.TrimSpace(text); text == "" {
		return "", nil
	}
	if host, name, ok := strings.Cut(strings.TrimPrefix(text, "https://"), "/@"); ok {
		text = strings.TrimSuffix(name, "/") + "@" + host
	}
	at := strings.LastIndexByte(text, '@')
	m := mastodonName.FindStringSubmatch(text[:at+1] + strings.ToLower(text[at+1:]))
	if m == nil || len(text) > maxPlace {
		return "", errs.Field("mastodon", "this is not a name on Mastodon, as @kim@example.social")
	}
	return "@" + m[1] + "@" + m[2], nil
}

// Here returns the address that a page on another site must link to for its proof. It is empty when the server does not look at other sites.
func (s *Service) Here(handle string) string {
	if s.opt.Page == nil || s.opt.URL == "" {
		return ""
	}
	return s.opt.URL + "/@" + handle
}

func places(tx *db.Tx, person id.ID) (out []Place, err error) {
	for row, err := range tx.Rows[struct {
		URL    string
		Proved time.Time
	}]("SELECT url, proved FROM account_place WHERE person = ? ORDER BY place", person) {
		if err != nil {
			return nil, err
		}
		out = append(out, Place{row.URL, !row.Proved.IsZero()})
	}
	return out, nil
}

// setPlaces stores the list of a person. A page that was there before keeps its proof, and a page without a proof gets a new look soon.
func (s *Service) setPlaces(tx *db.Tx, person id.ID, list []string) error {
	type row struct {
		URL    string
		Proved time.Time
		Look   time.Time
		Misses int
	}
	old, err := tx.All[row]("SELECT url, proved, look, misses FROM account_place WHERE person = ?", person)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM account_place WHERE person = ?", person); err != nil {
		return err
	}
	for i, address := range list {
		next := row{URL: address, Look: s.now()}
		if j := slices.IndexFunc(old, func(x row) bool { return x.URL == address }); j >= 0 && !old[j].Proved.IsZero() {
			next = old[j]
		}
		if _, err := tx.Exec("INSERT INTO account_place (person, place, url, proved, look, misses) VALUES (?, ?, ?, ?, ?, ?)", person, i, next.URL, next.Proved, next.Look, next.Misses); err != nil {
			return err
		}
	}
	return nil
}

// Mastodon returns the name of a person on Mastodon, as @kim@example.social, or nothing.
func (s *Service) Mastodon(ctx context.Context, person id.ID) (name string, err error) {
	return name, s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[string]("SELECT mastodon FROM account_user WHERE id = ? AND "+visible, person)
		if len(list) > 0 {
			name = list[0]
		}
		return err
	})
}

const (
	proofAgain = 7 * 24 * time.Hour // the time between two looks at a page with a proof
	proofTries = 3                  // so many looks without a link end a proof, because a site can be down for a day
	proofBatch = 100
)

// Prove looks at the pages that are due, and stores which of them link back to the page of the person here. Options.Page gets them.
func (s *Service) Prove(ctx context.Context) error {
	type due struct {
		Person id.ID
		URL    string
		Proved time.Time
		Misses int
		Handle string
	}
	var list []due
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[due]("SELECT p.person, p.url, p.proved, p.misses, u.handle FROM account_place p JOIN account_user u ON u.id = p.person WHERE p.look <= ? AND "+visible+" ORDER BY p.look, p.person, p.place LIMIT ?", s.now(), proofBatch)
		return err
	})
	if err != nil || len(list) == 0 {
		return err
	}
	var wait sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range list {
		slots <- struct{}{}
		wait.Go(func() {
			defer func() { <-slots }()
			x := &list[i]
			page, err := s.opt.Page(ctx, x.URL)
			if err == nil && linksTo(page, s.Here(x.Handle)) {
				x.Misses = 0
				if x.Proved.IsZero() {
					x.Proved = s.now()
				}
				return
			}
			if x.Misses++; x.Misses >= proofTries {
				x.Proved = time.Time{}
			}
		})
	}
	wait.Wait()
	if ctx.Err() != nil {
		return ctx.Err() // the looks that the end of the server stopped say nothing about the pages
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		for _, x := range list {
			again := proofAgain
			if x.Misses > 0 {
				again = min(proofAgain, time.Hour<<min(2*x.Misses, 16))
			}
			if _, err := tx.Exec("UPDATE account_place SET proved = ?, look = ?, misses = ? WHERE person = ? AND url = ? AND EXISTS (SELECT 1 FROM account_user WHERE id = ? AND handle = ?)", x.Proved, s.now().Add(again), x.Misses, x.Person, x.URL, x.Person, x.Handle); err != nil {
				return err
			}
		}
		return nil
	})
}

// linksTo says whether a page has a link with rel="me" to an address. This is how other networks prove a link too.
func linksTo(page, address string) bool {
	want, err := url.Parse(address)
	if err != nil {
		return false
	}
	z := html.NewTokenizer(strings.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if t.DataAtom != atom.A && t.DataAtom != atom.Link {
				continue
			}
			var rel, href string
			for _, a := range t.Attr {
				switch a.Key {
				case "rel":
					rel = a.Val
				case "href":
					href = a.Val
				}
			}
			if !slices.ContainsFunc(strings.Fields(rel), func(word string) bool { return strings.EqualFold(word, "me") }) {
				continue
			}
			u, err := url.Parse(strings.TrimSpace(href))
			if err == nil && (u.Scheme == "https" || u.Scheme == "http") && strings.EqualFold(u.Host, want.Host) && strings.EqualFold(strings.TrimSuffix(u.Path, "/"), want.Path) {
				return true
			}
		}
	}
}
