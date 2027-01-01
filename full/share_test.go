package full_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// Each page about one thing leads to the sheet for sharing. The sheet has the people and groups of a person first, and then the other networks.
func TestShare(t *testing.T) {
	with(t, full.Options{Networks: []string{"mastodon", "facebook"}}, func(t *testing.T, site *full.Site, address string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, address, "kim", "Kim"), enter(t, site, address, "lan", "Lan"), uitest.NewBrowser(t, address)
		text := func(link string) string {
			t.Helper()
			u, err := url.Parse(link)
			if err != nil {
				t.Fatal(err)
			}
			return u.Query().Get("text")
		}
		const page, words = "/math/L1/01-lines/02-two-lines", "Two lines, from Lines in the plane"

		visitor.Open(page).Click("Share this page").Is(200).Sees("Everybody with the link can open this page", "Mastodon", "Save picture").Misses("Threads", "On this site", "New post")
		if got := visitor.Value("text"); got != words {
			t.Errorf("the text is %q", got)
		}
		if got, want := visitor.Link("Mastodon"), "https://share.joinmastodon.org/#text="+strings.ReplaceAll(url.QueryEscape(words+"\n"+address+page), "+", "%20"); got != want {
			t.Errorf("the link is %q, not %q", got, want)
		}
		if got, want := visitor.Link("Facebook"), "https://www.facebook.com/sharer/sharer.php?u="+url.QueryEscape(address+page); got != want {
			t.Errorf("the link is %q, not %q", got, want)
		}
		visitor.Click("Story").Is(200)
		if got := visitor.Link("Save picture"); !strings.Contains(got, "/tall/section:math/L1/01-lines/02-two-lines.png") {
			t.Errorf("the picture is %q", got)
		}
		if status, header, _ := fetch(t, address+visitor.Link("Save picture")); status != 200 || header.Get("Content-Type") != "image/png" {
			t.Errorf("the picture gives %d", status)
		}

		// The talk about an exercise has no link of its own.
		const talk = "/talk?about=section:math/L1/01-lines/exercises&n=1"
		kim.Open(talk).Is(200).Misses("Share this page")
		kim.Press("Comment", "text", "I drew it").Is(200)
		kim.Open(talk).Is(200).Misses("Share this page")

		// The text of the person goes into all links, with a group and a conversation that they are in.
		lan.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "circle").Is(200)
		lan.Open("/direct/new").Press("Send", "to", "kim", "text", "Hello Kim").Is(200)
		sheet := lan.Open(page).Link("Share this page")
		lan.Open(sheet+"&text="+url.QueryEscape("Read & see")).Sees("On this site", "New post", "Topology", "New message")
		want := "Read & see\n" + address + page
		for _, place := range []string{"Topology", "New message"} {
			if got := text(lan.Link(place)); got != want {
				t.Errorf("%s gets %q", place, got)
			}
		}
		lan.Open(lan.Link("Topology")).Is(200)
		if got := lan.Value("text"); got != want {
			t.Errorf("the chat has %q", got)
		}
		lan.Press("Send").Is(200).Sees("Read & see")
		lan.Open(sheet).Click("New post").Is(200).Sees("Two lines")

		// A private thing has only the link and the places where somebody can read it.
		lan.Open("/notes/new").Press("Done", "title", "My plan", "text", "Only for me").Is(200)
		note := "/share?of=note:" + strings.TrimPrefix(strings.SplitN(lan.URL, "?", 2)[0], address+"/notes/")
		lan.Open(note).Is(200).Sees("This page is not public.").Misses("Mastodon", "Save picture", "QR code")
		kim.Open(note).Is(404)
		visitor.Open(note).Is(404)
		visitor.Open("/share").Is(404)
	})
}
