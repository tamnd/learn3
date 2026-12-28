package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The solution of an exercise opens after a try, and the person says how the try went.
func TestPractice(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		visitor.Open("/practice").Sees("Sign in")
		visitor.Open("/math/L1/01-lines/exercises").Sees("Hint", "Solution").Misses("Try it")
		visitor.Open("/math/item/exr:meet").Sees("The second equation gives").Misses("Your solution")

		kim.Open("/practice").Is(200).Sees("Your work on exercises is here.")
		kim.Open("/math/L1/01-lines/exercises").Is(200).Misses("Solution", "Hint").Click("Try it").Is(200).Sees("Find the point", "Your solution").Misses("The second equation gives", "Solve the second equation for")
		if !strings.HasSuffix(kim.URL, "/math/item/exr:meet#work") {
			t.Errorf("the work is at %s", kim.URL)
		}
		// Without a text there is nothing to compare.
		kim.Press("Compare with the solution").Is(422).Sees("Write your solution first, or say that it is on paper.", "Find the point")
		kim.Press("Hint", "text", "From the *second* one").Is(200).Sees("Solve the second equation for").Misses("The second equation gives")
		if got := kim.Value("text"); got != "From the *second* one" {
			t.Errorf("the text is %q", got)
		}
		kim.Open("/practice").Sees("Go on with these", "Find the point", "Not finished").Misses("What you did", "Look at these again")
		kim.Open("/math/L1/01-lines/exercises").Click("Go on").Press("Compare with the solution", "text", "It is $(1, 1)$.").Is(200).Sees("It is", "The second equation gives", "How did it go?")
		kim.Press("Right in part").Is(200).Sees("Right in part", "It is", "Try again", "The second equation gives").Misses("How did it go?")
		kim.Open("/practice").Sees("Look at these again", "What you did", "Right in part").Misses("Go on with these")

		// A second try. The first one stays below it.
		kim.Click("Find the point").Click("Try again").Is(200).Sees("Your solution", "One earlier attempt").Misses("The second equation gives")
		kim.Press("I did it on paper").Is(200).Sees("Your solution is on paper.").Press("Right").Is(200).Sees("Right", "One earlier attempt")
		kim.Open("/math/L1/01-lines/exercises").Sees("Solved")
		kim.Open("/practice").Misses("Look at these again")
		kim.Open("/math/item/exr:meet").Click("Delete").Is(200).Sees("Delete this attempt?", "Find the point").Press("Delete").Is(200)
		kim.Open("/math/item/exr:meet").Misses("One earlier attempt")

		// A question has a short answer and no hint. A person can look at it first, and then there is no result.
		kim.Open("/math/item/chk:parallel").Is(200).Misses("Hint", "Two times the first equation is").Press("Show me the solution").Is(200).Sees("You looked at the solution", "Two times the first equation is").Misses("Change the result")

		// Nobody else sees it.
		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/math/item/exr:meet").Is(200).Sees("Compare with the solution").Misses("Right in part")
		lan.Open("/practice").Sees("Your work on exercises is here.")
		lan.Press("Use", "lang", "vi").Open("/math/item/exr:meet").Sees("Lời giải của bạn", "So với lời giải")
	})
}

// Two windows with the same exercise do not lose a text.
func TestPracticeInTwoWindows(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		one := enter(t, site, url, "kim", "Kim")
		two := enterAgain(t, url, "kim")
		one.Open("/math/item/exr:meet").Press("Save for later", "text", "First").Is(200)
		two.Open("/math/item/exr:meet")
		one.Press("Save for later", "text", "From the first window").Is(200)
		two.Press("Save for later", "text", "From the second window").Is(409).Sees("You changed this text on another device.", "From the first window")
		if got := two.Value("text"); got != "From the second window" {
			t.Errorf("the text is %q", got)
		}
		two.Press("Save for later", "text", "Both").Is(200)
		one.Open("/math/item/exr:meet")
		if got := one.Value("text"); got != "Both" {
			t.Errorf("the text is %q", got)
		}
	})
}
