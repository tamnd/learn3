package blogweb

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/xml"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
)

// Each feed has two files with the same articles.
const (
	atomFile = "atom.xml"
	jsonFile = "feed.json"
)

// A feed has the newest articles with their whole texts. After feedSize bytes, the older ones have only their first words.
const (
	feedLength = 30
	feedSize   = 2 << 20
)

// feedOf is the address of the feed of a person.
func feedOf(handle string) string { return "/@" + url.PathEscape(handle) + "/" + atomFile }

// feedAbout is the address of the feed for a tag or a concept.
func feedAbout(thing ref.Ref) string {
	return "/articles/" + atomFile + "?about=" + url.QueryEscape(thing.String())
}

// feed is a list of articles for a feed reader.
type feed struct {
	Title   string
	Summary string
	Page    string // the address of the same list for people
	Author  *access.Person
	List    []blog.Article

	Site string // the address of the site, for all addresses in the feed
	Self string // the address of the feed
}

// mainFeed shows the newest articles, or the ones with a tag, about a concept or in a series.
func (a *Web) mainFeed(w http.ResponseWriter, r *http.Request) error {
	ctx, q := r.Context(), r.URL.Query()
	d := feed{Title: a.u.Site(), Page: "/articles"}
	var l blog.List
	var err error
	switch about, set := q.Get("about"), q.Get("series"); {
	case set != "":
		x, err := number(set)
		if err != nil {
			return err
		}
		s, err := a.s.Series(ctx, visitor, x)
		if err != nil {
			return err
		}
		d.Title, d.Summary, d.Page, d.Author, l.Articles = s.Title, s.Summary, s.URL, &s.Author, s.Articles
		slices.SortStableFunc(l.Articles, func(x, y blog.Article) int { return y.Published.Compare(x.Published) })
	case about != "":
		thing, err := ref.Parse(about)
		if err != nil {
			return missing()
		}
		var name string
		if t, ok := doc.Tag(thing.Key); ok && thing.Kind == ref.Tag {
			thing, name, d.Page = t, "#"+t.Key, "/tags/"+url.PathEscape(t.Key)
		} else {
			cards, err := a.s.Concepts(ctx, visitor, []ref.Ref{thing})
			if err != nil {
				return err
			}
			if len(cards) == 0 {
				return missing()
			}
			name, d.Page = cards[0].Title, "/articles?about="+url.QueryEscape(thing.String())
		}
		d.Title = name + " · " + d.Title
		if l, err = a.s.About(ctx, visitor, thing, 0); err != nil {
			return err
		}
	default:
		if l, err = a.s.All(ctx, visitor, 0); err != nil {
			return err
		}
	}
	d.List = l.Articles
	return a.send(w, r, d)
}

// personFeed shows the articles of a person.
func (a *Web) personFeed(w http.ResponseWriter, r *http.Request, handle string) error {
	p, err := a.s.Writer(r.Context(), handle)
	if err != nil {
		return err
	}
	l, err := a.s.By(r.Context(), visitor, p.ID, 0)
	if err != nil {
		return err
	}
	return a.send(w, r, feed{Title: cmp.Or(p.Name, p.Handle), Page: "/@" + url.PathEscape(p.Handle), Author: &p, List: l.Articles})
}

// visitor is the viewer of all feeds. A feed reader has no account, and a feed is the same for everybody.
var visitor = access.Viewer{}

// send writes a feed in the form that the end of the address names.
func (a *Web) send(w http.ResponseWriter, r *http.Request, d feed) error {
	d.List = d.List[:min(len(d.List), feedLength)]
	if err := a.s.Whole(r.Context(), d.List); err != nil {
		return err
	}
	d.Site = httpx.Site(r, a.opt.URL)
	d.Self = d.Site + r.URL.RequestURI()
	size := 0
	for i := range d.List {
		x := &d.List[i]
		// The titles of concepts are in the language of the text.
		v := access.Viewer{Lang: x.Lang}
		if !slices.Contains(a.u.Langs(), x.Lang) {
			v.Lang = a.u.Langs()[0]
		}
		if size += len(x.HTML); size > feedSize {
			x.HTML = "<p>" + x.Start + "</p>"
		}
		if err := a.s.Finish(r.Context(), v, doc.View{Word: a.u.WordIn(v.Lang)}, x); err != nil {
			return err
		}
		x.HTML = outside(x.HTML, d.Site, d.Site+x.URL)
	}
	h := w.Header()
	h.Set("Content-Type", "application/atom+xml; charset=utf-8")
	pack := d.atom
	if strings.HasSuffix(r.URL.Path, "/"+jsonFile) {
		h.Set("Content-Type", "application/feed+json; charset=utf-8")
		pack = d.json
	}
	body, err := pack()
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	return nil
}

var inside = regexp.MustCompile(` (?:href|src)="(?:/[^/"]|/"|#)`)

// outside gives the links in HTML the name of the site, because the text is read in another place. The HTML is from the package doc, which writes a quotation mark in a text as an entity.
func outside(html, site, page string) string {
	return inside.ReplaceAllStringFunc(html, func(s string) string {
		name, rest, _ := strings.Cut(s, `"`)
		if rest[0] == '#' {
			return name + `"` + page + rest
		}
		return name + `"` + site + rest
	})
}

