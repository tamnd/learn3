package full_test

import (
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The page Learn has the books that a person reads, what they want to learn, and what they learned.
func TestLearn(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		heard := func() {
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)

		// A visitor has no list, and the pages of the books have no button for it.
		visitor.Open("/learn").Sees("Sign in")
		visitor.Open("/math/L1").Is(200).Misses("To learn", "I learned this book")

		// A person who read nothing sees where to start.
		kim.Open("/learn").Is(200).Sees("You have no open book", "Find a book", "Nothing is on your list", "Start here", "What the colours say").Misses("Learned")

		// The button on the page of a book, and the same thing twice.
		kim.Open("/math/L1").Press("To learn").Is(200).Sees("On your list").Misses("To learn")
		kim.Open("/learn").Is(200).Sees("Lines in the plane").Misses("Nothing is on your list")
		kim.Open("/math/concepts/determinant").Press("To learn").Is(200).Sees("On your list")
		kim.Open("/math/item/exr:meet").Press("To learn").Is(200).Sees("On your list")

		// The search, and the own words.
		kim.Open("/learn").Click("Add").Is(200).Press("Find", "q", "two lines").Is(200).Sees("Two lines")
		kim.Open("/learn/add?q=nowhere+at+all").Sees("Nothing in the books has this name")
		kim.Press("Add", "title", "A talk about rank", "address", "ftp://example.org").Is(422).Sees("n address begins with https://")
		if got := kim.Value("title"); got != "A talk about rank" {
			t.Errorf("the form lost the title: %q", got)
		}
		kim.Press("Add", "title", "A talk about rank", "address", "https://www.example.org/talk").Is(200).Sees("A talk about rank", "example.org", "Find the point")

		// The first section makes the book an open book, and it leaves the list. So do the concepts of the section.
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		kim.Open("/math/item/exr:meet").Press("I did it on paper").Press("Right").Is(200)
		heard()
		kim.Open("/learn").Is(200).Sees("Lines in the plane", "1 of 2", "A talk about rank").Misses("You have no open book", "Determinant", "Find the point")
		kim.Open("/math/L1").Misses("On your list", "To learn")

		// The menu of the book says that a person learned it, and takes it back.
		kim.Press("I learned this book").Is(200).Sees("Learned in ")
		kim.Open("/learn").Sees("Learned", "You have no open book").Misses("1 of 2")
		kim.Open("/math/L1").Press("Learn it again").Is(200).Misses("Learned in ")
		kim.Open("/learn").Sees("1 of 2", "Learned")
		kim.Open("/learn/learned").Is(200).Sees("Lines in the plane")
		kim.Open("/math/L1").Press("I learned this book").Press("I did not learn it yet").Is(200).Sees("I learned this book")
		kim.Open("/learn/learned").Sees("You have no learned book yet")

		// Nobody sees the list of another person, and a wrong value changes nothing.
		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/learn").Misses("A talk about rank")
		kim.Open("/learn").Press("Remove from the list").Is(200).Sees("Nothing is on your list")
		lan.Press("Use", "lang", "vi").Open("/learn").Is(200).Sees("Kệ sách của tôi")
	})
}

// A thing on the list says if the person is ready for it.
func TestReadyFor(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/math/concepts/determinant").Press("To learn").Is(200)
		kim.Open("/learn").Is(200).Misses("Ready", "After ")
		kim.Open("/math/L1/01-lines/01-equations").Press("Mark as read").Is(200)
		kim.Open("/learn").Is(200).Sees("Ready", "Determinant")
	})
}

// A person sends a book to a friend from the sheet for sharing. The friend hears of it, adds it to their list, and the sender does not see the answer.
func TestSend(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/share?of=volume:math/L1").Is(200).Click("List of a friend").Is(200).Sees("Send to a friend", "Lines in the plane", "You have none yet").Misses("@lan")
		kim.Press("Send", "to", "lan").Is(422).Sees("ou can send this only to a person who follows you")
		kim.Press("Send", "to", "nobody").Is(422).Sees("here is no person with this user name")

		// Two people who follow each other are friends, and so are the members of one group.
		kim.Open("/@lan").Press("Follow").Is(200)
		kim.Open("/learn/send?thing=volume:math/L1").Misses("@lan")
		lan.Open("/@kim").Press("Follow").Is(200)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		minh.Open(kim.URL).Press("Join").Is(200)
		kim.Open("/learn/send?thing=volume:math/L1").Sees("Lan @lan", "Minh @minh").PressIn("@lan", "Send to Lan").Is(200).Sees("It is on its way", "Sent")
		minh.Open("/learn/send?thing=volume:math/L1").Misses("@lan")
		if status := minh.Script("/learn/send", "thing", "volume:math/L1", "to", "lan"); status != 422 {
			t.Errorf("a person who is no friend gets %d", status)
		}

		hears(t, site)
		lan.Open("/notifications").Sees("Kim sent you something to learn").ClickOn("Kim sent you something to learn").Is(200).Sees("Sent to you", "Kim sent it to you")
		lan.Press("Add Lines in the plane").Is(200).Sees("Lines in the plane").Misses("Sent to you")

		// A no looks the same to the sender.
		kim.Open("/learn/send?thing=concept:math/determinant").PressIn("@lan", "Send to Lan").Is(200)
		lan.Open("/learn").Press("No to Determinant").Is(200).Misses("Determinant", "Sent to you")
		kim.Open("/learn/send?thing=concept:math/determinant").Sees("Sent")

		// A person who blocked somebody gets nothing from them.
		if status := lan.Script("/people/kim", "do", "block"); status >= 400 {
			t.Fatalf("the block gives %d", status)
		}
		kim.Open("/learn/send?thing=section:math/L1/01-lines").Misses("@lan")
		if status := kim.Script("/learn/send", "thing", "section:math/L1/01-lines", "to", "lan"); status != 422 {
			t.Errorf("a blocked person gets %d", status)
		}
		kim.Open("/learn/send?thing=post:1").Is(404)
	})
}
