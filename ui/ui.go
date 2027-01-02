// Package ui has the shell of all pages, the style, the icons, and the words in each language.
//
// A package with pages gives its files to Web and gets back a Web, which shows them:
//
//	//go:embed pages words
//	var files embed.FS
//
//	web, err := u.Web("note", files, ui.Link{URL: "/notes", Word: "notes", Order: 30})
//	err = web.Show(w, r, "list", notes)
//
// The files have three folders. "pages" has one HTML template for each page, and the templates in "pages/parts" are for all of them. "words" has one TOML file for each language. "assets" has styles, scripts and pictures. Only "pages" must exist.
//
// A page defines the templates "title" and "main", and it can define "head" and "side". Its dot is a View, and the value from Show is .Data. All pages work without a script.
package ui

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/language"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/doc/mathml/mathfont"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

//go:embed shell words assets
var own embed.FS

// Options has the choices of the site.
type Options struct {
	// Name is the name of the site, "learn3" when empty.
	Name string

	// Shell replaces the frame around each page. It is a template that shows .Site, .Nav and .Me as it likes, and it must have {{template "title" .}}, {{template "head" .}} and {{template "main" .}}.
	Shell string

	// People gives the name of the person who is signed in. Give it the method People of the package account.
	People func(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error)

	// SaveLang keeps the language that a person chose. Without it, the language is only in a cookie.
	SaveLang func(ctx context.Context, person id.ID, lang string) error

	// SaveZone keeps the time zone of a person who has none. The browser gives it. Without it, only the person can give it.
	SaveZone func(ctx context.Context, person id.ID, zone string) error

	// SignIn is the address of the page to sign in, "/signin" when empty. A visitor who opens a page for members goes there.
	SignIn string

	// SignOut is the address that ends the session, "/signout" when empty. It takes a POST.
	SignOut string

	// Single is for a site of one person without a sign-in. There is no button "Sign out".
	Single bool

	// Notice returns a message for the start of each page, as moderateweb.Web.Notice does. It is empty for most requests.
	Notice func(r *http.Request) (template.HTML, error)

	// Bar returns something small for the line of icons at the top of each page, as the clock of a study room. It is empty for most requests.
	Bar func(r *http.Request) (template.HTML, error)

	// Around returns the tabs of a thing that has more pages, as a group with its channels. The address is the one of the thing, and the request is for the thing or for a page that belongs to it. A page that has no tab gets nothing.
	Around func(r *http.Request, address string) ([]NavItem, error)

	// Preview returns what another network shows next to a link to a thing, or nil for a thing that a visitor cannot read. Without it, a network shows only the address.
	Preview func(r *http.Request, thing ref.Ref) (*Preview, error)

	// Share is the address of the sheet for sharing, as shareweb.Page. Then a page about one thing has a button for it at the top right. Without it, there is no button.
	Share string

	// Concepts is the address of the JSON route that finds the concepts of the books by their names, as tagapi has it. Then a field for a text offers the concept while a person writes its name after "[[" or "#". Without it, there is no offer.
	Concepts string

	// Live is the address of the live signals, as learn3.Stream. Then the open pages of a signed-in person hear that something changed. Without it, they stay as they are.
	Live string

	// Insecure leaves out the mark Secure on cookies. It is for a test on your own computer.
	Insecure bool

	// Log gets the errors of an error page.
	Log *slog.Logger

	// Now is the clock.
	Now func() time.Time
}

// Link is an entry of the main bar, or of the menu of the person.
type Link struct {
	URL    string
	Word   string // a key in the words of the package
	Icon   string // the name of a drawing in icons.svg, as "feed"
	Order  int    // the entry with the lowest number is first
	Menu   bool   // the entry is in the menu of the person and not in the main bar
	Foot   bool   // the entry is with the rules and the licenses, at the end of the page of a visitor and in the menu of a person
	New    bool   // the entry is a form for a new thing, and it is in the menu of the button "New"
	Member bool   // a visitor does not see it
	Staff  bool   // only a moderator or an owner sees it

	// Also has other addresses that belong to the entry, as "/math". The entry is marked on all pages below them.
	Also []string

	// Group joins entries that belong together, as "learn". Only the first one that the person can see is in the main bar, with the name and the icon of the group when the shell has them. The page of each entry has all of them at the top as tabs.
	Group string

	// Top puts the entry at the top right, as an icon, and not in the main bar.
	Top bool

	// Writes is for an entry whose page is a place to write. On a phone, that page has the button "New" above the main bar.
	Writes bool

	// Count returns the number of new things behind the entry. The shell asks for it on each page that a signed-in person opens. The entry has a red point when it is not 0, and a screen reader says the number.
	Count func(r *http.Request) (int, error)

	// Key opens the entry from the keyboard. It is one key, as "n", or two keys one after the other, as "g t". An entry with a group gives its key to the group.
	Key string

	// Live is the kind of the live signal that says that the number can be another one, as "notify". Then an open page asks for the number again.
	Live string
}

