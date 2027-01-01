package shareweb

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/poster"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share"
	"github.com/tamnd/learn3/ui"
)

// CardPage is the address where a person makes a card, and LinksPage has the links that they made.
const (
	CardPage  = Page + "/card"
	LinksPage = Page + "/links"
)

// Card returns the address where a person makes a card about a thing. A card of a week has none.
func Card(kind share.Kind, about ref.Ref) string {
	q := url.Values{"kind": {string(kind)}}
	if !about.IsZero() {
		q.Set("about", about.String())
	}
	return CardPage + "?" + q.Encode()
}

// Learned is what a card can say. The sheet makes the words from it, in the language of the person.
type Learned struct {
	Look     cover.Look
	Book     string // the name of the book
	Number   string // of the section or the chapter, or empty
	Name     string // of the section, the chapter or the book
	Sentence string // what the person understood, for a card of a sentence

	// The sentences of a week, the newest first. The person chooses one, or none.
	Sentences []string

	Tiles                         string // one digit from 0 to 3 for each section, or for each day of a week
	Sections, Concepts, Exercises int
	Days                          int       // the days with work in a week
	To                            time.Time // the last day of a week, or the day on which the person finished a chapter or a book

	Post string // the form for a post on the site that says the same, or empty
}

// Cards has what the cards with a secret link need. Without it, the sheet has only the things that are on the site for everybody.
type Cards struct {
	Links *share.Service

	// Learned returns what the viewer learned. The error has the kind errs.Invalid or errs.NotFound when there is nothing to say.
	Learned func(r *http.Request, kind share.Kind, about ref.Ref) (Learned, error)

	Site    string                                                                      // the name on the pictures
	Want    func(r *http.Request, things []ui.Thing) (map[ref.Ref]template.HTML, error) // the button that puts a thing on the list of the viewer
	Follows func(ctx context.Context, person id.ID) (list []id.ID, err error)           // the people whom a person follows
	SignUp  string                                                                      // the page where a visitor can make an account, or empty
	Report  bool                                                                        // the site has the page /report
}

func (a *Web) cardRoutes(m *httpx.Mux) {
	member := httpx.Member()
	m.Page("GET "+CardPage, a.draftPage, member)
	m.Page("GET "+CardPage+"/{picture}", a.draftPicture, member)
	m.Page("POST "+CardPage, a.make)
	m.Page("GET "+LinksPage, a.links, member)
	m.Page("POST "+LinksPage+"/{id}/delete", a.delete)
	m.Page("GET /s/{secret}", a.card)
	m.Page("GET /s/{secret}/share", a.cardSheet)
	m.Page("GET /s/{secret}/{picture}", a.cardPicture)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// draft is a card that the person did not share yet.
type draft struct {
	Kind    share.Kind
	About   ref.Ref
	Learned Learned
	Card    share.Card

	Numbers bool
	With    int // the number of the sentence on the card of a week, from 1, or 0

	As            string
	Formats       []format
	Picture       string
	Width, Height int
}

// Choices are the sentences that the person can choose, with their numbers.
func (d draft) Choices() []choice {
	var out []choice
	for i, s := range d.Learned.Sentences {
		short := []rune(s)
		if len(short) > 90 {
			s = strings.TrimSpace(string(short[:89])) + "…"
		}
		out = append(out, choice{i + 1, s, d.With == i+1})
	}
	return out
}

type choice struct {
	Number int
	Text   string
	On     bool
}

// draft reads a card from the fields of its form. The fields say only what to show, and never the words: these come from what the person did.
func (a *Web) draft(r *http.Request, f url.Values) (d draft, err error) {
	d.Kind = share.Kind(f.Get("kind"))
	if about := f.Get("about"); about != "" {
		if d.About, err = ref.Parse(about); err != nil {
			return d, errs.New(errs.NotFound, "this page does not exist")
		}
	}
	if d.Learned, err = a.opt.Own.Learned(r, d.Kind, d.About); err != nil {
		return d, err
	}
	// A form does not send a switch that is off. So "set" says that there was a form.
	set := f.Has("set")
	d.Numbers = !set || f.Get("numbers") == "1"
	if d.Kind == share.Week {
		_, _ = fmt.Sscan(f.Get("with"), &d.With) // a strange number is no sentence
		if d.With < 0 || d.With > len(d.Learned.Sentences) {
			d.With = 0
		}
		if d.With > 0 {
			d.Learned.Sentence = d.Learned.Sentences[d.With-1]
		}
	}
	if d.Card, err = a.words(r, d); err != nil {
		return d, err
	}
	d.Card.Named = !set || f.Get("name") == "1"

	shape := poster.Wide
	for _, x := range poster.Formats() {
		if string(x) == f.Get("as") {
			shape = x
		}
	}
	q := url.Values{"kind": {string(d.Kind)}, "set": {"1"}}
	if !d.About.IsZero() {
		q.Set("about", d.About.String())
	}
	if d.With > 0 {
		q.Set("with", fmt.Sprint(d.With))
	}
	if d.Card.Named {
		q.Set("name", "1")
	}
	if d.Numbers {
		q.Set("numbers", "1")
	}
	d.As, d.Picture = string(shape), CardPage+"/"+string(shape)+".png?"+q.Encode()
	d.Width, d.Height = shape.Size()
	for _, x := range poster.Formats() {
		q.Set("as", string(x))
		d.Formats = append(d.Formats, format{string(x), CardPage + "?" + q.Encode(), x == shape})
	}
	return d, nil
}

// words makes the card from what the person learned.
func (a *Web) words(r *http.Request, d draft) (c share.Card, err error) {
	c = share.Card{Kind: d.Kind, About: d.About, Look: d.Learned.Look}
	if d.Numbers {
		c.Tiles = d.Learned.Tiles
	}
	for _, x := range []struct {
		part string
		to   *string
	}{{"card_above", &c.Above}, {"card_title", &c.Title}, {"card_under", &c.Under}, {"card_facts", &c.Facts}, {"card_says", &c.Says}} {
		h, err := a.web.Part(r, x.part, d)
		if err != nil {
			return c, err
		}
		*x.to = strings.Join(strings.Fields(html.UnescapeString(string(h))), " ")
	}
	return c, nil
}

// picture is the card as a picture. The name comes from the account, so it is the one of today.
func (a *Web) picture(c share.Card, name string) poster.Card {
	p := poster.Card{Look: c.Look, Above: c.Above, Title: c.Title, Under: c.Under, Site: a.opt.Own.Site}
	for _, t := range c.Tiles {
		p.Tiles = append(p.Tiles, int(t-'0'))
	}
	if !c.Named {
		name = ""
	}
	parts := slices.DeleteFunc([]string{name, c.Facts}, func(s string) bool { return s == "" || !poster.Can(s) })
	p.Facts = strings.Join(parts, " · ")
	for _, s := range []*string{&p.Above, &p.Title, &p.Under, &p.Site} {
		if !poster.Can(*s) {
			*s = ""
		}
	}
	// The page shows a sentence with an emoji, but the font of the pictures has none. Then the section stands in the large words.
	for _, s := range []*string{&p.Under, &p.Above, &p.Site} {
		if p.Title == "" {
			p.Title, *s = *s, ""
		}
	}
	return p
}

func (a *Web) draftPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.draft(r, r.URL.Query())
	if err != nil {
		return err
	}
	return a.answer(w, r, "draft", d)
}

