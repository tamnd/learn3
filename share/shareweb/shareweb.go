// Package shareweb has the sheet for sharing: a picture, a text that the person can change, and the places where it can go. It is a page that works without a script. With its script, share.js, it opens above the page where the person is.
package shareweb

import (
	"embed"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"rsc.io/qr"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/poster"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Page is the address of the sheet, for the option Share of the shell.
const Page = "/share"

// MaxText is the largest number of characters that the sheet takes for a text.
const MaxText = 500

// Options has what the sheet needs from the other features.
type Options struct {
	Cards  ref.Lookup    // the things that the viewer can read
	Poster poster.Source // the picture of a thing. It gets a visitor, so a thing without a picture is not public
	URL    string        // the address of the site, or empty for the one of the request

	// Networks has the other networks in their order on the sheet. Empty means all.
	Networks []share.Network

	// Post returns the address of the form for a new post about a thing. Message is the address of the form for a message to somebody. Both can have {text} and {url} as in share.Network, and a site without the feature has none.
	Post    func(thing ref.Ref) string
	Message string

	// Send returns the address of the page that puts a thing on the list of a friend, or nothing. Nil means that the site has none.
	Send func(thing ref.Ref) string

	// Site is the name of the site on the pictures of cards and invites.
	Site string

	// Invites returns an invite of a group by its code. Nil means that the site has none.
	Invites func(r *http.Request, code string) (Invite, error)

	// Find returns the thing of an address on the site, as /math/L1, for a program that asks how to show a link in a frame. Nil means that the site has none.
	Find func(r *http.Request, path string) (thing ref.Ref, ok bool, err error)

	// Own has the cards about the learning of a person, each with a secret link. Nil means that the site has none.
	Own *Cards

	// Near returns more places on the site where the viewer can tell somebody about the thing.
	Near func(r *http.Request, thing ref.Card) ([]Place, error)
}

// Place is a place on the site. It has a person, or an icon.
type Place struct {
	Name   string
	Link   string // the address of a new text, with {text} and {url} as in share.Network
	Icon   string
	Person access.Person
}

// Web is the feature with the sheet.
type Web struct {
	opt  Options
	web  *ui.Web
	shop *poster.Shop

	langs []string // of the site
}

// New reads the files of the sheet.
func New(u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("share", files)
	if err != nil {
		return nil, err
	}
	if err := web.Need("from_book", "near_post", "near_send", "near_message"); err != nil {
		return nil, err
	}
	if len(opt.Networks) == 0 {
		opt.Networks = share.Networks()
	}
	return &Web{opt, web, poster.NewShop(), u.Langs()}, nil
}

// Name returns "share.web".
func (a *Web) Name() string { return "share.web" }

// Routes adds the page.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET "+Page, a.sheet)
	a.embedRoutes(m)
	if a.opt.Own != nil {
		a.cardRoutes(m)
	}
	if a.opt.Invites != nil {
		a.inviteRoutes(m)
	}
}

type data struct {
	Form   string  // the address of the sheet itself
	Thing  ref.Ref // empty for a card with a secret link
	Mine   bool    // the card of the viewer
	Invite *Invite // when the address is an invite
	URL    string  // the address that the person shares
	Text   string
	Public bool // a visitor can open the address

	As      string // the name of the format
	Formats []format
	Picture string
	Width   int
	Height  int

	Near     []place
	Networks []place
	Code     string // the text that shows the thing on another site, or empty
	Bare     string // the networks that take only the address
	Square   square
}

// pictures fills in the shapes of a card that has its own page, with the one that the person chose.
func (d *data) pictures(page, as string) {
	shape := poster.Wide
	for _, f := range poster.Formats() {
		if string(f) == as {
			shape = f
		}
	}
	d.As, d.Picture = string(shape), page+"/"+string(shape)+".png"
	d.Width, d.Height = shape.Size()
	for _, f := range poster.Formats() {
		d.Formats = append(d.Formats, format{string(f), page + "/share?as=" + string(f), f == shape})
	}
}

type format struct {
	Name, URL string
	Here      bool
}

type place struct {
	Place
	URL     string
	Network string // the name of its drawing
}

func (a *Web) sheet(w http.ResponseWriter, r *http.Request) error {
	d, err := a.data(r)
	if err != nil {
		return err
	}
	return a.answer(w, r, "share", d)
}