// UI is the feature with the shell. Make it first, and give it to learn3.New with the others.
type UI struct {
	opt    Options
	langs  []string // the first one is for a reader with none of them
	match  language.Matcher
	words  map[string]*words
	assets map[string]*asset // by name
	files  map[string]*asset // by address
	nav    []navLink
	errors map[string]map[string]string // language, then the format in English
	self   *Web
}

type navLink struct {
	Link
	words map[string]*words
}

// New reads the files of the shell.
func New(opt Options) (*UI, error) {
	opt.Name = cmp.Or(opt.Name, "learn3")
	opt.SignIn = cmp.Or(opt.SignIn, "/signin")
	opt.SignOut = cmp.Or(opt.SignOut, "/signout")
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.Shell == "" {
		b, err := own.ReadFile("shell/shell.html")
		if err != nil {
			return nil, err
		}
		opt.Shell = string(b)
	}
	u := &UI{opt: opt, assets: map[string]*asset{}, files: map[string]*asset{}, errors: map[string]map[string]string{}}
	var err error
	if u.words, err = readWords(sub(own, "words")); err != nil {
		return nil, err
	}
	// English is first, because the others are translations of it.
	u.langs = []string{"en"}
	for lang := range u.words {
		if lang != "en" {
			u.langs = append(u.langs, lang)
		}
	}
	slices.Sort(u.langs[1:])
	var tags []language.Tag
	for _, l := range u.langs {
		tags = append(tags, u.words[l].tag)
		u.errors[l] = u.words[l].errors
	}
	u.match = language.NewMatcher(tags)
	if err := u.addAsset("math.woff2", mathfont.WOFF2); err != nil {
		return nil, err
	}
	if err := u.addAsset("math.css", []byte(mathfont.CSS(u.assets["math.woff2"].url))); err != nil {
		return nil, err
	}
	if err := u.addAsset("math-font.txt", []byte(mathfont.License)); err != nil {
		return nil, err
	}
	if err := u.addAssets(sub(own, "assets")); err != nil {
		return nil, err
	}
	u.self, err = u.web("ui", own, u.words)
	return u, err
}

// sub is for folders of embedded files, whose names are constants.
func sub(files fs.FS, dir string) fs.FS {
	s, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return s
}

// Site returns the name of the site.
func (u *UI) Site() string { return u.opt.Name }

// Name returns "ui".
func (u *UI) Name() string { return "ui" }

// Langs returns the languages of the shell.
func (u *UI) Langs() []string { return slices.Clone(u.langs) }

// Routes adds the files, the covers, and the form for the language and the colours.
func (u *UI) Routes(m *httpx.Mux) {
	m.Page("GET /assets/{file}", u.serveAsset, httpx.Cost(0)) // a page without its style is worse than no page
	m.Page("GET /app.webmanifest", u.manifest, httpx.Cost(0))
	m.Page("POST /look", u.look, httpx.Open())
	m.Page("GET /badge", u.badge, httpx.Member())
	cover.Routes(m)
}

// badge answers with the number at one entry of the main bar, as it is on a page. It is empty when nothing is new.
func (u *UI) badge(w http.ResponseWriter, r *http.Request) error {
	of := r.URL.Query().Get("of")
	i := slices.IndexFunc(u.nav, func(n navLink) bool { return n.URL == of && n.Count != nil })
	if i < 0 || u.nav[i].Staff && !access.From(r.Context()).Staff {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	n, err := u.nav[i].Count(r)
	if err != nil {
		return err
	}
	html, err := u.self.Part(r, "badge", n)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, string(html)) // an error here means that the client left
	return nil
}

