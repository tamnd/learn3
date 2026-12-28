package full_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// One box finds the books and what people wrote, and each person finds only what they can read.
func TestSearch(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/feed").Press("Post", "text", "The determinant tells whether two lines meet. #signs").Is(200)

		// The job brings the books and the texts from before, and then the events bring each change.
		heard := func() {
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		heard()
		if err := site.Search.Fill(t.Context()); err != nil {
			t.Fatal(err)
		}
		heard()
		kim.Open("/notes/new").Press("Done", "title", "My determinants", "text", "Private words about $\\det A$").Is(200)
		lan.Open("/threads/new").Press("Ask", "title", "What is the sign of a determinant?", "text", "It can be less than zero.").Is(200)
		kim.Open("/articles/new").Press("Done", "title", "Determinants in pictures", "text", "An area with a sign.").Is(200)
		heard()

		visitor.Open("/").Click("Search").Is(200).Sees("You can leave out accents.").Press("Search", "q", "determinants").Is(200).
			Sees("Determinant", "From other people", "tells whether two lines meet", "What is the sign of a determinant?").Misses("My determinants", "in pictures", "Your texts")
		visitor.Click("What is the sign of a determinant?").Is(200)
		kim.Open("/search?q=determinants").Is(200).Sees("Your texts", "My determinants", "Private words about", "tells whether", "From other people", "What is the sign").Misses("in pictures")
		kim.Open("/articles/mine").Click("Determinants in pictures").Click("Publish").Press("Publish now").Is(200)
		heard()
		visitor.Open("/search?q=determinants+pictures").Is(200).Sees("Determinants in pictures", "An area with a sign.")

		// The books: a theorem, a formula, words without accents, and a label.
		visitor.Open("/search?q=two+lines").Is(200).Sees("In the books", "Two lines")
		visitor.Open("/search?q=duong+thang").Is(200).Sees("Line")
		visitor.Open("/search?q=exr:meet").Is(200).Sees("Find the point")
		visitor.Open("/search?q=%23signs").Is(200).Sees("#signs")
		visitor.Open("/search?q=%40lan").Is(200).Sees("Lan")
		visitor.Open("/search?q=two+lines&in=books").Is(200).Misses("In the books").Sees("Two lines")
		visitor.Open("/search?q=zebra").Is(200).Sees("Nothing that you can read has these words.")
		visitor.Open("/search?q=determinant+zebra").Is(200).Sees("Nothing has all these words.")
		visitor.Open("/search?q=a&in=none").Is(422)
		visitor.Open("/search?q=a&page=x").Is(404)
		visitor.Press("Use", "lang", "vi").Open("/search?q=hai+duong+thang").Is(200).Sees("Tìm kiếm")

		// A person whom lan blocked does not find lan's question.
		lan.Open("/@kim").Press("Block").Is(200)
		kim.Open("/search?q=sign+determinant").Is(200).Misses("What is the sign of a determinant?")

		resp, err := http.Get(url + "/api/v1/search?q=determinants&in=others") //nolint:noctx // the test server is here
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close() //nolint:errcheck // nothing to do about it
		b, err := io.ReadAll(resp.Body)
		if got := string(b); err != nil || !strings.Contains(got, `"match":"all"`) || !strings.Contains(got, "<mark>") && !strings.Contains(got, `\u003cmark`) || strings.Contains(got, "My determinants") {
			t.Errorf("%v %s", err, got)
		}
	})
}
