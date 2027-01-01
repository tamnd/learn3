// Package share makes the links that open a new post on another network, with a text and an address in it. It is plain data: the server of a site sends nothing to a network, and no script of a network runs on a page. A network learns something only when a person follows its link.
package share

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Network is a place where people write posts.
type Network struct {
	Name  string // as in the settings, "x"
	Title string // for people, "X"

	// Link is the address of a new post, with {text} and {url} in the places of the text and of the address.
	Link string
}

// Text says whether the link takes the text of the person. Some networks take only the address.
func (n Network) Text() bool { return strings.Contains(n.Link, "{text}") }

var networks = []Network{
	{"threads", "Threads", "https://www.threads.com/intent/post?text={text}&url={url}"},
	{"x", "X", "https://x.com/intent/post?text={text}&url={url}"},
	{"bluesky", "Bluesky", "https://bsky.app/intent/compose?text={text}%0A{url}"},
	{"facebook", "Facebook", "https://www.facebook.com/sharer/sharer.php?u={url}"},
	{"linkedin", "LinkedIn", "https://www.linkedin.com/sharing/share-offsite/?url={url}"},
	{"mastodon", "Mastodon", "https://share.joinmastodon.org/#text={text}%0A{url}"}, // the page asks for the server of the person
	{"telegram", "Telegram", "https://t.me/share/url?url={url}&text={text}"},
	{"whatsapp", "WhatsApp", "https://wa.me/?text={text}%0A{url}"},
	{"reddit", "Reddit", "https://www.reddit.com/submit?url={url}&title={text}"},
}

// Networks returns all networks that the package knows.
func Networks() []Network { return slices.Clone(networks) }

// Choose returns the networks with these names, in this order.
func Choose(names ...string) ([]Network, error) {
	out := make([]Network, 0, len(names))
	for _, name := range names {
		i := slices.IndexFunc(networks, func(n Network) bool { return n.Name == name })
		if i < 0 {
			var all []string
			for _, n := range networks {
				all = append(all, n.Name)
			}
			return nil, fmt.Errorf("there is no network %q. The networks are %s", name, strings.Join(all, ", "))
		}
		if slices.Contains(out, networks[i]) {
			return nil, fmt.Errorf("the network %s is in the list two times", name)
		}
		out = append(out, networks[i])
	}
	return out, nil
}

// Fill puts a text and an address into a link that has {text} and {url}. Without a text, the new line between the two goes away too.
func Fill(link, text, address string) string {
	if text = strings.TrimSpace(text); text == "" {
		link = strings.ReplaceAll(link, "{text}%0A", "")
	}
	return strings.NewReplacer("{text}", escape(text), "{url}", escape(address)).Replace(link)
}

// escape writes a space as %20, because a plus is a space only after a question mark.
func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
