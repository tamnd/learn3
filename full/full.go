// Package full joins all features into one app. The binary learn3 is this package with a server around it.
//
// Read New to see how the features know each other. A program that needs only some of them can copy it and leave the others out.
package full

import (
	"context"
	"embed"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/account/accountweb"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/blob/blobapi"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/blog/blogapi"
	"github.com/tamnd/learn3/blog/blogweb"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc/docapi"
	"github.com/tamnd/learn3/doc/mathml"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/list"
	"github.com/tamnd/learn3/list/listapi"
	"github.com/tamnd/learn3/list/listweb"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/moderate"
	"github.com/tamnd/learn3/moderate/moderateapi"
	"github.com/tamnd/learn3/moderate/moderateweb"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/note/noteapi"
	"github.com/tamnd/learn3/note/noteweb"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/post/postapi"
	"github.com/tamnd/learn3/post/postweb"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/react/reactapi"
	"github.com/tamnd/learn3/react/reactweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/tag"
	"github.com/tamnd/learn3/tag/tagapi"
	"github.com/tamnd/learn3/tag/tagweb"
	"github.com/tamnd/learn3/ui"
)

// Options has the settings of an installation.
type Options struct {
	DB      *db.DB
	Log     *slog.Logger
	Version string

	// Name is the name of the site.
	Name string

	// URL is the address of the site, as https://learn.example. Without it there are no passkeys and no links by mail.
	URL string

	// Mail sends letters to people. It must return at once, as mail.Queue does. Without it, or without URL, people have no mail address.
	Mail mail.Sender

	// Files keeps the pictures. Without it, posts and people have no pictures.
	Files blob.Store

	// SignUp says who can make an account. The default is by invite.
	SignUp account.SignUpMode

	// Insecure lets a browser sign in over plain HTTP. It is for a test on your own computer.
	Insecure bool

	// Proxies has the addresses of the proxies in front of the server, whose X-Forwarded-For is true.
	Proxies []netip.Prefix

	// Limit is the number of requests that one address or person can send, 300 in a minute when nil.
	Limit *httpx.Limiter

	// NoLimits switches off all limits of speed, and the limits for new accounts. It is for tests.
	NoLimits bool

	// More has features of your own. They get the same database and the same address.
	More []learn3.Feature
}

// Site is the app and the services that a command of the binary needs.
type Site struct {
	App      *learn3.App
	Accounts *account.Service
	Library  *library.Service
}

//go:embed pages words
var files embed.FS