func (a *Web) data(r *http.Request) (d data, err error) {
	gone := errs.New(errs.NotFound, "this page does not exist")
	q := r.URL.Query()
	if d.Thing, err = ref.Parse(q.Get("of")); err != nil {
		return d, gone
	}
	cards, err := a.opt.Cards(r.Context(), []ref.Ref{d.Thing})
	if err != nil {
		return d, err
	}
	card, ok := cards[d.Thing]
	if !ok {
		return d, gone
	}
	d.Form, d.URL, d.Text = Page, httpx.Site(r, a.opt.URL)+card.URL, card.Heading()

	out := r.WithContext(access.With(r.Context(), access.Viewer{}))
	picture, public, err := a.opt.Poster(out, d.Thing)
	if err != nil {
		return d, err
	}
	if d.Public = public; public {
		d.Text = picture.Title
		if slices.Contains(framed, d.Thing.Kind) {
			d.Code = frame{Title: card.Heading(), src: source(d.Thing)}.html(httpx.Site(r, a.opt.URL), "100%")
		}
		if inBook := []ref.Kind{ref.Section, ref.Concept, ref.Statement, ref.Exercise}; picture.Above != "" && slices.Contains(inBook, d.Thing.Kind) {
			d.Text = strings.NewReplacer("[thing]", picture.Title, "[book]", picture.Above).Replace(a.web.Word(r, "from_book"))
		}
		shape := poster.Wide
		for _, f := range poster.Formats() {
			if string(f) == q.Get("as") {
				shape = f
			}
		}
		d.As, d.Picture = string(shape), picture.URL(shape, d.Thing)
		d.Width, d.Height = shape.Size()
		for _, f := range poster.Formats() {
			d.Formats = append(d.Formats, format{string(f), Page + "?" + url.Values{"of": {d.Thing.String()}, "as": {string(f)}}.Encode(), f == shape})
		}
	}
	if q.Has("text") {
		d.Text = cut(strings.ReplaceAll(q.Get("text"), "\r\n", "\n"))
	}
	return d, a.fill(r, &d, card)
}

// fill adds the places where the link and the text can go.
func (a *Web) fill(r *http.Request, d *data, card ref.Card) error {
	if viewer(r).SignedIn() {
		near, err := a.near(r, card)
		if err != nil {
			return err
		}
		for _, p := range near {
			d.Near = append(d.Near, place{Place: p, URL: share.Fill(p.Link, d.Text, d.URL)})
		}
	}
	if !d.Public {
		return nil
	}
	var bare []string
	for _, n := range a.opt.Networks {
		d.Networks = append(d.Networks, place{Place: Place{Name: n.Title, Link: n.Link}, URL: share.Fill(n.Link, d.Text, d.URL), Network: n.Name})
		if !n.Text() {
			bare = append(bare, n.Title)
		}
	}
	d.Bare = strings.Join(bare, ", ")
	var err error
	d.Square, err = encode(d.URL)
	return err
}

// near has the places on the site in their order: a post, the list of a friend, the people and groups, and a message to somebody else.
func (a *Web) near(r *http.Request, thing ref.Card) (out []Place, err error) {
	// A post is for everybody, and an invite is for the people who get it.
	if a.opt.Post != nil && thing.Ref.Kind != ref.Group {
		out = append(out, Place{Name: a.web.Word(r, "near_post"), Icon: "feed", Link: a.opt.Post(thing.Ref)})
	}
	if a.opt.Send != nil {
		if link := a.opt.Send(thing.Ref); link != "" {
			out = append(out, Place{Name: a.web.Word(r, "near_send"), Icon: "learn", Link: link})
		}
	}
	if a.opt.Near != nil {
		more, err := a.opt.Near(r, thing)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	if a.opt.Message != "" {
		out = append(out, Place{Name: a.web.Word(r, "near_message"), Icon: "messages", Link: a.opt.Message})
	}
	return out, nil
}

// cut keeps the first characters of a long text.
func cut(s string) string {
	if utf8.RuneCountInString(s) <= MaxText {
		return s
	}
	return string([]rune(s)[:MaxText])
}

// square is a QR code as the path of a drawing.
type square struct {
	Size int // with the empty edge that a camera needs
	Path string
}

func encode(text string) (square, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return square{}, err
	}
	const edge = 4
	var path strings.Builder
	for y := range code.Size {
		for x := 0; x < code.Size; {
			n := 0
			for x+n < code.Size && code.Black(x+n, y) {
				n++
			}
			if n > 0 {
				path.WriteString("M" + strconv.Itoa(x+edge) + " " + strconv.Itoa(y+edge) + "h" + strconv.Itoa(n) + "v1h-" + strconv.Itoa(n) + "z")
			}
			x += n + 1
		}
	}
	return square{code.Size + 2*edge, path.String()}, nil
}
