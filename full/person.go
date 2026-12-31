package full

import (
	"context"
	"html/template"
	"net/http"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account/accountweb"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/blog/blogweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/path/pathweb"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/post/postweb"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
	"github.com/tamnd/learn3/want"
	"github.com/tamnd/learn3/want/wantweb"
)

// persona joins what the features know about one person, for the page of the person. A feature that the site does not have is nil.
type persona struct {
	web *ui.Web

	posts    *post.Service
	articles *blog.Service
	paths    *path.Service
	wanted   *want.Service
	known    *progress.Service
	content  *library.Service

	// The last three are made after the pages of the accounts, and are there when the first page is asked for.
	postWeb *postweb.Web
	blogWeb *blogweb.Web
	pathWeb *pathweb.Web
	wantWeb *wantweb.Web
	books   *libraryweb.Web
}

// The most books at the side of the page.
const (
	sideBooks = 6
	bothBooks = 3
)

// shelved is a book on the shelf of a person.
type shelved struct {
	library.Reading
	want.Learned
	URL   string
	Cover ui.Cover
}

// both is a book that the person and the viewer read now.
type both struct {
	Book        ref.Card
	Name        string // of the person
	Their, Mine int    // the sections that they read
	All         int
}

type rack struct {
	Open bool // the viewer can see it
	Own  bool // it is the shelf of the viewer
	Shut bool // nobody but its person can see it

	Now, Learned []shelved
	Sections     int // that the person read
	Readers      template.HTML
}

// learns returns the books that a person reads now, without the ones that they learned.
func (x *persona) learns(ctx context.Context, person id.ID, had []want.Learned) (list []library.Reading, sections int, err error) {
	if x.known == nil {
		return nil, 0, nil
	}
	read, err := x.known.Sections(ctx, access.Viewer{User: person})
	if err != nil {
		return nil, 0, err
	}
	refs := make([]ref.Ref, len(read))
	for i, d := range read {
		refs[i] = d.Section
	}
	all, err := x.content.Reading(ctx, refs)
	for _, b := range all {
		sections += b.Read
		if !slices.ContainsFunc(had, func(l want.Learned) bool { return l.Object == b.Volume && !l.Again }) {
			list = append(list, b)
		}
	}
	return list, sections, err
}

// shelf returns the shelf of a person, as far as the viewer can see it. The covers show how far the person is, and not the viewer.
func (x *persona) shelf(r *http.Request, person id.ID) (d rack, err error) {
	if x.wanted == nil {
		return d, nil
	}
	ctx, v := r.Context(), access.From(r.Context())
	had, open, err := x.wanted.Shelf(ctx, v, person)
	if err != nil || !open {
		return d, err
	}
	d.Open, d.Own = true, v.User == person
	now, sections, err := x.learns(ctx, person, had)
	if err != nil {
		return d, err
	}
	d.Sections = sections
	var things []ref.Ref
	for _, b := range now {
		things = append(things, b.Volume)
	}
	for _, l := range had {
		things = append(things, l.Object)
	}
	covers, err := x.books.Covers(r, things)
	if err != nil {
		return d, err
	}
	cards, err := x.content.Resolve(ctx, v, things)
	if err != nil {
		return d, err
	}
	for _, b := range now {
		if c, ok := covers[b.Volume]; ok {
			c.Part = ui.Percent(b.Read, b.All)
			d.Now = append(d.Now, shelved{Reading: b, URL: cards[b.Volume].URL, Cover: c})
		}
	}
	for _, l := range had {
		if c, ok := covers[l.Object]; ok && !l.Again {
			c.Part, l.At = 100, l.At.In(v.Location())
			d.Learned = append(d.Learned, shelved{Learned: l, URL: cards[l.Object].URL, Cover: c})
		}
	}
	if d.Own {
		who, err := x.wanted.Readers(ctx, v)
		if err != nil {
			return d, err
		}
		if d.Readers, err = x.wantWeb.Readers(r, r.URL.Path+"?show=shelf"); err != nil {
			return d, err
		}
		d.Shut = who == want.Me && d.Readers != "" // on a site of one person there is nothing to choose
	}
	return d, nil
}

