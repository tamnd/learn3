package shareweb

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share"
	"github.com/tamnd/learn3/ui"
)

// EmbedPage is the start of the addresses that another site can show in a frame. OEmbedPage describes such a frame for a program that has only the plain link, as https://oembed.com says.
const (
	EmbedPage  = "/embed/"
	OEmbedPage = "/oembed"
)

// The size of a frame in pixels. It can be narrower, down to the smallest width.
const (
	frameWidth, frameHeight = 560, 200
	frameLeast              = 260
)

// framed has the kinds of things that another site can show in a frame.
var framed = []ref.Kind{ref.Volume, ref.Section, ref.Concept, ref.Statement, ref.Exercise, ref.Path}

// OEmbed returns the address that describes the frame for a page with a thing of this kind, or nothing when it has none. The site and the page make the address of the page.
func OEmbed(site, page string, kind ref.Kind) string {
	if kind != share.SecretKind && !slices.Contains(framed, kind) {
		return ""
	}
	return site + OEmbedPage + "?format=json&url=" + url.QueryEscape(site+page)
}

func (a *Web) embedRoutes(m *httpx.Mux) {
	m.Page("GET "+EmbedPage+"{kind}/{key...}", a.embedThing)
	m.Page("GET "+OEmbedPage, a.oembed)
	if a.opt.Own != nil {
		m.Page("GET "+EmbedPage+"s/{secret}", a.embedCard)
	}
}

// frame is what stands in a frame. Nothing in it is about the person who looks at it.
type frame struct {
	Gone  bool // the thing is not there, or not for visitors
	Cover *ui.Cover
	Above string
	Title string
	Under string
	Tiles string
	Facts string
	By    string // the name of the person who shared a card, or empty
	URL   string // of the page on the site
	src   string // of the frame itself
}

// source returns the address of the frame of a thing.
func source(thing ref.Ref) string {
	kind, key, _ := strings.Cut(thing.String(), ":")
	return EmbedPage + kind + "/" + key
}

// visitor returns the request of a person without an account, in the language that the address asks for.
func (a *Web) visitor(r *http.Request) *http.Request {
	lang := r.URL.Query().Get("lang")
	if !slices.Contains(a.langs, lang) {
		lang = viewer(r).Lang
	}
	return r.WithContext(access.With(r.Context(), access.Viewer{Lang: lang}))
}

// thingFrame is the frame of a thing that is on the site for everybody.
func (a *Web) thingFrame(r *http.Request, thing ref.Ref) (f frame, err error) {
	if !slices.Contains(framed, thing.Kind) {
		return f, errs.ErrNotFound
	}
	picture, ok, err := a.opt.Poster(r, thing)
	if err != nil {
		return f, err
	}
	cards, err := a.opt.Cards(r.Context(), []ref.Ref{thing})
	if err != nil {
		return f, err
	}
	card, found := cards[thing]
	if !ok || !found {
		return f, errs.ErrNotFound
	}
	f = frame{Above: picture.Above, Title: card.Heading(), Under: picture.Under, URL: card.URL, src: source(thing)}
	f.Cover = covered(picture.Look, cmp.Or(picture.Above, f.Title))
	return f, nil
}

// cardFrame is the frame of a card with a secret link. Everybody who sees the frame can find the link in it, and the sheet says so.
func (a *Web) cardFrame(r *http.Request, secret string) (f frame, err error) {
	c, err := a.opt.Own.Links.Open(r.Context(), viewer(r), secret)
	if err != nil {
		return f, err
	}
	f = frame{Above: c.Card.Above, Title: c.Card.Title, Under: c.Card.Under, Facts: c.Card.Facts, URL: share.URL(c.Secret), src: EmbedPage + "s/" + c.Secret}
	if c.Card.Named {
		f.By = c.Author.Name
	}
	if c.Card.Kind == share.Week {
		return f, nil // the line of facts has the number of the days, and a week has no book
	}
	f.Tiles = c.Card.Tiles
	book := c.Card.Above
	if c.Card.Kind == share.Book {
		book = c.Card.Title
	}
	f.Cover = covered(c.Card.Look, book)
	return f, nil
}

