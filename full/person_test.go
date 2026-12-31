package full_test

import (
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The page of a person shows what the person wrote, and the books only to the people whom the person chose.
func TestPerson(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		const lines, meet = "/math/L1/01-lines/01-equations", "/math/L1/01-lines/02-two-lines"
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)

		// With nothing on it, the page has no empty numbers and no bar of tabs.
		visitor.Open("/@kim").Is(200).Sees("Kim", "There is nothing here yet.").Misses("section read", "Shelf", "Understood", "Posts")
		kim.Open("/@kim").Is(200).Sees("There are no books here yet", "Only you see", "Choose a book").Misses("section read")

		// A person with no books and one post has the post first, and the empty shelf after it.
		minh := enter(t, site, url, "minh", "Minh")
		minh.Open("/posts/new").Press("Post", "text", "Good morning.").Open("/@minh").Sees("Good morning.", "Shelf").Misses("There are no books here yet").Click("Shelf").Sees("There are no books here yet")

		kim.Open(lines).Press("Mark as read").Is(200)
		kim.Open("/posts/new?kind=understood&about=section:math/L1/01-lines/01-equations").Is(200).Press("Post", "text", "A line is an equation.").Is(200)
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}

		// The books are only for the person, and the sentence is for everybody.
		visitor.Open("/@kim").Sees("1 sentence", "A line is an equation.").Misses("section read", "Shelf", "Learns now")
		visitor.Open("/@kim?show=shelf").Is(200).Misses("Learns now", "Lines in the plane 1 of")
		kim.Open("/@kim").Sees("1 section read", "1 sentence", "Only you see the books and the sections", "Understood", "Shelf").Misses("You both learn")
		kim.Click("Shelf").Is(200).Sees("Learns now", "1 of 2 sections", "Only you see").Misses("A line is an equation.")

		// Followers see them after the person said so, and others do not.
		kim.Press("My followers").Is(200).Sees("Learns now", "1 of 2 sections")
		if kim.URL != url+"/@kim?show=shelf" {
			t.Errorf("the choice leads to %s", kim.URL)
		}
		lan.Open(lines).Press("Mark as read").Open(meet).Press("Mark as read").Is(200)
		lan.Open("/@kim").Misses("Shelf", "You both learn")
		lan.Press("Follow").Open("/@kim").Sees("1 section read", "Shelf", "You both learn", "Lines in the plane", "Kim read 1 of 2 sections, and you read 2.").Misses("Only you see")
		visitor.Open("/@kim").Misses("Shelf", "section read")

		// A learned book is at the side of the sentences, and it is not a book of today any more.
		kim.Open("/math/L1").Press("I learned this book").Is(200)
		kim.Open("/@kim?show=shelf").Press("Everybody").Is(200)
		visitor.Open("/@kim").Sees("1 book learned", "Learned", "All books").Click("All books").Is(200).Sees("Learned").Misses("Learns now")
		lan.Open("/@kim").Misses("You both learn")

		// Posts, articles and paths have a tab when there is something in them.
		visitor.Misses("Posts", "Articles", "Paths")
		kim.Open("/posts/new").Press("Post", "text", "Who reads with me?").Is(200)
		kim.Open("/articles/new").Press("Done", "title", "On lines", "text", "Straight.").Click("Publish").Press("Publish now").Is(200)
		visitor.Open("/@kim").Misses("Who reads with me?").Click("Posts").Is(200).Sees("Who reads with me?").Misses("A line is an equation.")
		visitor.Click("Articles").Is(200).Sees("On lines")

		// A person who blocks another one is gone for them, and a wrong value changes nothing.
		kim.Open("/@lan").Press("Block").Is(200)
		lan.Open("/@kim?show=shelf").Is(404)
		kim.Open("/@lan").Misses("Learns now", "There is nothing here yet.")
		if got, _ := kim.Ask("/learn/readers", "who", "friends"); got != 422 {
			t.Errorf("a wrong choice gives %d", got)
		}
		kim.Press("End the block").Open("/settings").Press("Use", "lang", "vi").Open("/@kim").Is(200).Sees("1 cuốn đã học xong", "Kệ sách", "Đã hiểu")
	})
}
