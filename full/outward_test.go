package full_test

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/tamnd/learn3/crosspost"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/outside"
)

// appPassword is an app password of Bluesky.
const appPassword = "abcd-efgh-ijkl-mnop"

// networks stands for the servers of Bluesky and Mastodon. Everybody can connect an account there.
type networks struct {
	mu    sync.Mutex
	posts []string // the texts that arrived, with the name of the server
}

func (n *networks) answer(r *http.Request) (kind, text string) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	got := func(server, text string) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.posts = append(n.posts, server+": "+text)
	}
	form, _ := url.ParseQuery(string(body))
	switch r.URL.Path {
	case "/xrpc/com.atproto.server.createSession":
		var in struct{ Identifier string }
		_ = json.Unmarshal(body, &in, json.MatchCaseInsensitiveNames(true))
		text = `{"accessJwt": "jwt", "did": "did:plc:` + strings.ReplaceAll(in.Identifier, ".", "-") + `", "handle": "` + in.Identifier + `"}`
	case "/xrpc/com.atproto.repo.uploadBlob":
		text = `{"blob": {"$type": "blob"}}`
	case "/xrpc/com.atproto.repo.putRecord":
		var in struct {
			Repo   string
			Record struct{ Text string }
		}
		_ = json.Unmarshal(body, &in, json.MatchCaseInsensitiveNames(true))
		got("Bluesky", in.Record.Text)
		text = `{"uri": "at://` + in.Repo + `/app.bsky.feed.post/1"}`
	case "/api/v1/apps":
		text = `{"client_id": "learn", "client_secret": "the secret of this site"}`
	case "/oauth/token":
		text = `{"access_token": "the key for the account"}`
	case "/api/v1/accounts/verify_credentials":
		text = `{"username": "kim"}`
	case "/api/v1/statuses":
		got("Mastodon", form.Get("status"))
		text = `{"url": "https://example.social/@kim/1"}`
	default:
		text = `{}`
	}
	return "application/json", text
}

// connected returns options for a site that can send posts to these networks.
func (n *networks) connected(opt full.Options) full.Options {
	opt.URL, opt.Key = "https://learn.example", bytes.Repeat([]byte{7}, crosspost.KeySize)
	opt.Outside = &outside.Client{HTTP: &http.Client{Transport: abroad(n.answer)}}
	return opt
}

// A person connects an account on two other networks, and chooses for each post if it goes there too.
func TestOtherNetworks(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		// The runs for the databases are parallel, so each has its own networks.
		far := new(networks)
		site, url := serve(t, d, far.connected(full.Options{NoLimits: true}))
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/posts/new").Misses("Post there too")
		kim.Open("/settings").Click("Your other accounts").Is(200).Sees("Post there too")

		// A wrong form keeps the name, and never the password.
		kim.Press("Connect Bluesky", "name", "kim.bsky.social", "password", "my real password").Is(422).Sees("This is not an app password.")
		if kim.Value("name") != "kim.bsky.social" || strings.Contains(kim.Text, "my real password") || kim.Value("password") != "" {
			t.Error("the form does not have what it must have after an error")
		}
		kim.Press("Connect Bluesky", "name", "kim.bsky.social", "password", appPassword).Is(200).Sees("The account is connected.", "kim.bsky.social").Misses("Connect Bluesky")

		// The server of the person sends them back with a code.
		kim.Press("Connect Mastodon", "server", "example.social").Is(200).Sees("Go to example.social", "It cannot read your messages")
		there := kim.Link("Go to example.social")
		state := regexp.MustCompile(`[?&]state=([\w-]+)`).FindStringSubmatch(there)
		if !strings.HasPrefix(there, "https://example.social/oauth/authorize?") || state == nil {
			t.Fatalf("the address is %q", there)
		}
		lan.Open("/settings/networks/mastodon/back?code=good&state=" + state[1]).Sees("This did not work. Begin again.")
		kim.Open("/settings/networks/mastodon/back?code=good&state="+state[1]).Is(200).Sees("The account is connected.", "@kim@example.social")
		kim.Open("/settings/networks/mastodon/back?error=access_denied").Is(200).Sees("You did not allow it, so nothing changed.")

		// The switches are off at first. A post that only some people can read stays here.
		kim.Open("/posts/new").Press("Post", "text", "Only here.").Is(200)
		kim.Open("/posts/new").Sees("Post there too").Press("Post", "text", "For a few.", "audience", "followers", "also", "bluesky").Is(422).Sees("Only a post to everybody can go to other networks.")
		kim.Open("/posts/new").Press("Post", "text", "Two lines meet, by @thm:one-point.\n\n::: spoiler\nAt the point three.\n:::", "also", "bluesky").Is(200).Sees("Your post is here.")
		kim.Open("/settings/networks").Sees("Sent from here", "Goes out soon")
		if err := site.Crosspost.Deliver(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(far.posts) != 1 || !strings.HasPrefix(far.posts[0], "Bluesky: Two lines meet, by ") || strings.Contains(far.posts[0], "three") || strings.Contains(far.posts[0], "thm:") {
			t.Errorf("the other networks have %q", far.posts)
		}
		kim.Open("/settings/networks").Sees("See it there").Misses("Goes out soon")

		// A post that waits does not go out when its author removes the key.
		kim.Open("/posts/new").Press("Post", "text", "To the other one.", "also", "mastodon").Is(200)
		kim.Open("/posts/new")
		if status := kim.Script("/settings/networks/mastodon/delete"); status >= 400 {
			t.Errorf("to remove the key gives %d", status)
		}
		kim.Press("Post", "text", "The form was open.", "also", "mastodon").Is(200).Sees("Your post is here, but it did not go to the other networks.")
		kim.Open("/settings/networks").Press("Remove the key for Bluesky").Is(200).Sees("The key is removed here.").Misses("kim.bsky.social")
		if err := site.Crosspost.Deliver(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(far.posts) != 1 {
			t.Errorf("the other networks have %q", far.posts)
		}
		kim.Open("/posts/new").Misses("Post there too")
	})
}
