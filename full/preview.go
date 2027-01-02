package full

import (
	"cmp"
	"context"
	"net/http"
	"strings"

	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/poster"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share/shareweb"
	"github.com/tamnd/learn3/ui"
)

// previews makes the cards that other networks show next to a link, and their pictures.
type previews struct {
	site, url string // the name and the address of the site
	cards     ref.Lookup
	creator   func(ctx context.Context, person id.ID) (string, error) // the name on Mastodon
	books     func() *libraryweb.Web                                  // returns nil on a site without books
	frames    bool                                                    // another site can show the things in a frame
}

func (previews) Name() string { return "poster" }

func (p previews) Routes(m *httpx.Mux) {
	poster.Routes(m, p.card)
}

// card is what the picture of a thing shows.
func (p previews) card(r *http.Request, thing ref.Ref) (poster.Card, bool, error) {
	x, ok, err := p.find(r, thing)
	return x.picture, ok, err
}

// preview is a thing as a visitor sees it outside the site.
type preview struct {
	ref.Card
	picture poster.Card
}

func (p previews) find(r *http.Request, thing ref.Ref) (x preview, ok bool, err error) {
	found, err := p.cards(r.Context(), []ref.Ref{thing})
	if err != nil {
		return x, false, err
	}
	if x.Card, ok = found[thing]; !ok {
		return x, false, nil
	}
	c := poster.Card{Look: cover.Of("", x.Heading()), Above: x.Subtitle, Title: x.Heading(), Site: p.site}
	if thing.Kind == ref.User {
		c.Above, c.Title = x.Title, cmp.Or(x.Subtitle, x.Title)
		x.Title, x.Subtitle = c.Title, x.Title
	}
	if books := p.books(); books != nil {
		spots, err := books.Spots(r, []ref.Ref{thing})
		if err != nil {
			return x, false, err
		}
		if s, ok := spots[thing]; ok {
			c.Look, c.Above, c.Under = s.Cover.Look, s.Plain, ""
			switch thing.Kind {
			case ref.Volume:
				c.Above = ""
			case ref.Section:
				c.Under = dots(cmp.Or(s.Number, s.Chapter), s.In)
				if s.In == s.Section {
					c.Under = s.Number
				}
			default:
				c.Under = dots(s.Number, s.Section)
			}
		}
	}
	for _, text := range []*string{&c.Above, &c.Title, &c.Under, &c.Site} {
		if !poster.Can(*text) {
			*text = ""
		}
	}
	c.Title = cmp.Or(c.Title, c.Above, c.Site)
	x.picture = c
	return x, true, nil
}

// dots puts the parts of a line next to each other.
func dots(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// Preview is the function for the option of the shell.
func (p previews) Preview(r *http.Request, thing ref.Ref) (*ui.Preview, error) {
	x, ok, err := p.find(r, thing)
	if err != nil || !ok {
		return nil, err
	}
	site := httpx.Site(r, p.url)
	out := &ui.Preview{Title: x.Heading(), Text: x.Subtitle, URL: site + x.URL, Picture: site + x.picture.URL(poster.Wide, thing)}
	out.Width, out.Height = poster.Wide.Size()
	if p.frames {
		out.Embed = shareweb.OEmbed(site, x.URL, thing.Kind)
	}
	if x.Author != 0 {
		out.Creator, err = p.creator(r.Context(), x.Author)
	}
	return out, err
}
