package full_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/outside"
)

// abroad stands for all other sites. It gets a request and returns the kind of its answer and the answer.
type abroad func(r *http.Request) (kind, text string)

func (a abroad) RoundTrip(r *http.Request) (*http.Response, error) {
	kind, text := a(r)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(strings.NewReader(text)), Request: r}, nil
}

// The page of a person shows their pages on other sites, and public texts carry their name on Mastodon.
func TestPlaces(t *testing.T) {
	github := abroad(func(r *http.Request) (string, string) {
		return "text/html", `<a href="https://learn.example/@kim" rel="nofollow me">learn.example/@kim</a>`
	})
	withDB(t, full.Options{NoLimits: true, URL: "https://learn.example", Outside: &outside.Client{HTTP: &http.Client{Transport: github}}}, func(t *testing.T, d *db.DB, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/settings").Sees("links back to https://learn.example/@kim", "also add learn.example in your settings")
		kim.Press("Save", "link", "http://github.com/kim").Is(422).Sees("This is not the address of a page, as https://github.com/kim.")
		if got := kim.Value("link"); got != "http://github.com/kim" {
			t.Errorf("the form has %q", got)
		}
		kim.Press("Save", "link", "github.com/kim", "mastodon", "kim@example.social").Is(200).Sees("Your profile is saved.")
		if got := kim.Value("mastodon"); got != "@kim@example.social" {
			t.Errorf("the name on Mastodon is %q", got)
		}
		const proof = "That page links back, so both belong to one person"
		lan.Open("/@kim").Sees("github.com/kim").Misses(proof)
		if err := site.Accounts.Prove(t.Context()); err != nil {
			t.Fatal(err)
		}
		lan.Open("/@kim").Sees(proof)
		if _, _, text := fetch(t, url+"/@kim"); !strings.Contains(text, `<a href="https://github.com/kim" rel="me nofollow noopener ugc">`) {
			t.Error("the link on the page of Kim has no rel=me")
		}

		const creator = `<meta name="fediverse:creator" content="@kim@example.social">`
		kim.Open("/posts/new").Press("Post", "text", "The rank counts what survives.").Is(200)
		lan.Open("/posts/new").Press("Post", "text", "The sign of a permutation.").Is(200)
		for who, want := range map[string]bool{"kim": true, "lan": false} {
			_, _, list := fetch(t, url+"/@"+who+"?show=posts")
			_, _, text := fetch(t, url+postAddress.FindString(list))
			if strings.Contains(text, "og:title") == false || strings.Contains(text, creator) != want || strings.Contains(text, "fediverse:creator") != want {
				t.Errorf("the post of %s has the name on Mastodon: %v, want %v", who, !want, want)
			}
		}
	})
}