// answer gives a sheet as a page, or only the sheet for the script.
func (a *Web) answer(w http.ResponseWriter, r *http.Request, name string, d any) error {
	w.Header().Set("X-Robots-Tag", "noindex")
	if r.Header.Get("X-Part") == "" {
		return a.web.Show(w, r, name, d)
	}
	h, err := a.web.Part(r, name+"_sheet", d)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	_, err = w.Write([]byte(h))
	return err
}

func (a *Web) draftPicture(w http.ResponseWriter, r *http.Request) error {
	shape, err := shapeOf(r)
	if err != nil {
		return err
	}
	d, err := a.draft(r, r.URL.Query())
	if err != nil {
		return err
	}
	me, err := a.opt.Own.Links.Person(r.Context(), viewer(r).User)
	if err != nil {
		return err
	}
	return a.send(w, r, a.picture(d.Card, me.Name), shape, "private, no-store")
}

// shapeOf reads the name of a picture, as "wide.png".
func shapeOf(r *http.Request) (poster.Format, error) {
	name, ok := strings.CutSuffix(r.PathValue("picture"), ".png")
	if shape := poster.Format(name); ok && slices.Contains(poster.Formats(), shape) {
		return shape, nil
	}
	return "", errs.New(errs.NotFound, "this page does not exist")
}

func (a *Web) send(w http.ResponseWriter, r *http.Request, c poster.Card, shape poster.Format, cache string) error {
	b, err := a.shop.PNG(r.Context(), c, shape)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("X-Robots-Tag", "noindex")
	_, err = w.Write(b)
	return err
}