// manifest tells a phone how the site looks on its home screen. An iPhone gives push messages only to a site that is there.
func (u *UI) manifest(w http.ResponseWriter, _ *http.Request) error {
	type image struct {
		Src     string `json:"src"`
		Sizes   string `json:"sizes"`
		Type    string `json:"type"`
		Purpose string `json:"purpose"`
	}
	var icons []image
	for _, size := range []string{"192", "512"} {
		for _, purpose := range []string{"any", "maskable"} {
			icons = append(icons, image{u.Asset("icon-" + size + ".png"), size + "x" + size, "image/png", purpose})
		}
	}
	b, err := json.Marshal(struct {
		ID         string  `json:"id"`
		Name       string  `json:"name"`
		ShortName  string  `json:"short_name"`
		StartURL   string  `json:"start_url"`
		Display    string  `json:"display"`
		Background string  `json:"background_color"`
		Theme      string  `json:"theme_color"`
		Icons      []image `json:"icons"`
	}{"/", u.opt.Name, u.opt.Name, "/", "standalone", "#f5f5f5", "#f5f5f5", icons})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", kinds[".webmanifest"])
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(b) // an error here means that the client left
	return nil
}

// Asset returns the address of a file, for an answer that is not a page. It is empty when there is no such file.
func (u *UI) Asset(name string) string {
	if a := u.assets[name]; a != nil {
		return a.url
	}
	return ""
}

// Web shows the pages of one package.
type Web struct {
	u     *UI
	name  string
	words map[string]*words
	pages map[string]map[string]*template.Template // language, then page
	parts map[string]*template.Template            // language
}

