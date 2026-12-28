package full_test

import (
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The timeline has what other people wrote about the current step, about what the step needs, and about what went wrong. Each thing says why it is there.
func TestNearYourStudy(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		heard := func() {
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		const hidden = "A point on a [[line]].\n\n::: spoiler exr:meet\nPut one into the other.\n:::"
		kim, minh, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "minh", "Minh"), enter(t, site, url, "lan", "Lan")
		kim.Open("/articles/new").Press("Done", "title", "No end", "text", "A [[line]] goes on.").Is(200).Click("Publish").Press("Publish now").Is(200)
		kim.Open("/feed").Press("Post", "text", "The [[determinant]] is an area").Is(200)
		minh.Open("/feed").Press("Post", "text", "The [[plane]] is flat").Is(200)
		minh.Open("/feed").Press("Post", "text", hidden).Is(200)
		heard()

		lan.Open("/feed").Click("Near your study").Is(200).Sees("There is no post here yet", "each person has at most two on a page").Misses("is an area")

		// The first step is the section about lines, and the next one is the section about two lines.
		lan.Open("/paths/new?goal=concept:math/determinant").Press("Make the path").Is(200)
		lan.Open("/feed/near").Is(200).Sees("About line, in Determinant", "No end", "A point on a line").Misses("is an area", "is flat")
		lan.Open("/math/L1/01-lines/01-equations").Press("Mark as read").Is(200)
		lan.Open("/feed/near").Sees("About determinant, in Determinant", "is an area", "About line, which your next step in Determinant needs", "No end").Misses("is flat")
		if lan.Has("details", "open") {
			t.Error("the solution is open before the exercise")
		}
		lan.Open("/math/item/exr:meet").Press("I did it on paper").Press("Right").Is(200)
		if !lan.Open("/feed/near").Has("details", "open") {
			t.Error("the solution is not open after the exercise")
		}

		// A post of the person is not there, and an exercise that went wrong brings its concept.
		minh.Open("/math/item/exr:meet").Press("I did it on paper").Press("Not right").Is(200)
		heard()
		minh.Open("/feed/near").Sees("About determinant, which was wrong in an exercise or on a card", "is an area").Misses("is flat", "A point on a line", "No end")

		// Without a path, the next section of the last book is the step.
		hoa := enter(t, site, url, "hoa", "Hoa")
		hoa.Open("/math/L1/01-lines/01-equations").Press("Mark as read").Is(200)
		hoa.Open("/feed/near").Sees("About determinant, in Lines in the plane", "About line, which your next step in Lines in the plane needs").ClickIn("About determinant", "determinant").Is(200).Sees("Determinant")
		hoa.Press("Use", "lang", "vi")
		hoa.Open("/feed/near").Sees("Gần bài học", "Về định thức, trong")

		visitor := uitest.NewBrowser(t, url)
		visitor.Open("/feed").Is(200).Misses("Near your study").Open("/feed/near").Sees("Password")
	})
}
