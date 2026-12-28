package full_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

func TestArticles(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		visitor := uitest.NewBrowser(t, url)
		lan.Open("/articles").Is(200).Sees("There are no articles here yet.")
		lan.Open("/articles/mine").Sees("You have no articles yet.").Click("Write an article")
		lan.Press("Done").Is(200).Sees("You have no articles yet.").Click("Write an article")
		lan.Press("Done", "title", "What is a $k$ line?", "text", "A [[line]] is straight. #lines").Is(200).Sees("A draft. Only you can read it.", "A line is straight.")
		mine := strings.TrimPrefix(lan.URL, url)

		// Only the author sees a draft.
		kim.Open(mine).Is(404)
		visitor.Open(mine).Is(404)
		visitor.Open(mine + "/edit").Sees("Password")
		lan.Open("/articles/mine").Sees("draft")
		visitor.Open("/articles").Is(200).Misses("straight")

		// The form asks for the details. A wrong one leaves the others as they were.
		lan.Open(mine).Click("Publish").Is(200).Sees("This article explains", "Line")
		lan.Press("Publish now", "summary", "All about lines.", "canonical", "no address").Is(422).Sees("This is not an address")
		if got := lan.Value("summary"); got != "All about lines." {
			t.Errorf("the form lost the summary: %q", got)
		}
		lan.Press("Publish now", "canonical", "", "slug", "lines", "about", "concept:math/line", "licence", "CC-BY-4.0").Is(200)
		if lan.URL != url+"/@lan/lines" {
			t.Fatalf("the article is at %s", lan.URL)
		}
		lan.Sees("Lan", "This article explains", "Line", "CC BY").Misses("Report")

		// Everybody can read it, and it is on all pages where a reader looks for it.
		visitor.Open("/@lan/lines").Is(200).Sees("A line is straight.").Misses("Edit")
		visitor.Open(mine).Is(200)
		if visitor.URL != url+"/@lan/lines" {
			t.Errorf("the number leads to %s", visitor.URL)
		}
		visitor.Open("/articles").Sees("All about lines.")
		visitor.Open("/articles?by=lan").Sees("Articles of Lan", "All about lines.")
		visitor.Open("/articles?about=concept:math/line").Is(200).Sees("All about lines.")
		visitor.Open("/articles?about=concept:math/nothing").Is(404)
		visitor.Open("/articles?about=line").Is(404)
		visitor.Open("/@lan").Sees("Posts", "Articles", "All about lines.")
		visitor.Open("/@lan?show=posts").Sees("There is nothing here yet.").Misses("All about lines.")
		visitor.Open("/tags/lines").Sees("All about lines.")
		visitor.Open("/articles?about=concept:math/line").Click("To the concept").Sees("Articles", "All about lines.")
		visitor.Open("/lan/lines").Is(404)
		visitor.Open("/@lan/other").Is(404)
		kim.Open("/articles/followed").Misses("All about lines.")
		kim.Open("/@lan").Press("Follow").Open("/articles/followed").Sees("All about lines.")
		kim.Open("/@lan/lines").Click("Write a post about it").Is(200).Sees("What is a")

		// A change is private until the author publishes it.
		lan.Open(mine).Click("Edit").Press("Done", "text", "A [[line]] never ends.").Is(200).Sees("Readers do not see your last changes yet.", "never ends")
		visitor.Open("/@lan/lines").Sees("is straight").Misses("never ends")
		lan.Click("Publish").Press("Publish the changes", "slug", "what-is-a-line").Is(200).Sees("never ends", "changed on")

		// The old address leads to the new one.
		visitor.Open("/@lan/lines").Is(200).Sees("never ends")
		if visitor.URL != url+"/@lan/what-is-a-line" {
			t.Errorf("the old address leads to %s", visitor.URL)
		}

		// Another device was faster.
		first, second := lan.Open(mine).Click("Edit"), enterAgain(t, url, "lan")
		second.Open(mine+"/edit").Press("Done", "text", "Second.").Is(200)
		first.Press("Done", "text", "First.").Is(409).Sees("The text from the other device", "Second.", "First.")
		first.Press("Done").Is(200).Sees("First.")

		// A moderator reads a report and hides it.
		kim.Open("/@lan/what-is-a-line").Click("Report").Is(200)

		lan.Open(mine).Press("Make it a draft again").Is(200).Sees("A draft.")
		visitor.Open("/@lan/what-is-a-line").Is(404)
		lan.Click("Delete").Is(200).Click("Keep it").Click("Delete").Press("Delete").Is(200).Sees("You have no articles yet.")
		lan.Open(mine).Is(404)
	})
}

func TestScheduledArticle(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/articles/new").Press("Done", "title", "Later", "text", "Words.").Is(200).Click("Publish")
		kim.Press("Schedule").Is(422).Sees("Choose a day and a time")
		kim.Press("Schedule", "when", "2001-01-01T10:00").Is(422).Sees("This time is over")
		if got := kim.Value("when"); got != "2001-01-01T10:00" {
			t.Errorf("the form has the time %q", got)
		}
	})
}

// The page has the data that other sites and search engines read.
func TestArticleHead(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/articles/new").Press("Done", "title", `The "best" </script> title`, "text", "One **strong** word.").Is(200).Click("Publish").Press("Publish now", "slug", "best").Is(200)
		resp, err := http.Get(url + "/@kim/best")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		page := string(b)
		for _, want := range []string{`<link rel="canonical" href="` + url + `/@kim/best">`, `<meta property="og:type" content="article">`, `<meta name="description" content="One strong word.">`, `"@type":"Article"`} {
			if !strings.Contains(page, want) {
				t.Errorf("the page has no %s", want)
			}
		}
		if strings.Contains(page, "</script> title") {
			t.Error("a title can end the data")
		}
	})
}