// changed is the time of the last change of the text.
func changed(x blog.Article) time.Time {
	if x.Edited.IsZero() {
		return x.Published
	}
	return x.Edited
}

// forever is an address that does not change with the title or the name of the author. A reader knows an article by it.
func (d feed) forever(x blog.Article) string { return d.Site + address(x.ID) }

// tags are the words for an article in a reader.
func tags(x blog.Article) []string {
	t, _ := doc.Parse(x.Text, doc.Page)
	return t.Tags()
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr,omitempty"`
	Href string `xml:"href,attr"`
}

type atomPerson struct {
	Name string `xml:"name"`
	URI  string `xml:"uri"`
}

type atomText struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

type atomTag struct {
	Term string `xml:"term,attr"`
}

type atomEntry struct {
	Lang      string     `xml:"xml:lang,attr"`
	Title     string     `xml:"title"`
	ID        string     `xml:"id"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
	Author    atomPerson `xml:"author"`
	Links     []atomLink `xml:"link"`
	Tags      []atomTag  `xml:"category"`
	Summary   string     `xml:"summary,omitempty"`
	Content   atomText   `xml:"content"`
}

type atomFeed struct {
	XMLName  xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title    string      `xml:"title"`
	Subtitle string      `xml:"subtitle,omitempty"`
	ID       string      `xml:"id"`
	Updated  string      `xml:"updated"`
	Author   *atomPerson `xml:"author"`
	Links    []atomLink  `xml:"link"`
	Entries  []atomEntry `xml:"entry"`
}

func (d feed) person(p access.Person) atomPerson {
	return atomPerson{cmp.Or(p.Name, p.Handle), d.Site + "/@" + url.PathEscape(p.Handle)}
}

// start is the time of an empty feed, which must have one. The first site did not run before it.
var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// atom writes the feed as RFC 4287 says.
func (d feed) atom() ([]byte, error) {
	last := start
	f := atomFeed{Title: d.Title, Subtitle: d.Summary, ID: d.Self, Links: []atomLink{{"self", "application/atom+xml", d.Self}, {"alternate", "text/html", d.Site + d.Page}}}
	if d.Author != nil {
		p := d.person(*d.Author)
		f.Author = &p
	}
	for _, x := range d.List {
		at := changed(x)
		if at.After(last) {
			last = at
		}
		e := atomEntry{Lang: x.Lang, Title: x.Title, ID: d.forever(x), Published: stamp(x.Published), Updated: stamp(at), Author: d.person(x.Author), Summary: x.Summary, Content: atomText{"html", x.HTML}}
		e.Links = append(e.Links, atomLink{"alternate", "text/html", d.Site + x.URL})
		if u := x.Licence.URL(); u != "" {
			e.Links = append(e.Links, atomLink{"license", "", u})
		}
		if x.Canonical != "" {
			e.Links = append(e.Links, atomLink{"canonical", "", x.Canonical})
		}
		for _, t := range tags(x) {
			e.Tags = append(e.Tags, atomTag{t})
		}
		f.Entries = append(f.Entries, e)
	}
	f.Updated = stamp(last)
	b, err := xml.Marshal(f)
	return append([]byte(xml.Header), b...), err
}

type jsonPerson struct {
	Name string `json:"name"`
	URI  string `json:"url"`
}

type jsonItem struct {
	ID        string       `json:"id"`
	URL       string       `json:"url"`
	Title     string       `json:"title"`
	Summary   string       `json:"summary,omitzero"`
	HTML      string       `json:"content_html"`
	Published string       `json:"date_published"`
	Modified  string       `json:"date_modified"`
	Authors   []jsonPerson `json:"authors"`
	Tags      []string     `json:"tags,omitzero"`
	Lang      string       `json:"language"`
}

type jsonFeed struct {
	Version     string       `json:"version"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitzero"`
	Page        string       `json:"home_page_url"`
	Self        string       `json:"feed_url"`
	Authors     []jsonPerson `json:"authors,omitzero"`
	Items       []jsonItem   `json:"items"`
}

// json writes the feed as jsonfeed.org says, version 1.1.
func (d feed) json() ([]byte, error) {
	f := jsonFeed{Version: "https://jsonfeed.org/version/1.1", Title: d.Title, Description: d.Summary, Page: d.Site + d.Page, Self: d.Self}
	if d.Author != nil {
		f.Authors = []jsonPerson{jsonPerson(d.person(*d.Author))}
	}
	for _, x := range d.List {
		f.Items = append(f.Items, jsonItem{ID: d.forever(x), URL: d.Site + x.URL, Title: x.Title, Summary: x.Summary, HTML: x.HTML, Published: stamp(x.Published), Modified: stamp(changed(x)), Authors: []jsonPerson{jsonPerson(d.person(x.Author))}, Tags: tags(x), Lang: x.Lang})
	}
	return json.Marshal(f)
}