// Web reads the files of a package with pages. It returns an error for a template that does not parse, for a word that is missing, and for a file that a page names and that does not exist.
func (u *UI) Web(name string, files fs.FS, links ...Link) (*Web, error) {
	all := map[string]*words{}
	if _, err := fs.Stat(files, "words"); err == nil {
		if all, err = readWords(sub(files, "words")); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	// A page can use the words of the shell too, but it cannot change them.
	for _, lang := range u.langs {
		w := all[lang]
		if w == nil && len(all) > 0 {
			return nil, fmt.Errorf("%s: ui: there are no words for the language %s", name, lang)
		}
		if w == nil {
			all[lang] = u.words[lang]
			continue
		}
		for k, v := range w.errors {
			u.errors[lang][k] = v
		}
		for k, v := range u.words[lang].texts {
			if w.has(k) {
				return nil, fmt.Errorf("%s: ui: the word %s is a word of the shell", name, k)
			}
			w.texts[k] = v
		}
		for k, v := range u.words[lang].forms {
			if w.has(k) {
				return nil, fmt.Errorf("%s: ui: the word %s is a word of the shell", name, k)
			}
			w.forms[k] = v
		}
	}
	if _, err := fs.Stat(files, "assets"); err == nil {
		if err := u.addAssets(sub(files, "assets")); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	for _, l := range links {
		if !all["en"].has(l.Word) {
			return nil, fmt.Errorf("%s: ui: there is no word %s for the main bar", name, l.Word)
		}
		if l.Icon != "" && !u.hasIcon(l.Icon) {
			return nil, fmt.Errorf("%s: ui: there is no icon %s", name, l.Icon)
		}
		u.nav = append(u.nav, navLink{l, all})
	}
	slices.SortStableFunc(u.nav, func(a, b navLink) int { return a.Order - b.Order })
	web, err := u.web(name, files, all)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return web, nil
}

var (
	wordUse  = regexp.MustCompile(`\bt "([^"]+)"`)
	assetUse = regexp.MustCompile(`\basset "([^"]+)"`)
	iconUse  = regexp.MustCompile(`\bicon "([^"]+)"`)
)

func (u *UI) web(name string, files fs.FS, all map[string]*words) (*Web, error) {
	web := &Web{u: u, name: name, words: all, pages: map[string]map[string]*template.Template{}, parts: map[string]*template.Template{}}
	texts := []string{u.opt.Shell}
	for _, shared := range []string{"shell/parts.html", "shell/frame.html"} {
		b, err := fs.ReadFile(own, shared)
		if err != nil {
			return nil, err
		}
		texts = append(texts, string(b))
	}
	parts, err := fs.Glob(files, "pages/parts/*.html")
	if err != nil {
		return nil, err
	}
	for _, p := range parts {
		b, err := fs.ReadFile(files, p)
		if err != nil {
			return nil, err
		}
		texts = append(texts, string(b))
	}
	folder := "pages"
	if name == "ui" {
		folder = "shell/pages"
	}
	pages, err := fs.Glob(files, folder+"/*.html")
	if err != nil {
		return nil, err
	}
	for _, lang := range u.langs {
		w := all[lang]
		base := template.New("shell").Funcs(u.funcs(w))
		for _, text := range texts {
			if err := u.check(text, w); err != nil {
				return nil, err
			}
			if base, err = base.Parse(text); err != nil {
				return nil, err
			}
		}
		web.pages[lang] = map[string]*template.Template{}
		web.parts[lang] = template.Must(base.Clone())
		for _, p := range pages {
			b, err := fs.ReadFile(files, p)
			if err != nil {
				return nil, err
			}
			if err := u.check(string(b), w); err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			page, err := template.Must(base.Clone()).Parse(string(b))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			web.pages[lang][strings.TrimSuffix(path.Base(p), ".html")] = page
		}
	}
	return web, nil
}

// check finds words and files that a template names and that do not exist, so that the program does not start with them.
func (u *UI) check(text string, w *words) error {
	for _, m := range wordUse.FindAllStringSubmatch(text, -1) {
		if !w.has(m[1]) {
			return fmt.Errorf("ui: there is no word %s", m[1])
		}
	}
	for _, m := range assetUse.FindAllStringSubmatch(text, -1) {
		if u.assets[m[1]] == nil {
			return fmt.Errorf("ui: there is no file %s", m[1])
		}
	}
	for _, m := range iconUse.FindAllStringSubmatch(text, -1) {
		if !u.hasIcon(m[1]) {
			return fmt.Errorf("ui: there is no icon %s", m[1])
		}
	}
	return nil
}

// Share returns the address of the sheet for sharing a thing. It is empty on a site without the sheet.
func (u *UI) Share(thing ref.Ref) string {
	if u.opt.Share == "" {
		return ""
	}
	return u.opt.Share + "?of=" + url.QueryEscape(thing.String())
}

func (u *UI) hasIcon(name string) bool {
	return bytes.Contains(u.assets["icons.svg"].data, []byte(`<symbol id="`+name+`"`))
}

func (u *UI) funcs(w *words) template.FuncMap {
	return template.FuncMap{
		"t":      w.say,
		"number": w.number,
		"date":   func(t time.Time) template.HTML { return timeTag(t, w.date(t)) },
		"day":    w.date, // for a date without a time
		"month":  w.month,
		"ago":    func(t time.Time) template.HTML { return timeTag(t, w.ago(t, u.opt.Now())) },
		"short":  func(t time.Time) template.HTML { return timeTag(t, w.short(t, u.opt.Now())) },
		"asset": func(name string) (string, error) {
			if a := u.assets[name]; a != nil {
				return a.url, nil
			}
			return "", fmt.Errorf("ui: there is no file %s", name)
		},
		// icon shows a drawing from icons.svg. A screen reader does not read it, so there must be a word next to it.
		"icon": func(name string) template.HTML {
			return template.HTML(`<svg class="icon" aria-hidden="true"><use href="` + u.assets["icons.svg"].url + `#` + template.HTMLEscapeString(name) + `"/></svg>`) //nolint:gosec // the name is escaped
		},
		// tiles draws the sections of a book, from their states in one text as "3310n00".
		"tiles": w.tiles,
		// initial is the first letter of a name, for a person without a picture.
		"initial": func(name string) string {
			for _, r := range name {
				return string(r)
			}
			return ""
		},
		// face gives a person without a picture one of eight colours. It comes from the number of the person, so it stays the same.
		"face": func(who id.ID) template.HTMLAttr {
			if who == 0 {
				return ""
			}
			sum := sha256.Sum256([]byte(who.String()))
			return template.HTMLAttr(fmt.Sprintf(`data-face="%d" `, sum[0]%8)) //nolint:gosec // it is a number
		},
		// doc is for the HTML that the package doc made. Nothing else may use it.
		"doc": func(s string) template.HTML { return template.HTML(s) }, //nolint:gosec // doc escapes all texts of people
		// editor is the dot for the template "editor": a field for a long text, with a preview.
		"editor": func(v *View, label string, e Editor) editor { return editor{v, label, e} },
		// concepts is the address where the script of an editor finds concepts, or empty.
		"concepts": func() string { return u.opt.Concepts },
		// wrong marks the input field that an error is about.
		"wrong": func(v *View, field string) template.HTMLAttr {
			if v.Problem != nil && v.Problem.Field == field {
				return `aria-invalid="true" aria-describedby="problem"`
			}
			return ""
		},
	}
}

func timeTag(t time.Time, text string) template.HTML {
	return template.HTML(`<time datetime="` + t.UTC().Format(time.RFC3339) + `">` + template.HTMLEscapeString(text) + `</time>`) //nolint:gosec // the text is escaped
}

// Editor is a field where a person writes a text for the package doc. A page shows it with {{template "editor" (editor . "label" .Data.Text)}}, inside a form. A script adds a preview and the number of characters. For a browser without a script the form can have a button in <noscript>, and then the page sets Preview.
type Editor struct {
	Name    string // of the field
	Text    string
	Profile string // the forms that the text can have, by the names of doc/docapi, as "post"
	Max     int    // the largest number of characters
	Preview string // HTML from doc
}

type editor struct {
	View  *View
	Label string
	Editor
}

// View is the dot of each page.
type View struct {
	Site    string
	Me      access.Person // the person who is signed in, or the zero value
	Viewer  access.Viewer
	Lang    string
	Theme   string // light, dark or auto
	Path    string // the address of this page, with its query
	SignIn  string // the page to sign in, which leads back to this page
	SignOut string
	Single  bool   // the site has one person and no sign-in
	Live    string // the address of the live stream
	Nav     []NavItem
	Tabs    []NavItem // the entries of the group that this page belongs to, or the pages around it
	Menu    []NavItem
	New     []NavItem // the forms for new things
	Writes  bool      // this page is a place to write
	Foot    []NavItem
	Notice  template.HTML
	Bar     template.HTML // before the icons at the top
	Langs   []Choice
	Done    string   // the value of "done" in the address: what the last form did
	Problem *Problem // what is wrong with the form
	Preview *Preview // what another network shows next to a link to this page
	Share   string   // the address of the sheet for sharing the thing of the page, or empty
	Sheet   string   // the script that opens the sheet above the page, or empty
	Data    any
}

// Preview is the card that another network makes from a link. The addresses have the name of the site.
type Preview struct {
	Title, Text, URL string
	Picture          string // empty for none
	Width, Height    int    // of the picture
	Embed            string // the address that describes the page for a frame on another site, as oEmbed says it, or empty
	Creator          string // the name of the writer on Mastodon, as @kim@example.social, or empty
}

// Thing is something that people react to.
type Thing struct {
	Ref    ref.Ref
	Author id.ID
	Helps  bool   // it is an answer, so a reader can say that it helped
	Back   string // the address to return to
}

// Reactor returns the reactions to things as list items, so that a page of one feature shows what another feature makes. A thing without an entry has none.
type Reactor func(r *http.Request, things []Thing) (map[ref.Ref]template.HTML, error)

// NavItem is an entry of the main bar in the language of the page.
type NavItem struct {
	URL, Text, Icon string
	Here            bool
	Top             bool // the entry is at the top right
	Rest            bool // on a phone, the entry is in the menu of the person
	Count           int  // the new things behind it
	Live            string
	Key             string // the keys that open it, with a space between two of them
}

// Choice is a language with its own name.
type Choice struct{ Value, Text string }

// Problem is an error in the language of the page.
type Problem struct {
	Field, Text string
}

// Need gives an error when the feature has no text for one of the words. It is for words that a template puts together from a value, because New cannot find those in the template.
func (web *Web) Need(words ...string) error {
	for lang, w := range web.words {
		for _, word := range words {
			if !w.has(word) {
				return fmt.Errorf("%s: there is no word %s in the language %s", web.name, word, lang)
			}
		}
	}
	return nil
}

// Word returns a word of the feature in the language of the person, for a text that no template makes, as the name of a new thing. Call Need for it at the start.
func (web *Web) Word(r *http.Request, word string) string { return web.words[web.u.Lang(r)].must(word) }

// Show writes a page.
func (web *Web) Show(w http.ResponseWriter, r *http.Request, page string, data any) error {
	return web.show(w, r, http.StatusOK, page, data, nil)
}

// ShowAs writes a page with another status than 200, as 410 for a thing that is gone.
func (web *Web) ShowAs(w http.ResponseWriter, r *http.Request, status int, page string, data any) error {
	return web.show(w, r, status, page, data, nil)
}

// Frame writes a page that another site can show in a frame. It is for a visitor, whoever opens it: it has no bars, no form and no script, and it does not use a cookie, so the other site learns nothing about the person and cannot make them press a button that changes something. The language of the viewer in the request is the one of the page. The value "theme" in the address can be light, dark or auto.
func (web *Web) Frame(w http.ResponseWriter, r *http.Request, status int, page string, data any) error {
	lang := web.u.Lang(r)
	t := web.pages[lang][page]
	if t == nil {
		return fmt.Errorf("ui: %s has no page %s", web.name, page)
	}
	v := &View{Site: web.u.opt.Name, Lang: lang, Theme: "light", Path: r.URL.RequestURI(), Data: data}
	if asked := r.URL.Query().Get("theme"); asked == "dark" || asked == "auto" {
		v.Theme = asked
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, "frame", v); err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Language", lang)
	h.Set("Content-Security-Policy", framePolicy)
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Cache-Control", "public, max-age=300")
	h.Add("Vary", "Cookie, Accept-Language") // for the language
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes()) // an error here means that the client left
	return nil
}

// Part returns one template of "pages/parts" as HTML, so that another package can put it in its own page. The dot of the template is the data.
func (web *Web) Part(r *http.Request, name string, data any) (template.HTML, error) {
	var b bytes.Buffer
	if err := web.parts[web.u.Lang(r)].ExecuteTemplate(&b, name, data); err != nil {
		return "", err
	}
	return template.HTML(b.String()), nil //nolint:gosec // a template made it
}

// Form is Part for a template with a form or a link to the sign-in. Its dot is a View, as on a page, but it has no entries of the main bar.
func (web *Web) Form(r *http.Request, name string, data any) (template.HTML, error) {
	v, err := web.u.view(r, data)
	if err != nil {
		return "", err
	}
	return web.Part(r, name, v)
}

// signIn returns the address of the page to sign in. The person then comes back to this page, or goes where this page itself leads, as the page to make an account.
func (u *UI) signIn(r *http.Request) string {
	next := Local(r.URL.Query().Get("next"), "")
	if next == "" && r.Method == http.MethodGet && r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, u.opt.SignIn) {
		next = r.URL.RequestURI()
	}
	if next == "" {
		return u.opt.SignIn
	}
	return u.opt.SignIn + "?next=" + url.QueryEscape(next)
}