// New joins the features.
func New(opt Options) (*Site, error) {
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.Limit == nil {
		opt.Limit = &httpx.Limiter{PerMinute: 300, Burst: 100}
	}
	// The features have their own numbers for nil.
	var speed *pace.Limiter
	var newcomers *post.Newcomers
	var newAuthors *blog.Newcomers
	if opt.NoLimits {
		opt.Limit, speed, newcomers, newAuthors = nil, &pace.Limiter{PerMinute: 1e6, Burst: 1e6}, &post.Newcomers{}, &blog.Newcomers{}
	}
	// The services and the app need each other. These functions wait for the app, which is there before the first request.
	var app *learn3.App
	cards := func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) { return app.Cards(ctx, refs) }
	export := func(ctx context.Context, person id.ID, w io.Writer) error { return app.Export(ctx, person, w) }

	ids, err := id.NewSource(0, time.Now)
	if err != nil {
		return nil, err
	}
	math, err := mathml.New(nil)
	if err != nil {
		return nil, err
	}
	var pictures *blob.Pictures
	if opt.Files != nil {
		if pictures, err = blob.NewPictures(opt.DB, blob.Options{Store: opt.Files, IDs: ids}); err != nil {
			return nil, err
		}
	}
	accounts, err := account.New(opt.DB, account.Options{
		Pictures: pictures,
		SignUp:   opt.SignUp,
		URL:      opt.URL,
		Mail:     opt.Mail,
		Site:     opt.Name,
		IDs:      ids,
		Math:     math,
		Pace:     speed,
		Erase:    func(ctx context.Context, person id.ID) error { return app.Erase(ctx, person) },
	})
	if err != nil {
		return nil, err
	}
	accountAPI := accountapi.New(accounts, accountapi.Options{Insecure: opt.Insecure, Cards: cards, Export: export})

	features := []learn3.Feature{accounts, accountAPI}
	if pictures != nil {
		features = append(features, pictures, blobapi.New(pictures))
	}
	// A post asks the moderators, and the moderators know the posts.
	var moderators *moderate.Service
	posts, err := post.New(opt.DB, post.Options{
		Pictures: pictures, People: accounts, Follows: accounts.Following, Cards: cards, Subject: subject, Math: math, IDs: ids, Pace: speed, Newcomers: newcomers,
		MayWrite: func(ctx context.Context, v access.Viewer) error { return moderators.MayWrite(ctx, v) },
		Looks: func(ctx context.Context, v access.Viewer, object ref.Ref) (bool, error) {
			return moderators.Looks(ctx, v, object)
		},
	})
	if err != nil {
		return nil, err
	}
	content, err := library.New(opt.DB, library.Options{Subjects: subjects, Math: math, IDs: ids})
	if err != nil {
		return nil, err
	}
	notes, err := note.New(opt.DB, note.Options{People: accounts, Cards: cards, Names: content.Olds, Subject: subject, Math: math, IDs: ids, Pace: speed})
	if err != nil {
		return nil, err
	}
	articles, err := blog.New(opt.DB, blog.Options{
		People: accounts, Follows: accounts.Following, Cards: cards, Names: content.Names, Subject: subject, Math: math, IDs: ids, Pace: speed, Newcomers: newAuthors,
		MayWrite: func(ctx context.Context, v access.Viewer) error { return moderators.MayWrite(ctx, v) },
	})
	if err != nil {
		return nil, err
	}
	moderators, err = moderate.New(opt.DB, moderate.Options{People: accounts, Cards: cards, IDs: ids, Things: map[ref.Kind]moderate.Things{ref.Post: posts, ref.User: accounts, ref.Note: notes, note.SharedKind: notes, ref.Article: articles}})
	if err != nil {
		return nil, err
	}

	var moderateWeb *moderateweb.Web
	shell, err := ui.New(ui.Options{
		Name: opt.Name, People: accounts.People, Insecure: opt.Insecure, Log: opt.Log,
		SaveLang: func(ctx context.Context, person id.ID, lang string) error {
			return accounts.Edit(ctx, person, account.Edit{Lang: &lang})
		},
		Notice: func(r *http.Request) (template.HTML, error) { return moderateWeb.Notice(r) },
	})
	if err != nil {
		return nil, err
	}
	docAPI := docapi.New(docapi.Options{Subject: subject, Math: math, Cards: cards, Word: func(ctx context.Context) func(string) string {
		return shell.WordIn(access.From(ctx).Lang)
	}})
	reactions, err := react.New(opt.DB, react.Options{Cards: cards, People: accounts, IDs: ids, Pace: speed})
	if err != nil {
		return nil, err
	}
	reactWeb, err := reactweb.New(reactions, shell)
	if err != nil {
		return nil, err
	}
	// A post or an article can begin with the text of a note.
	begin := func(r *http.Request, from string) (title, text string, err error) {
		x, _ := id.Parse(from) // no note has the id zero
		c, err := notes.Extract(r.Context(), access.From(r.Context()), x)
		return c.Title, c.Text, err
	}
	postWeb, err := postweb.New(posts, shell, postweb.Options{React: reactWeb.React, Starts: content.Starts, Begin: begin, Report: true})
	if err != nil {
		return nil, err
	}
	blogWeb, err := blogweb.New(articles, shell, blogweb.Options{URL: opt.URL, React: reactWeb.React, Write: "/posts/new", Begin: begin, Report: true})
	if err != nil {
		return nil, err
	}
	pages, err := shell.Web("full", files)
	if err != nil {
		return nil, err
	}
	accountWeb, err := accountweb.New(accounts, accountAPI, shell, accountweb.Options{
		Cards: cards, Export: true, Feed: true, Scopes: func() []string { return app.Scopes() }, Lists: true, Report: true, Home: "/feed",
		More: func(r *http.Request, person id.ID) (template.HTML, error) {
			list, err := articles.By(r.Context(), access.From(r.Context()), person, 0)
			if err != nil {
				return "", err
			}
			return tabs(pages, r, len(list.Articles) > 0, func() (template.HTML, error) { return postWeb.Of(r, person) }, func() (template.HTML, error) { return blogWeb.Of(r, person) })
		},
	})
	if err != nil {
		return nil, err
	}
	noteWeb, err := noteweb.New(notes, shell, noteweb.Options{URL: opt.URL, Post: "/posts/new", Article: "/articles/new", Report: true})
	if err != nil {
		return nil, err
	}
	moderateWeb, err = moderateweb.New(moderators, shell, moderateweb.Options{
		People: accounts.Anybody, Cards: cards,
		Show: map[ref.Kind]func(r *http.Request, object ref.Ref) (template.HTML, error){ref.Post: postWeb.Inspect, ref.Note: noteWeb.Inspect, ref.Article: blogWeb.Inspect},
		Closed: func(r *http.Request, handle, password string) (id.ID, error) {
			return accounts.Closed(r.Context(), handle, password, accountapi.Device(r.Context(), r.UserAgent()))
		},
	})
	if err != nil {
		return nil, err
	}
	tags, err := tag.New(opt.DB, tag.Options{People: accounts, Things: []ref.Kind{ref.Post, ref.Note, ref.Article}})
	if err != nil {
		return nil, err
	}
	// The posts with a tag, or about a theorem. A post can have an old name of the theorem.
	about := func(thing ref.Ref) post.Find {
		return func(ctx context.Context, v access.Viewer, before id.ID) ([]id.ID, id.ID, error) {
			names, err := content.Names(ctx, thing)
			if err != nil {
				return nil, 0, err
			}
			return tags.Objects(ctx, v, names, ref.Post, before)
		}
	}
	tagWeb, err := tagweb.New(tags, shell, tagweb.Options{Write: "/posts/new", Posts: func(r *http.Request, t ref.Ref) (template.HTML, error) {
		list, err := articles.About(r.Context(), access.From(r.Context()), t, 0)
		if err != nil {
			return "", err
		}
		return tabs(pages, r, len(list.Articles) > 0, func() (template.HTML, error) { return postWeb.Found(r, about(t)) }, func() (template.HTML, error) { return blogWeb.Tagged(r, t) })
	}})
	if err != nil {
		return nil, err
	}
	lists, err := list.New(opt.DB, list.Options{People: accounts, IDs: ids})
	if err != nil {
		return nil, err
	}
	listWeb, err := listweb.New(lists, accounts, shell, listweb.Options{Find: accounts.Find, Posts: postWeb.By})
	if err != nil {
		return nil, err
	}
	contentWeb, err := libraryweb.New(content, shell, libraryweb.Options{Write: "/posts/new", Note: "/notes/new", Notes: noteWeb.Margin, Articles: blogWeb.About, Posts: func(r *http.Request, thing ref.Ref) (template.HTML, error) {
		return postWeb.About(r, thing, about(thing))
	}})
	if err != nil {
		return nil, err
	}
	postAPI := postapi.New(posts, postapi.Options{Find: accounts.Find, List: lists.Members, About: about, Tagged: func(name string) (post.Find, error) {
		t, err := tag.Read(name)
		return about(t), err
	}})

	app, err = learn3.New(learn3.Config{
		DB: opt.DB, Log: opt.Log, Name: opt.Name, Version: opt.Version,
		HTTP: httpx.Options{Authenticate: who(accountAPI, shell), ErrorPage: shell.ErrorPage, Proxies: opt.Proxies, Limit: opt.Limit},
	}, append(append(features, opt.More...), shell, docAPI, accountWeb, posts, postAPI, postWeb, reactions, reactapi.New(reactions), reactWeb, lists, listapi.New(lists, accounts.Find), listWeb, tags, tagapi.New(tags), tagWeb, moderators, moderateapi.New(moderators), moderateWeb, content, contentWeb, notes, noteapi.New(notes), noteWeb, articles, blogapi.New(articles), blogWeb, home{pages, accounts})...)
	if err != nil {
		return nil, err
	}
	return &Site{app, accounts, content}, nil
}

