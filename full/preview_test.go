package full_test

import (
	"bytes"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
)

var postAddress = regexp.MustCompile(`/posts/[0-9a-z]{13}`)

// A link on another network has a preview with a picture. It shows only what a visitor can read.
func TestPreviews(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		tag := func(page, name string) string {
			t.Helper()
			m := regexp.MustCompile(`<meta (?:property|name)="` + name + `" content="([^"]*)">`).FindStringSubmatch(page)
			if m == nil {
				return ""
			}
			return m[1]
		}
		for _, x := range []struct{ page, title, text string }{
			{"/math/L1", "Lines in the plane", "L1"},
			{"/math/L1/01-lines/02-two-lines", "Two lines", "1.2"},
			{"/@kim", "Kim", "@kim"},
		} {
			status, _, page := fetch(t, url+x.page)
			if status != http.StatusOK || tag(page, "og:title") != x.title || !strings.Contains(tag(page, "og:description"), x.text) || tag(page, "og:url") != url+x.page {
				t.Errorf("%s: %d, title %q, text %q, address %q", x.page, status, tag(page, "og:title"), tag(page, "og:description"), tag(page, "og:url"))
			}
			at := tag(page, "og:image")
			status, header, body := fetch(t, at)
			if status != http.StatusOK || !strings.Contains(header.Get("Cache-Control"), "immutable") {
				t.Fatalf("%s: %d, %s", at, status, header.Get("Cache-Control"))
			}
			p, err := png.DecodeConfig(bytes.NewReader([]byte(body)))
			if err != nil || p.Width != 1200 || p.Height != 630 {
				t.Errorf("%s: %v, %v", at, p, err)
			}
			// An old address still has a picture, but nobody keeps it for long.
			old := regexp.MustCompile(`/posters/[0-9a-f]+/`).ReplaceAllString(at, "/posters/0000000000000000/")
			if status, header, _ := fetch(t, old); status != http.StatusOK || strings.Contains(header.Get("Cache-Control"), "immutable") {
				t.Errorf("%s: %d, %s", old, status, header.Get("Cache-Control"))
			}
			if status, _, _ := fetch(t, strings.Replace(at, "/wide/", "/large/", 1)); status != http.StatusNotFound {
				t.Errorf("a format that does not exist gives %d", status)
			}
		}

		// A post has a preview until its author deletes it.
		kim.Open("/posts/new").Press("Post", "text", "The rank counts what survives.").Is(200)
		_, _, page := fetch(t, url+"/@kim?show=posts")
		post := postAddress.FindString(page)
		_, _, page = fetch(t, url+post)
		picture := tag(page, "og:image")
		if tag(page, "og:title") != "The rank counts what survives." || tag(page, "og:description") != "@kim" {
			t.Errorf("title %q, text %q", tag(page, "og:title"), tag(page, "og:description"))
		}
		if status, _, _ := fetch(t, picture); status != http.StatusOK {
			t.Errorf("%s: %d", picture, status)
		}
		kim.Open(post + "/delete").Press("Delete").Is(200)
		if status, _, _ := fetch(t, picture); status != http.StatusNotFound {
			t.Errorf("the picture of a deleted post gives %d", status)
		}

		// A private note has no picture, also not for its author.
		kim.Open("/notes/new").Press("Done", "title", "My plan", "text", "Only for me").Is(200)
		note := "/posters/0000000000000000/wide/note:" + regexp.MustCompile(`[0-9a-z]{13}`).FindString(kim.URL) + ".png"
		if kim.Open(note); kim.Status != http.StatusNotFound {
			t.Errorf("%s: %d", note, kim.Status)
		}
	})
}