// view returns what the dot of a page and the dot of a part have in common.
func (u *UI) view(r *http.Request, data any) (*View, error) {
	v := &View{
		Site: u.opt.Name, Viewer: access.From(r.Context()), Lang: u.Lang(r), Theme: theme(r), Path: r.URL.RequestURI(), SignIn: u.signIn(r), SignOut: u.opt.SignOut, Single: u.opt.Single,
		Done: r.URL.Query().Get("done"), Data: data,
	}
	if v.Viewer.SignedIn() {
		v.Live = u.opt.Live
	}
	if v.Viewer.SignedIn() && u.opt.People != nil {
		people, err := u.opt.People(r.Context(), []id.ID{v.Viewer.User})
		if err != nil {
			return nil, err
		}
		v.Me = people[v.Viewer.User]
	}
	return v, nil
}

// Fail shows a form again with the error, when the person can do something about it. Any other error goes back to the caller, and httpx makes an error page.
func (web *Web) Fail(w http.ResponseWriter, r *http.Request, page string, data any, err error) error {
	e, ok := errors.AsType[*errs.Error](err)
	if !ok || e.Kind == errs.Internal || e.Kind == errs.NotFound {
		return err
	}
	httpx.Wait(w, err)
	return web.show(w, r, httpx.StatusOf(err), page, data, &Problem{e.Field, web.u.message(web.u.Lang(r), e)})
}