// tabs joins the posts and the articles of a person or a tag. Both lists have pages, so a page shows only one of them. When there are no articles, there are only the posts.
func tabs(web *ui.Web, r *http.Request, has bool, posts, articles func() (template.HTML, error)) (template.HTML, error) {
	show := r.URL.Query().Get("show")
	if !has && show != "articles" {
		return posts()
	}
	d := struct {
		Articles bool
		List     template.HTML
	}{Articles: show == "articles"}
	var err error
	if !d.Articles {
		if d.List, err = posts(); err != nil {
			return "", err
		}
		d.List = template.HTML(strings.TrimSpace(string(d.List))) //nolint:gosec // it is the HTML of the other feature
		// A person who writes only articles has them on the page at once.
		d.Articles = d.List == "" && show == "" && !r.URL.Query().Has("before")
	}
	if d.Articles {
		if d.List, err = articles(); err != nil {
			return "", err
		}
	}
	return web.Part(r, "tabs", d)
}

// subject is the subject of a reference that does not name one.
const subject = "math"

// subjects has the subjects that a site can have.
var subjects = []string{subject, "physics", "chemistry", "biology"}

// home is the first page. A member goes to the timeline.
type home struct {
	web      *ui.Web
	accounts *account.Service
}

func (home) Name() string { return "home" }

func (h home) Routes(m *httpx.Mux) {
	m.Page("GET /{$}", func(w http.ResponseWriter, r *http.Request) error {
		if access.From(r.Context()).SignedIn() {
			http.Redirect(w, r, "/feed", http.StatusSeeOther)
			return nil
		}
		return h.web.Show(w, r, "home", struct{ Open bool }{h.accounts.Mode() != account.Closed})
	})
}

// who finds the person of a request. Someone who chose no language in the settings has the one that the browser asks for, so that the cards on a page are in the language of the page.
func who(accounts *accountapi.API, shell *ui.UI) func(*http.Request) (access.Viewer, error) {
	return func(r *http.Request) (access.Viewer, error) {
		v, err := accounts.Authenticate(r)
		if v.Lang == "" {
			v.Lang = shell.Asked(r)
		}
		return v, err
	}
}