func covered(look cover.Look, book string) *ui.Cover {
	return &ui.Cover{Look: look, Title: template.HTML(html.EscapeString(book)), Plain: book} //nolint:gosec // it is a text
}

func (a *Web) embedThing(w http.ResponseWriter, r *http.Request) error {
	thing, err := ref.Parse(r.PathValue("kind") + ":" + r.PathValue("key"))
	if err != nil {
		return a.embed(w, r, frame{}, errs.ErrNotFound)
	}
	r = a.visitor(r)
	f, err := a.thingFrame(r, thing)
	return a.embed(w, r, f, err)
}

func (a *Web) embedCard(w http.ResponseWriter, r *http.Request) error {
	r = a.visitor(r)
	f, err := a.cardFrame(r, r.PathValue("secret"))
	return a.embed(w, r, f, err)
}

// embed writes the page of a frame. A page of errors cannot stand in a frame, so a thing that is gone has a small page too.
func (a *Web) embed(w http.ResponseWriter, r *http.Request, f frame, err error) error {
	status := http.StatusOK
	if errors.Is(err, errs.ErrNotFound) {
		status, f, err = http.StatusNotFound, frame{Gone: true, URL: "/"}, nil
	}
	if err != nil {
		return err
	}
	return a.web.Frame(w, r, status, "embed", f)
}

// find returns the frame for an address of the site.
func (a *Web) find(r *http.Request, address string) (f frame, err error) {
	at, err := url.Parse(address)
	site, _ := url.Parse(httpx.Site(r, a.opt.URL))
	if err != nil || site == nil || at.Host != site.Host {
		return f, errs.ErrNotFound
	}
	secret, own := strings.CutPrefix(at.Path, share.URL(""))
	if own && a.opt.Own != nil {
		return a.cardFrame(r, secret)
	}
	if a.opt.Find == nil {
		return f, errs.ErrNotFound
	}
	thing, ok, err := a.opt.Find(r, at.Path)
	if err != nil {
		return f, err
	}
	if !ok {
		return f, errs.ErrNotFound
	}
	return a.thingFrame(r, thing)
}

// described is the answer of oEmbed for a page with a frame.
type described struct {
	Version      string `json:"version"`
	Type         string `json:"type"`
	Title        string `json:"title"`
	AuthorName   string `json:"author_name,omitzero"`
	ProviderName string `json:"provider_name"`
	ProviderURL  string `json:"provider_url"`
	CacheAge     int    `json:"cache_age"`
	HTML         string `json:"html"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
}

func (a *Web) oembed(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	if f := q.Get("format"); f != "" && f != "json" {
		http.Error(w, "This site has only the format json.", http.StatusNotImplemented)
		return nil
	}
	f, err := a.find(a.visitor(r), q.Get("url"))
	if err != nil {
		return err
	}
	width := frameWidth
	if n, err := strconv.Atoi(q.Get("maxwidth")); err == nil {
		width = min(width, n)
	}
	if n, err := strconv.Atoi(q.Get("maxheight")); err == nil && n < frameHeight || width < frameLeast {
		return errs.New(errs.NotFound, "there is no frame of this size")
	}
	site := httpx.Site(r, a.opt.URL)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Add("Vary", "Cookie, Accept-Language")
	w.Header().Set("Access-Control-Allow-Origin", "*") // a page on another site can ask too, because the answer is for everybody
	return json.MarshalWrite(w, described{
		Version: "1.0", Type: "rich", Title: f.Title, AuthorName: f.By, ProviderName: a.opt.Site, ProviderURL: site + "/", CacheAge: 300,
		HTML: f.html(site, strconv.Itoa(width)), Width: width, Height: frameHeight,
	})
}

// html is the text that a person puts in their own page.
func (f frame) html(site, width string) string {
	return `<iframe src="` + html.EscapeString(site+f.src) + `" title="` + html.EscapeString(f.Title) + `" width="` + width + `" height="` + strconv.Itoa(frameHeight) + `" loading="lazy" style="border:0;max-width:` + strconv.Itoa(frameWidth) + `px"></iframe>`
}