// Message returns the text of an error for the person who sent the request. It is not ok when the error is not for them.
func (web *Web) Message(r *http.Request, err error) (text string, ok bool) {
	e, ok := errors.AsType[*errs.Error](err)
	if !ok || e.Kind == errs.Internal {
		return "", false
	}
	return web.u.message(web.u.Lang(r), e), true
}

func (u *UI) message(lang string, e *errs.Error) string {
	return sentence(e.In(func(format string) string { return u.errors[lang][format] }))
}

// sentence gives a message a capital letter and a full stop. The messages of errors have none, because a log joins them.
func sentence(s string) string {
	for i := range s {
		if i > 0 {
			s = strings.ToUpper(s[:i]) + s[i:]
			break
		}
	}
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?") {
		s += "."
	}
	return s
}

func (web *Web) show(w http.ResponseWriter, r *http.Request, status int, page string, data any, p *Problem) error {
	u, lang := web.u, web.u.Lang(r)
	t := web.pages[lang][page]
	if t == nil {
		return fmt.Errorf("ui: %s has no page %s", web.name, page)
	}
	v, err := u.view(r, data)
	if err != nil {
		return err
	}
	v.Problem = p
	for _, l := range u.langs {
		v.Langs = append(v.Langs, Choice{l, u.words[l].must("this_language")})
	}
	groups, inBar, path := map[string][]NavItem{}, 0, r.URL.Path
	if d, ok := data.(Part); ok {
		path = d.PartOf()
	}
	for _, n := range u.nav {
		item := NavItem{URL: n.URL, Text: n.words[lang].must(n.Word), Icon: n.Icon, Key: n.Key, Top: n.Top, Here: here(path, n.URL) || slices.ContainsFunc(n.Also, func(also string) bool { return here(path, also) })}
		switch {
		case (n.Member || n.Menu || n.New) && !v.Viewer.SignedIn() || n.Staff && !v.Viewer.Staff:
		case n.New:
			v.New = append(v.New, item)
		case n.Menu:
			v.Menu = append(v.Menu, item)
		case n.Foot:
			v.Foot = append(v.Foot, item)
		default:
			v.Writes = v.Writes || n.Writes && path == n.URL
			if n.Group != "" {
				groups[n.Group] = append(groups[n.Group], item)
				if len(groups[n.Group]) > 1 {
					continue
				}
				if name := "group_" + n.Group; u.words[lang].has(name) {
					item.Text = u.words[lang].must(name)
				}
				if u.hasIcon(n.Group) {
					item.Icon = n.Group
				}
			}
			if n.Count != nil && v.Viewer.SignedIn() {
				if item.Count, err = n.Count(r); err != nil {
					return err
				}
				item.Live = n.Live
			}
			if !n.Top {
				inBar++
				item.Rest = inBar > phoneBar
			}
			v.Nav = append(v.Nav, item)
		}
	}
	for _, tabs := range groups {
		if slices.ContainsFunc(tabs, func(t NavItem) bool { return t.Here }) {
			first := slices.IndexFunc(v.Nav, func(n NavItem) bool { return n.URL == tabs[0].URL })
			v.Nav[first].Here = true
			// A page below an entry, as one book, says itself where it is. So the tabs do not stand above it.
			if len(tabs) > 1 && slices.ContainsFunc(tabs, func(t NavItem) bool { return t.URL == path }) {
				v.Tabs = tabs
			}
		}
	}
	if u.opt.Around != nil && v.Tabs == nil {
		if v.Tabs, err = u.opt.Around(r, path); err != nil {
			return err
		}
	}
	if a := u.assets["share.js"]; a != nil && u.opt.Share != "" {
		v.Sheet = a.url
	}
	if d, ok := data.(Sharer); ok && status == http.StatusOK {
		v.Share, v.Preview = d.Sharing()
	} else if d, ok := data.(Shower); ok && status == http.StatusOK && !d.Shows().IsZero() {
		v.Share = u.Share(d.Shows())
		// The programs of the networks read a page as visitors.
		if u.opt.Preview != nil && !v.Viewer.SignedIn() {
			if v.Preview, err = u.opt.Preview(r, d.Shows()); err != nil {
				return err
			}
		}
	}
	if u.opt.Notice != nil {
		if v.Notice, err = u.opt.Notice(r); err != nil {
			return err
		}
	}
	if u.opt.Bar != nil {
		if v.Bar, err = u.opt.Bar(r); err != nil {
			return err
		}
	}
	// Make the whole page first, so that an error in it can still become an error page.
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, "shell", v); err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Language", lang)
	h.Set("Content-Security-Policy", policy)
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Add("Vary", "Cookie, Accept-Language")
	if v.Viewer.SignedIn() {
		h.Set("Cache-Control", "private, no-store")
	} else {
		// The browser keeps the page and asks each time whether it is still the same.
		h.Set("Cache-Control", "private, no-cache")
		if status == http.StatusOK && r.Method == http.MethodGet {
			sum := sha256.Sum256(b.Bytes())
			tag := `"` + hex.EncodeToString(sum[:16]) + `"`
			h.Set("ETag", tag)
			if r.Header.Get("If-None-Match") == tag {
				w.WriteHeader(http.StatusNotModified)
				return nil
			}
		}
	}
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes()) // an error here means that the client left
	return nil
}

