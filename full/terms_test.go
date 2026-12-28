package full_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A concept has one page, whatever word a person writes for it. The page has all texts about it, and then some about the concepts next to it.
func TestConceptTags(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		heard := func() {
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		get := func(path string) string {
			t.Helper()
			resp, err := http.Get(url + path) //nolint:noctx // the test server is here
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close() //nolint:errcheck // nothing to do about it
			b, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("%s: %d %s %v", path, resp.StatusCode, b, err)
			}
			return string(b)
		}
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)

		kim.Open("/feed").Press("Post", "text", "All about the [[định thức]] #định-thức").Is(200)
		lan.Open("/threads/new").Press("Ask", "title", "What is the sign for?", "text", "The [[determinant]] can be less than zero. #signs").Is(200)
		lan.Open("/feed").Press("Post", "text", "Every [[plane]] is flat").Is(200)
		kim.Open("/articles/new").Press("Done", "title", "Lines without end", "text", "A [[line]] and its [[determinant]].").Is(200).Click("Publish").Press("Publish now", "about", "concept:math/determinant").Is(200)
		heard()

		// Both words lead to the page of the concept, and the question is there without being asked about it.
		visitor.Open("/math/concepts/determinant").Is(200).Sees("All about the", "What is the sign for?", "Lines without end").Misses("is flat", "Close to this")
		visitor.Open("/questions?about=concept:math/determinant").Is(200).Sees("What is the sign for?")
		visitor.Open("/math/concepts/line").Is(200).Misses("Lines without end").Sees("Close to this", "All about the", "About determinant", "What is the sign for?", "Every plane is flat", "About plane")
		visitor.ClickIn("About plane", "Every plane is flat").Is(200)

		// The page of all tags has the concepts first.
		visitor.Open("/tags").Is(200).Sees("Concepts", "Determinant 2 people", "Plane 1 person", "Other tags", "#signs 1 person", "#định-thức 1 person").Misses("Line 1 person")
		visitor.Click("#định-thức").Is(200).Sees("The books have a concept with this name.", "All about the").Click("Determinant").Is(200).Sees("It needs")
		visitor.Open("/tags/signs").Is(200).Sees("What is the sign for?").Misses("The books have a concept")
		visitor.Open("/tags/signs?show=posts").Is(200).Sees("There is nothing here yet.").Click("Questions").Is(200).Sees("What is the sign for?")

		// A program finds the same.
		if got := get("/api/v1/concepts"); !strings.Contains(got, `"concept:math/plane"`) || strings.Contains(got, `"concept:math/line"`) || !strings.Contains(got, `"people":2`) {
			t.Errorf("the concepts are %s", got)
		}
		for query, want := range map[string]string{"words=dinh": "[[determinant]]", "words=lines&exact=true": "[[line]]"} {
			if got := get("/api/v1/concepts/find?" + query); strings.Count(got, `"ref"`) != 1 || !strings.Contains(got, `"write":"`+want+`"`) || !strings.Contains(got, `"place":"Lines in the plane"`) {
				t.Errorf("%s gives %s", query, got)
			}
		}
		if got := get("/api/v1/concepts/find?words=lin&exact=true"); strings.Contains(got, `"ref"`) {
			t.Errorf("a part of a name gives %s", got)
		}

		visitor.Press("Use", "lang", "vi").Open("/tags").Is(200).Sees("Khái niệm", "Định thức 2 người", "Các thẻ khác")
		visitor.Open("/math/concepts/line").Is(200).Sees("Gần với khái niệm này", "Về định thức")

		// A deleted text goes away from all these pages.
		lan.Open("/questions/yours").Click("What is the sign for?").Click("Delete").Press("Delete").Is(200)
		heard()
		visitor.Press("Dùng", "lang", "en").Open("/math/concepts/determinant").Is(200).Misses("What is the sign for?")
		visitor.Open("/tags").Sees("Determinant 1 person").Misses("#signs")
	})
}