// make stores the card and answers with the sheet for its link. The answer is not a redirect, because only this answer has the secret, and an address of the history must not have it before the person uses it.
func (a *Web) make(w http.ResponseWriter, r *http.Request) error {
	if !viewer(r).SignedIn() {
		return errs.ErrSignIn
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.draft(r, f)
	if err != nil {
		return err
	}
	l, err := a.opt.Own.Links.Share(r.Context(), viewer(r), d.Card)
	if err != nil {
		return err
	}
	me, err := a.opt.Own.Links.Person(r.Context(), viewer(r).User)
	if err != nil {
		return err
	}
	sheet, err := a.shared(r, share.Shared{Link: l, Author: me}, d.As, "")
	if err != nil {
		return err
	}
	return a.answer(w, r, "share", sheet)
}

// open finds the card of the address.
func (a *Web) open(r *http.Request) (share.Shared, error) {
	return a.opt.Own.Links.Open(r.Context(), viewer(r), r.PathValue("secret"))
}

// shared is the sheet for the link of a card. Each person who has the link can send it on.
func (a *Web) shared(r *http.Request, c share.Shared, as, text string) (d data, err error) {
	page := share.URL(c.Secret)
	d = data{URL: httpx.Site(r, a.opt.URL) + page, Public: true, Form: page + "/share", Mine: c.Author.ID == viewer(r).User, Text: c.Card.Title}
	if d.Mine {
		d.Text = cmp.Or(c.Card.Says, d.Text)
	}
	if text != "" {
		d.Text = text
	}
	d.Text = cut(d.Text)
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
	thing := ref.Ref{Kind: share.SecretKind, Key: c.Secret}
	return d, a.fill(r, &d, ref.Card{Ref: thing, Title: c.Card.Title, URL: page})
}

func (a *Web) cardSheet(w http.ResponseWriter, r *http.Request) error {
	c, err := a.open(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	d, err := a.shared(r, c, q.Get("as"), strings.ReplaceAll(q.Get("text"), "\r\n", "\n"))
	if err != nil {
		return err
	}
	return a.answer(w, r, "share", d)
}

func (a *Web) cardPicture(w http.ResponseWriter, r *http.Request) error {
	shape, err := shapeOf(r)
	if err != nil {
		return err
	}
	c, err := a.open(r)
	if err != nil {
		return err
	}
	return a.send(w, r, a.picture(c.Card, c.Author.Name), shape, "private, max-age=300")
}

// cardData is the page that a person sees who opens a link.
type cardData struct {
	share.Shared
	Mine    bool
	Cover   *ui.Cover     // of the book, or nil
	Thing   *ref.Card     // what the card is about, or nil
	Want    template.HTML // the button to put it on the list
	Follow  bool          // the viewer can follow the person
	SignUp  string
	Report  string
	preview *ui.Preview
}

// Sharing returns the sheet and the preview of the page. The preview is the card itself.
func (d cardData) Sharing() (string, *ui.Preview) { return share.URL(d.Secret) + "/share", d.preview }

func (a *Web) card(w http.ResponseWriter, r *http.Request) error {
	// Only the people who get the link know this page, so a search engine must not.
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	c, err := a.open(r)
	if err != nil {
		return err
	}
	v, o := viewer(r), a.opt.Own
	page := share.URL(c.Secret)
	d := cardData{Shared: c, Mine: c.Author.ID == v.User}
	if c.Card.Kind != share.Week {
		book := c.Card.Above
		if c.Card.Kind == share.Book {
			book = c.Card.Title
		}
		d.Cover = &ui.Cover{Look: c.Card.Look, Title: template.HTML(html.EscapeString(book)), Plain: book} //nolint:gosec // it is a text
	}
	if !d.Card.About.IsZero() {
		cards, err := a.opt.Cards(r.Context(), []ref.Ref{c.Card.About})
		if err != nil {
			return err
		}
		// The book can be gone since then. The card stays as it was.
		if x, ok := cards[c.Card.About]; ok {
			d.Thing = &x
		}
	}
	switch {
	case !v.SignedIn():
		d.SignUp = o.SignUp
	case !d.Mine:
		if d.Thing != nil && o.Want != nil {
			buttons, err := o.Want(r, []ui.Thing{{Ref: c.Card.About, Back: page}})
			if err != nil {
				return err
			}
			d.Want = buttons[c.Card.About]
		}
		if c.Card.Named && o.Follows != nil {
			follows, err := o.Follows(r.Context(), v.User)
			if err != nil {
				return err
			}
			d.Follow = !slices.Contains(follows, c.Author.ID)
		}
		if o.Report {
			d.Report = "/report?object=" + string(share.SecretKind) + ":" + c.Secret + "&back=" + page
		}
	}
	site := httpx.Site(r, a.opt.URL)
	d.preview = &ui.Preview{Title: c.Card.Title, Text: cmp.Or(c.Card.Under, c.Card.Above), URL: site + page, Picture: site + page + "/" + string(poster.Wide) + ".png"}
	d.preview.Width, d.preview.Height = poster.Wide.Size()
	return a.web.Show(w, r, "card", d)
}

func (a *Web) links(w http.ResponseWriter, r *http.Request) error {
	list, err := a.opt.Own.Links.Links(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "links", list)
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.New(errs.NotFound, "this link does not exist")
	}
	if err := a.opt.Own.Links.Delete(r.Context(), viewer(r), x); err != nil {
		return err
	}
	http.Redirect(w, r, LinksPage+"?done=off", http.StatusSeeOther)
	return nil
}