// phoneBar is the number of entries that the main bar has on a phone. The others are in the menu of the person.
const phoneBar = 5

// Part is the data of a page that belongs to a page with another address. The entry of the other page in the main bar is then the current one.
type Part interface {
	PartOf() string // the address of the other page
}

// Shower is the data of a page about one thing. A link to the page then has a preview on other networks. The zero reference stands for nothing.
type Shower interface{ Shows() ref.Ref }

// Sharer is the data of a page that has a sheet for sharing and a preview of its own. Both can be empty.
type Sharer interface {
	Sharing() (sheet string, p *Preview)
}

// here says whether a page belongs to an entry of the main bar.
func here(path, link string) bool {
	return path == link || link != "/" && strings.HasPrefix(path, link+"/")
}

// policy lets a page load only files of this site, and no script or style that is inside the page. So a hole in a text of a person cannot run a script.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// framePolicy is for a page in a frame on another site. Each site can show it, and it can do nothing.
const framePolicy = "default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors *"

// Lang returns the language for a request: the one of the person, then of the cookie, then of the browser.
func (u *UI) Lang(r *http.Request) string {
	if l := access.From(r.Context()).Lang; slices.Contains(u.langs, l) {
		return l
	}
	return cmp.Or(u.Asked(r), u.langs[0])
}

