package full_test

import (
	"encoding/json/v2"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

var discovered = regexp.MustCompile(`<link rel="alternate" type="application/json\+oembed" href="([^"]+)"`)

// Another site shows a thing in a frame. The frame is the same for everybody, and it has nothing that only some people can read.
func TestEmbed(t *testing.T) {
	with(t, full.Options{SignUp: account.Open}, func(t *testing.T, site *full.Site, address string) {
		install(t, site)
		kim, visitor := enter(t, site, address, "kim", "Kim"), uitest.NewBrowser(t, address)

		kim.Open("/paths/new?q=determ").Click("Determinant").Is(200).Press("Make the path").Is(200)
		path := strings.TrimPrefix(kim.URL, address)
		route := "/embed/path/" + strings.TrimPrefix(path, "/paths/")
		visitor.Open(route).Is(404).Sees("This is not here any more.")
		kim.Open(route).Is(404).Sees("This is not here any more.")
		kim.Open(path+"/edit").Press("Save", "title", "The exam in June", "public", "true").Is(200)

		kim.Open(equations).Press("Mark as read").Is(200)
		kim.Open(equations).Press("Save", "text", "Each line has an equation.").Is(200)
		kim.Open("/share/card?kind=sentence&about=section:math/L1/01-lines/01-equations")
		card := made(t, kim, "name", "1")
		off := made(t, kim.Open("/share/card?kind=sentence&about=section:math/L1/01-lines/01-equations"), "name", "")

		for _, x := range []struct{ page, frame, title string }{
			{"/math/L1", "/embed/volume/math/L1", "Lines in the plane"},
			{"/math/L1/01-lines/02-two-lines", "/embed/section/math/L1/01-lines/02-two-lines", "Two lines"},
			{"/math/concepts/determinant", "/embed/concept/math/determinant", "Determinant"},
			{path, route, "The exam in June"},
			{card, "/embed" + card, "Each line has an equation."},
			{off, "/embed" + off, "Each line has an equation."},
		} {
			_, _, page := fetch(t, address+x.page)
			link := discovered.FindStringSubmatch(page)
			if link == nil {
				t.Errorf("%s does not say that it has a frame", x.page)
				continue
			}
			status, header, text := fetch(t, html.UnescapeString(link[1]))
			var got struct {
				Version string `json:"version"`
				Type    string `json:"type"`
				Title   string `json:"title"`
				Author  string `json:"author_name"`
				HTML    string `json:"html"`
				Width   int    `json:"width"`
				Height  int    `json:"height"`
			}
			if err := json.Unmarshal([]byte(text), &got); err != nil || status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "application/json") {
				t.Fatalf("%s: %d, %v, %s", link[1], status, err, text)
			}
			if got.Version != "1.0" || got.Type != "rich" || !strings.Contains(got.Title, x.title) || !strings.Contains(got.HTML, `<iframe src="`+address+x.frame+`"`) || got.Width != 560 || got.Height != 200 {
				t.Errorf("%s: %+v", x.page, got)
			}
			if want := map[bool]string{true: "Kim"}[x.page == card]; got.Author != want {
				t.Errorf("%s: the name is %q, want %q", x.page, got.Author, want)
			}

			status, header, frame := fetch(t, address+x.frame)
			policy := header.Get("Content-Security-Policy")
			if status != http.StatusOK || !strings.Contains(policy, "frame-ancestors *") || !strings.Contains(policy, "form-action 'none'") || strings.Contains(policy, "script") || header.Get("X-Frame-Options") != "" || header.Get("Set-Cookie") != "" {
				t.Errorf("%s: %d, %v", x.frame, status, header)
			}
			if !strings.Contains(frame, x.title) || !strings.Contains(frame, `href="`+x.page+`"`) || strings.Contains(frame, "<form") || strings.Contains(frame, "<script") || strings.Contains(frame, "Kim") != (x.page == card) {
				t.Errorf("%s: %s", x.frame, frame)
			}
			// A person with an account sees what everybody sees.
			if kim.Open(x.frame); kim.Text != visitor.Open(x.frame).Text {
				t.Errorf("%s: Kim sees %q, and a visitor sees %q", x.frame, kim.Text, visitor.Text)
			}
		}

		// What people write, and what is not for visitors, has no frame.
		kim.Open("/posts/new").Press("Post", "text", "The rank counts what survives.").Is(200)
		_, _, page := fetch(t, address+"/@kim?show=posts")
		post := postAddress.FindString(page)
		if _, _, page := fetch(t, address+post); discovered.MatchString(page) {
			t.Error("the page of a post says that it has a frame")
		}
		for _, f := range []string{"/embed/post/" + strings.TrimPrefix(post, "/posts/"), "/embed/volume/math/L9", "/embed/nothing/x", "/embed/s/nothing"} {
			visitor.Open(f).Is(404).Sees("This is not here any more.", "Open on")
		}
		kim.Open("/share/links").PressIn("Each line has an equation.", "Turn off").Is(200)
		gone := 0
		for _, c := range []string{card, off} {
			if status, _, _ := fetch(t, address+"/embed"+c); status == http.StatusNotFound {
				gone++
			}
		}
		if gone != 1 {
			t.Errorf("%d frames are gone after one link is off", gone)
		}

		visitor.Open("/embed/volume/math/L1?lang=vi").Sees("Mở trên")
		if _, _, page := fetch(t, address+"/embed/volume/math/L1?theme=dark"); !strings.Contains(page, `data-theme="dark"`) {
			t.Error("the frame has no dark colours")
		}

		about := "url=" + url.QueryEscape(address+"/math/L1")
		for q, want := range map[string]int{
			about: 200, about + "&maxwidth=300": 200, about + "&maxheight=400": 200,
			about + "&format=xml": 501, about + "&maxheight=100": 404, about + "&maxwidth=100": 404,
			"": 404, "url=https://other.example.org/math/L1": 404, "url=" + url.QueryEscape(address+post): 404, "url=" + url.QueryEscape(address+"/nothing"): 404,
		} {
			status, _, text := fetch(t, address+"/oembed?"+q)
			if status != want || strings.Contains(q, "maxwidth=300") && !strings.Contains(text, `"width":300`) {
				t.Errorf("/oembed?%s: %d, want %d: %s", q, status, want, text)
			}
		}

		// The sheet has the text for a page of your own.
		visitor.Open("/share?of=section:math/L1/01-lines/02-two-lines").Is(200).Sees("Show it on your own page", "<iframe src=")
		visitor.Open("/share?of=post:" + strings.TrimPrefix(post, "/posts/")).Is(200).Misses("Show it on your own page")
	})
}
