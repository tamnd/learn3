// Package blog has articles: long texts with a public address, which a person writes as a draft and then publishes.
//
// An article has two texts. The author works on one, and it is private. To publish it makes a copy, and that is what readers see until the next time. So the editor can save as often as it wants.
package blog

import (
	"context"
	"embed"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Options has what the service needs from the program.
type Options struct {
	// People has the authors. It is necessary.
	People access.People

	// Follows returns the people whom a person follows. Without it, Followed has only the articles of the viewer.
	Follows func(ctx context.Context, person id.ID) ([]id.ID, error)

	// Cards gives the title and the address of a reference. Without it, a reference shows its own words.
	Cards ref.Lookup

	// Names returns a reference and the old names of the same thing. Without it, a concept has only one name.
	Names func(ctx context.Context, thing ref.Ref) ([]ref.Ref, error)

	// MayWrite returns an error for a person whom a moderator stopped. Without it, everybody may publish.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Newcomers has the limits for new accounts. Nil is Limits.
	Newcomers *Newcomers

	// Subject is the subject of a label in a text that does not name one, as "math".
	Subject string

	// Math shows the formulas. Without it, they show their source.
	Math doc.Math

	// Pace is the speed of a person. A save uses 1, and to publish uses 5. The default is 60 in a minute, and 120 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Newcomers has the limits for new accounts. The zero value has no limits.
type Newcomers struct {
	Days     int // the age until which an account is new
	Articles int // how many articles a new person can publish in 24 hours
}

// Limits are the numbers when the options have none.
var Limits = Newcomers{Days: 3, Articles: 2}

// Service has all actions on articles.
type Service struct {
	db      *db.DB
	opt     Options
	profile doc.Profile
	html    doc.Renderer
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil {
		return nil, errs.New(errs.Internal, "blog: the options need People")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Newcomers == nil {
		opt.Newcomers = &Limits
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 60, Burst: 120}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{db: d, opt: opt, profile: doc.Page.In(opt.Subject), html: doc.Renderer{Math: opt.Math}}, nil
}

// Name returns "blog".
func (s *Service) Name() string { return "blog" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// State says who sees an article.
type State string

// The states.
const (
	Private   State = "draft"
	Scheduled State = "scheduled" // it is a draft until its time
	Published State = "published"
)

// Licence says what a reader may do with an article.
type Licence string

// The licences.
const (
	Reserved Licence = "" // the reader asks the author
	BY       Licence = "CC-BY-4.0"
	BYSA     Licence = "CC-BY-SA-4.0"
)

// Licences has all of them, the default first.
var Licences = []Licence{Reserved, BY, BYSA}

// URL is the address of the text of the licence. It is empty for Reserved.
func (l Licence) URL() string {
	switch l {
	case BY:
		return "https://creativecommons.org/licenses/by/4.0/"
	case BYSA:
		return "https://creativecommons.org/licenses/by-sa/4.0/"
	}
	return ""
}

// Draft is an article as its author works on it. A list has no Text.
type Draft struct {
	ID        id.ID     `json:"id"`
	State     State     `json:"state"`
	Title     string    `json:"title"`
	Heading   string    `json:"heading"` // the title as HTML, with its formulas
	Summary   string    `json:"summary,omitzero"`
	Text      string    `json:"text,omitzero"`
	Start     string    `json:"start"` // the first words, as HTML
	Lang      string    `json:"lang"`
	Licence   Licence   `json:"licence,omitzero"`
	Canonical string    `json:"canonical,omitzero"`
	About     []ref.Ref `json:"about,omitzero"`
	Origin    id.ID     `json:"translation_of,omitzero"`
	Series    string    `json:"series,omitzero"` // the title of the series
	SeriesID  id.ID     `json:"series_id,omitzero"`
	Slug      string    `json:"slug,omitzero"` // the name in the address. Without it, the first publishing makes one from the title
	Version   int       `json:"version"`       // from 1. Send it back with a save
	Saved     time.Time `json:"saved"`
	Published time.Time `json:"published,omitzero"` // the first time
	Due       time.Time `json:"due,omitzero"`       // when a scheduled article goes out
	Changed   bool      `json:"changed,omitzero"`   // readers do not see the last changes yet
	Hidden    bool      `json:"hidden,omitzero"`    // a moderator hid it
	URL       string    `json:"url,omitzero"`       // the public address, when it has one now
}

// Article is what readers see. A list has no Text and no HTML.
type Article struct {
	ID        id.ID         `json:"id"`
	Author    access.Person `json:"author"`
	URL       string        `json:"url"` // the address on this site
	Slug      string        `json:"slug"`
	Title     string        `json:"title"`
	Heading   string        `json:"heading"` // the title as HTML, with its formulas
	Summary   string        `json:"summary,omitzero"`
	Start     string        `json:"start"` // the first words, as HTML
	Text      string        `json:"text,omitzero"`
	HTML      string        `json:"html,omitzero"`
	Lang      string        `json:"lang"`
	Licence   Licence       `json:"licence,omitzero"`
	Canonical string        `json:"canonical,omitzero"` // where the text was first
	About     []ref.Ref     `json:"about,omitzero"`     // the concepts that it explains
	Published time.Time     `json:"published"`
	Edited    time.Time     `json:"edited,omitzero"` // the last change, when there is one
	Hidden    bool          `json:"hidden,omitzero"` // a moderator hid it, and only the author sees it
	Order     id.ID         `json:"-"`               // the id of the time when it became public. A list is in this order, and Next of a list is one of them

	// Only one article has these, and not a list.
	Corrections  []Correction `json:"corrections,omitzero"`
	Translations []Link       `json:"translations,omitzero"`
	Part         *Part        `json:"part,omitzero"`
}

// Correction says what was wrong in a text that readers saw.
type Correction struct {
	Text string    `json:"text"`
	HTML string    `json:"html"` // with the formulas
	At   time.Time `json:"at"`
}

// Link leads to another article of the same author.
type Link struct {
	Title   string `json:"title"`
	Heading string `json:"heading"` // the title as HTML, with its formulas
	URL     string `json:"url"`
	Lang    string `json:"lang"`
}

// Part is the place of an article in its series. It counts only the articles that the viewer can see.
type Part struct {
	Series string `json:"series"` // the title as HTML
	URL    string `json:"url"`    // the page of the series
	N      int    `json:"n"`      // from 1
	Of     int    `json:"of"`
	Before *Link  `json:"before,omitzero"`
	Next   *Link  `json:"next,omitzero"`
}

// List is a part of a list of articles, the newest first.
type List struct {
	Articles []Article
	Next     id.ID // give it to the next call. It is zero at the end
}

// Drafts is a part of the articles of the viewer, the one that was saved last first.
type Drafts struct {
	Drafts []Draft
	Next   id.ID
}

// fields are what an author writes. The working text and each public one have them.
type fields struct {
	Title     string
	Summary   string
	Body      string
	Lang      string
	Licence   string
	Canonical string
	About     string // references with spaces between them
}

func (f fields) about() (list []ref.Ref) {
	for _, s := range strings.Fields(f.About) {
		if r, err := ref.Parse(s); err == nil {
			list = append(list, r)
		}
	}
	return list
}

type row struct {
	ID     id.ID
	Author id.ID
	access.Audience
	fields
	Slug      string
	Name      string
	Start     string
	Version   int
	Saved     id.ID
	Published id.ID
	Due       time.Time
	Live      bool
	Hidden    bool
	Changed   bool
	Revision  int
	Origin    id.ID
	Series    id.ID
	Part      int

	SeriesTitle string
}

const (
	written = "t.title, t.summary, t.body, t.lang, t.licence, t.canonical, t.about"
	others  = ", t.slug, t.name, t.start, t.version, t.saved, t.published, t.due, t.live, t.hidden, t.changed, t.revision, t.origin, t.series, t.part, COALESCE((SELECT s.title FROM blog_series s WHERE s.id = t.series), '') AS series_title"
	columns = "t.id, t.author, t.aud, t.aud_id, " + written + others
)

func (a row) state() State {
	switch {
	case a.Live:
		return Published
	case !a.Due.IsZero():
		return Scheduled
	}
	return Private
}

func (s *Service) show(a row, handle string) Draft {
	d := Draft{ID: a.ID, State: a.state(), Title: a.Title, Heading: s.heading(a.Title), Summary: a.Summary, Text: a.Body, Start: a.Start, Lang: a.Lang, Licence: Licence(a.Licence), Canonical: a.Canonical, About: a.about(), Origin: a.Origin, Series: a.SeriesTitle, SeriesID: a.Series, Slug: a.Slug, Version: a.Version, Saved: a.Saved.Time(), Due: a.Due, Changed: a.Live && a.Changed, Hidden: a.Hidden}
	if a.Published != 0 {
		d.Published = a.Published.Time()
	}
	if a.Live && handle != "" {
		d.URL = address(handle, a.Name)
	}
	return d
}

func address(handle, name string) string {
	return "/@" + url.PathEscape(handle) + "/" + url.PathEscape(name)
}

// public is an article with the text that readers see.
type public struct {
	ID     id.ID
	Author id.ID
	access.Audience
	Name      string
	Published id.ID
	Hidden    bool
	N         int
	fields
	Heading     string
	HTML        string
	HTMLVersion int `db:"html_v"`
	Start       string
	At          time.Time
}

const (
	revision = "r.n, r.title, r.summary, r.body, r.lang, r.licence, r.canonical, r.about, r.heading, r.html, r.html_v, r.start, r.at"
	// A list needs no text, and a text can be long.
	short    = "r.n, r.title, r.summary, '' AS body, r.lang, r.licence, r.canonical, r.about, r.heading, '' AS html, r.html_v, r.start, r.at"
	selected = "SELECT t.id, t.author, t.aud, t.aud_id, t.name, t.published, t.hidden, "
	joined   = " FROM blog_article t JOIN blog_revision r ON r.article = t.id AND r.n = t.revision WHERE t.live = 1 AND "
)

func (a public) article(author access.Person) Article {
	out := Article{ID: a.ID, Author: author, URL: address(author.Handle, a.Name), Slug: a.Name, Title: a.Title, Heading: a.Heading, Summary: a.Summary, Start: a.Start, Text: a.Body, HTML: a.HTML, Lang: a.Lang, Licence: Licence(a.Licence), Canonical: a.Canonical, About: a.about(), Published: a.Published.Time(), Hidden: a.Hidden, Order: a.Published}
	if a.N > 1 {
		out.Edited = a.At
	}
	return out
}

var (
	errGone   = errs.New(errs.NotFound, "this article does not exist, or you cannot see it")
	errTaken  = errs.Field("slug", "another article or series of yours has this address")
	errSeries = errs.Field("series", "a series has a name with a letter or a number in it")
	errBoth   = errs.New(errs.Conflict, "this article changed on another device. Look at both texts and choose")
)

// The limits of an article, in characters. MaxAbout is a number of concepts.
const (
	MaxText    = 200_000
	MaxTitle   = 200
	MaxSummary = 500
	MaxAbout   = 5

	startLength = 300
	maxURL      = 1000
)

// lines makes all ends of lines the same.
var lines = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "")

func clean(text string) string { return lines.Replace(strings.ToValidUTF8(text, "")) }

// oneLine puts one space between the words.
func oneLine(text string) string { return strings.Join(strings.Fields(clean(text)), " ") }

// limit checks the length of a text.
func limit(field, text string, most int) error {
	if n := utf8.RuneCountInString(text); n > most {
		return errs.Field(field, "this text has at most %d characters, and yours has %d", most, n)
	}
	return nil
}

func (s *Service) parse(body string) *doc.Doc {
	d, _ := doc.Parse(body, s.profile)
	return d
}

// heading returns the title as HTML. It has formulas and no links, because the title itself is a link in a list.
func (s *Service) heading(title string) string {
	d, _ := doc.Parse(title, doc.Line)
	return s.html.Start(d, 4*MaxTitle)
}

// Change has the changes of an article. A field that is nil stays as it is.
type Change struct {
	Version   int        `json:"version"` // the version that the writer started from. A new article has none
	Title     *string    `json:"title"`
	Summary   *string    `json:"summary"` // for lists and for a preview on other sites. Without it, they show the first words
	Text      *string    `json:"text"`
	Slug      *string    `json:"slug"` // the name in the address. It changes at the next publishing, and the old address leads to the new one
	Lang      *string    `json:"lang"` // as "en"
	Licence   *Licence   `json:"licence"`
	Canonical *string    `json:"canonical"`      // the address where the text was first, on another site
	About     *[]ref.Ref `json:"about"`          // the concepts that the article explains
	Origin    *id.ID     `json:"translation_of"` // another article of the same author, or zero
	Series    *string    `json:"series"`         // the title of a series of the author. A new title makes a new series, and the article is the last one in it. Readers see this change at once
}

var aLang = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// apply puts the changes into an article.
func (s *Service) apply(ctx context.Context, a *row, c Change) error {
	if c.Title != nil {
		a.Title = oneLine(*c.Title)
		if err := limit("title", a.Title, MaxTitle); err != nil {
			return err
		}
	}
	if c.Summary != nil {
		a.Summary = oneLine(*c.Summary)
		if err := limit("summary", a.Summary, MaxSummary); err != nil {
			return err
		}
	}
	if c.Text != nil {
		a.Body = clean(*c.Text)
		if err := limit("text", a.Body, MaxText); err != nil {
			return err
		}
		a.Start = s.html.Start(s.parse(a.Body), startLength)
	}
	if c.Slug != nil {
		if a.Slug = doc.Slug(*c.Slug); a.Slug == "" && strings.TrimSpace(*c.Slug) != "" {
			return errs.Field("slug", "an address has letters or numbers in it")
		}
	}
	if c.Lang != nil {
		if a.Lang = *c.Lang; len(a.Lang) > 20 || !aLang.MatchString(a.Lang) {
			return errs.Field("lang", "a language is a short word, as en or vi")
		}
	}
	if c.Licence != nil {
		if !slices.Contains(Licences, *c.Licence) {
			return errs.Field("licence", "the licence is CC-BY-4.0, CC-BY-SA-4.0 or empty")
		}
		a.Licence = string(*c.Licence)
	}
	if c.Canonical != nil {
		a.Canonical = strings.TrimSpace(*c.Canonical)
		if u, err := url.Parse(a.Canonical); a.Canonical != "" && (err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || len(a.Canonical) > maxURL) {
			return errs.Field("canonical", "this is not an address, as https://example.org/my-text")
		}
	}
	if c.Series != nil {
		if a.SeriesTitle = oneLine(*c.Series); a.SeriesTitle != "" && doc.Slug(a.SeriesTitle) == "" {
			return errSeries
		}
		if err := limit("series", a.SeriesTitle, MaxTitle); err != nil {
			return err
		}
	}
	if c.Origin != nil && *c.Origin != a.Origin || c.Lang != nil && a.Origin != 0 {
		if c.Origin != nil {
			a.Origin = *c.Origin
		}
		if err := s.translate(ctx, a); err != nil {
			return err
		}
	}
	if c.About != nil {
		return s.explain(ctx, a, *c.About)
	}
	return nil
}

// explain sets the concepts of an article. One that is there already can have an old name, so only a new one is looked up.
func (s *Service) explain(ctx context.Context, a *row, list []ref.Ref) error {
	had, words := a.about(), []string{}
	var ask []ref.Ref
	for _, r := range list {
		if r.Kind != ref.Concept {
			return errs.Field("about", "an article explains concepts, as concept:math/rank")
		}
		if slices.Contains(words, r.String()) {
			continue
		}
		words = append(words, r.String())
		if !slices.Contains(had, r) {
			ask = append(ask, r)
		}
	}
	if len(words) > MaxAbout {
		return errs.Field("about", "an article explains at most %d concepts", MaxAbout)
	}
	if s.opt.Cards != nil && len(ask) > 0 {
		cards, err := s.opt.Cards(ctx, ask)
		if err != nil {
			return err
		}
		for _, r := range ask {
			if _, ok := cards[r]; !ok {
				return errs.Field("about", "there is no concept with the name %s", r.Key)
			}
		}
	}
	a.About = strings.Join(words, " ")
	return nil
}

// Details is the data of the events article.created, article.edited and article.deleted.
type Details struct {
	Published id.ID `json:"published"` // the time of the first publishing
}

func (s *Service) event(tx *db.Tx, kind string, a row, about []ref.Ref) error {
	return event.Append(tx, event.Event{Kind: kind, Actor: a.Author, Object: ref.Of(ref.Article, a.ID), About: about, Author: a.Author, Audience: a.Audience, At: s.now()}, Details{a.Published})
}