// Asked returns the language that the cookie or the browser asks for, or nothing when the shell does not have it. An app gives it to a viewer who has no language, so that the cards on a page are in the language of the page.
func (u *UI) Asked(r *http.Request) string {
	if c, err := r.Cookie("lang"); err == nil && slices.Contains(u.langs, c.Value) {
		return c.Value
	}
	tags, _, err := language.ParseAcceptLanguage(r.Header.Get("Accept-Language"))
	if err != nil || len(tags) == 0 {
		return ""
	}
	_, i, sure := u.match.Match(tags...)
	if sure == language.No {
		return ""
	}
	return u.langs[i]
}

// Word gives the names of the blocks in a text, as "theorem", in the language of a request. It is for doc.View.
func (u *UI) Word(r *http.Request) func(kind string) string {
	return u.WordIn(u.Lang(r))
}

// WordIn is Word for a language. A language that the shell does not have is English.
func (u *UI) WordIn(lang string) func(kind string) string {
	w := u.words[lang]
	if w == nil {
		w = u.words[u.langs[0]]
	}
	return func(kind string) string { return w.must("kind_" + kind) }
}

func theme(r *http.Request) string {
	if c, err := r.Cookie("theme"); err == nil && (c.Value == "dark" || c.Value == "auto") {
		return c.Value
	}
	return "light"
}

// look keeps the language, the time zone and the colours of a browser.
func (u *UI) look(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return errs.Wrap(errs.Invalid, err, "this form is broken")
	}
	keep := func(name, value string) {
		http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: 365 * 24 * 60 * 60, Secure: !u.opt.Insecure, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	if l := r.PostForm.Get("lang"); slices.Contains(u.langs, l) {
		keep("lang", l)
		if v := access.From(r.Context()); v.SignedIn() && u.opt.SaveLang != nil {
			if err := u.opt.SaveLang(r.Context(), v.User, l); err != nil {
				return err
			}
		}
	}
	if z := r.PostForm.Get("zone"); z != "" && u.opt.SaveZone != nil {
		// A person who travels keeps the zone that they have, because the days of their work would change with it.
		if v := access.From(r.Context()); v.SignedIn() && v.Zone == "" {
			if err := u.opt.SaveZone(r.Context(), v.User, z); err != nil {
				return err
			}
		}
	}
	if t := r.PostForm.Get("theme"); t == "light" || t == "dark" || t == "auto" {
		keep("theme", t)
	}
	http.Redirect(w, r, Local(r.PostForm.Get("back"), "/"), http.StatusSeeOther)
	return nil
}

// Local returns an address of this site that came with a request, or the other one when it leads to another site.
func Local(to, other string) string {
	if IsLocalURL(to) {
		return to
	}
	return other
}

// IsLocalURL says whether an address stays on this site.
func IsLocalURL(to string) bool {
	x, err := url.Parse(to)
	if err != nil || x.Scheme != "" || x.Host != "" || strings.ContainsAny(to, "\\\r\n\t") {
		return false
	}
	// A browser reads "//name" and "/\\name" as the address of another site.
	return strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "//") && !strings.HasPrefix(to, "/\\")
}

// ErrorPage is for httpx.Options. A visitor who opens a page for members goes to the sign-in, and then comes back.
func (u *UI) ErrorPage(w http.ResponseWriter, r *http.Request, p httpx.Problem) {
	if p.Status == http.StatusUnauthorized && !access.From(r.Context()).SignedIn() {
		to := u.opt.SignIn
		if r.Method == http.MethodGet {
			to += "?next=" + url.QueryEscape(r.URL.RequestURI())
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	data := struct {
		Status        int
		Text, Request string
	}{p.Status, sentence(p.Title), ""}
	if e, ok := errors.AsType[*errs.Error](p.Err); ok && e.Msg != "" && p.Status < 500 {
		data.Text = u.message(u.Lang(r), e)
	}
	if p.Status >= 500 {
		data.Text, data.Request = u.words[u.Lang(r)].must("error_server"), p.Request
	}
	if err := u.self.show(w, r, p.Status, "error", data, nil); err != nil {
		u.opt.Log.ErrorContext(r.Context(), "ui: the error page failed", "request", p.Request, "err", err)
		http.Error(w, p.Title, p.Status)
	}
}