// both returns the books that the viewer reads too.
func (x *persona) both(r *http.Request, p access.Person, shelf rack) (out []both, err error) {
	ctx, v := r.Context(), access.From(r.Context())
	if !v.SignedIn() || shelf.Own || len(shelf.Now) == 0 {
		return nil, nil
	}
	had, err := x.wanted.Learned(ctx, v)
	if err != nil {
		return nil, err
	}
	mine, _, err := x.learns(ctx, v.User, had)
	if err != nil {
		return nil, err
	}
	for _, b := range shelf.Now {
		i := slices.IndexFunc(mine, func(m library.Reading) bool { return m.Volume == b.Volume })
		if i >= 0 && len(out) < bothBooks {
			out = append(out, both{Book: ref.Card{Ref: b.Volume, Title: b.Cover.Plain, URL: b.URL}, Name: p.Name, Their: b.Read, Mine: mine[i].Read, All: b.All})
		}
	}
	return out, nil
}

// page returns the parts of the page of a person. A number or a tab is there only when it has something that the viewer can see, so that a page with little looks complete.
func (x *persona) page(r *http.Request, p access.Person) (out accountweb.Parts, err error) {
	ctx, v := r.Context(), access.From(r.Context())
	shelf, err := x.shelf(r, p.ID)
	if err != nil {
		return out, err
	}
	sentences := 0
	if x.posts != nil {
		if sentences, err = x.posts.Count(ctx, v, p.ID); err != nil {
			return out, err
		}
	}
	if len(shelf.Learned)+shelf.Sections+sentences > 0 {
		out.Numbers, err = x.web.Part(r, "numbers", struct {
			Books, Sections, Sentences int
			Shut                       bool
		}{len(shelf.Learned), shelf.Sections, sentences, shelf.Shut && len(shelf.Learned)+shelf.Sections > 0})
		if err != nil {
			return out, err
		}
	}

	out.Main, err = x.lists(r, p, shelf, sentences).show(r, x.web)
	if err == nil && out.Main == "" {
		out.Main, err = x.web.Part(r, "bare", nil)
	}
	if err != nil {
		return out, err
	}

	side := struct {
		Books []shelved
		Both  []both
		More  string // the address of all books
	}{}
	if side.Both, err = x.both(r, p, shelf); err != nil {
		return out, err
	}
	if show := r.URL.Query().Get("show"); show != "shelf" && sentences+len(shelf.Learned) > 0 {
		side.Books = shelf.Learned[:min(len(shelf.Learned), sideBooks)]
	}
	if len(side.Books)+len(side.Both) > 0 {
		side.More = r.URL.Path + "?show=shelf"
		out.Side, err = x.web.Part(r, "beside", side)
	}
	return out, err
}

// lists returns the tabs of the page.
func (x *persona) lists(r *http.Request, p access.Person, shelf rack, sentences int) (t tabs) {
	ctx, v := r.Context(), access.From(r.Context())
	if x.posts != nil {
		t = append(t, tab{
			key:  "understood",
			has:  func() (bool, error) { return sentences > 0, nil },
			show: func() (template.HTML, error) { return x.postWeb.Sentences(r, p.ID) },
		})
	}
	books := tab{
		key:  "shelf",
		has:  func() (bool, error) { return shelf.Own, nil },
		show: func() (template.HTML, error) { return x.web.Part(r, "shelf", shelf) },
	}
	full := len(shelf.Now)+len(shelf.Learned) > 0
	if full {
		books.has = nil
		t = append(t, books)
	}
	if x.posts != nil {
		t = append(t, tab{
			key: "posts",
			has: func() (bool, error) {
				list, err := x.posts.Others(ctx, v, p.ID, 0)
				return len(list.Posts) > 0, err
			},
			show: func() (template.HTML, error) { return x.postWeb.Others(r, p.ID) },
		})
	}
	if x.articles != nil {
		t = append(t, tab{
			key: "articles", area: true,
			has: func() (bool, error) {
				list, err := x.articles.By(ctx, v, p.ID, 0)
				return len(list.Articles) > 0, err
			},
			show: func() (template.HTML, error) { return x.blogWeb.Of(r, p.ID) },
		})
	}
	if x.paths != nil {
		t = append(t, tab{
			key: "paths", area: true,
			has: func() (bool, error) {
				list, err := x.paths.Public(ctx, v, p.ID, 0)
				return len(list.Paths) > 0, err
			},
			show: func() (template.HTML, error) { return x.pathWeb.Of(r, p.ID) },
		})
	}
	if shelf.Open && !full {
		t = append(t, books) // An empty shelf is only for its person, and what they wrote comes first.
	}
	return t
}
