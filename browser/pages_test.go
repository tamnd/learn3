package browser

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/account"
)

// things fill a site, so that each kind of page has something to show. A name in braces is the id of an earlier thing.
var things = []struct{ who, name, to, body string }{
	{"kim", "post", "posts", `{"text": "Two lines meet in one point. #geometry $a^2+b^2$"}`},
	{"lan", "", "posts", `{"text": "Not when they are parallel.", "reply_to": "{post}"}`},
	{"lan", "", "posts", `{"text": "Which chapter is next?", "poll": {"choices": ["One", "Two"], "days": 7}}`},
	{"lan", "", "posts", `{"text": "I keep this one.", "quote": "{post}"}`},
	{"kim", "", "lists", `{"name": "Geometers", "public": true}`},
	{"lan", "", "reports", `{"object": "post:{post}", "reason": "spam", "note": "A test"}`},
	{"kim", "note", "notes", `{"title": "Lines", "text": "See @thm:one-point. $x$"}`},
	{"kim", "", "notes/{note}/shares", `{}`},
	{"kim", "draft", "drafts", `{"title": "What is a line?", "text": "A line has no width.", "slug": "what-is-a-line"}`},
	{"kim", "", "drafts/{draft}/publish", `{"version": 1}`},
	{"kim", "", "practice", `{"exercise": "exercise:math/exr:meet", "text": "They meet at one point."}`},
	{"kim", "", "review/cards", `{"sources": ["stmt:math/thm:one-point"]}`},
	{"lan", "thread", "threads", `{"title": "When do lines meet?", "text": "I look for a rule.", "tried": "I drew two of them.", "about": "concept:math/line"}`},
	{"kim", "", "threads/{thread}/comments", `{"text": "When they are not parallel."}`},
	{"kim", "", "paths", `{"title": "To determinants", "goals": ["concept:math/determinant"]}`},
	{"kim", "group", "groups", `{"name": "Topology", "template": "community"}`},
	{"lan", "", "groups/{group}/join", `{}`},
	{"kim", "chat", "groups/{group}/channels", `{"name": "Books", "kind": "chat"}`},
	{"kim", "", "groups/{group}/channels", `{"name": "Exercises", "kind": "forum"}`},
	{"kim", "plan", "groups/{group}/channels", `{"name": "Weeks", "kind": "plan"}`},
	{"kim", "shelf", "groups/{group}/channels", `{"name": "Texts", "kind": "shelf"}`},
	{"lan", "message", "chat/{chat}/messages", `{"name": "Chapter 1", "text": "Who has the book?"}`},
	{"kim", "", "chat/{chat}/messages", `{"name": "Chapter 1", "text": "I have it.", "reply": "{message}"}`},
	{"lan", "talk", "direct", `{"to": ["kim"]}`},
	{"lan", "", "chat/{talk}/messages", `{"text": "Hello Kim"}`},
	{"kim", "", "meetings", `{"channel": "{plan}", "title": "Chapter 1", "starts": "{soon}", "minutes": 60, "zone": "Europe/Berlin"}`},
	{"kim", "", "shelf/{shelf}", `{"thing": "note:{note}"}`},
}

// TestPages goes to each kind of page that a link reaches, first as the owner of the site and then as a visitor, and checks it.
func TestPages(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := map[string]*page{"kim": s.enter(t, "kim", "Kim", account.Owner), "lan": s.enter(t, "lan", "Lan", account.Member)}
	ids := []string{"{soon}", time.Now().Add(48 * time.Hour).UTC().Format("2006-01-02T15:00:00Z")}
	for _, x := range things {
		p := people[x.who]
		fill := strings.NewReplacer(ids...)
		type answer struct {
			Status int    `json:"status"`
			ID     string `json:"id"`
			Text   string `json:"text"`
		}
		got := run[answer](p, fmt.Sprintf(`fetch('/api/v1/' + %s, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: %s}).then(async r => { const text = await r.text(); let id = ''; try { id = JSON.parse(text).id || '' } catch {} return {status: r.status, id, text} })`, quote(fill.Replace(x.to)), quote(fill.Replace(x.body))))
		if got.Status >= 300 {
			t.Fatalf("POST %s: %d %s", x.to, got.Status, got.Text)
		}
		if x.name != "" {
			ids = append(ids, "{"+x.name+"}", got.ID)
		}
	}
	if err := s.App.Bus().Drain(t.Context()); err != nil {
		t.Fatal(err)
	}

	t.Run("owner", func(t *testing.T) { people["kim"].walk(t) })
	t.Run("visitor", func(t *testing.T) { s.visitor(t).walk(t) })
}

var (
	named  = regexp.MustCompile(`\b[0-9a-z]{13}\b|(concepts|item|tags|join)/[^/?]+|@[a-z]+`)
	valued = regexp.MustCompile(`=[^&]*`)
)

// walk opens the first page, then one page of each kind that its links go to, then one of each kind behind those, and so on. Some windows share the work.
func (p *page) walk(t *testing.T) {
	const windows = 4
	known := map[string]bool{"/": true}
	start := []string{"/", "/embed/section/math/L1/01-lines/01-equations"} // no page has a link to a frame
	for step, now := 0, start; len(now) > 0; step++ {
		links := make([][]string, len(now))
		t.Run(fmt.Sprint(step), func(t *testing.T) {
			for i := range min(windows, len(now)) {
				t.Run(fmt.Sprint(i), func(t *testing.T) {
					t.Parallel()
					w := p.s.window(t, p.ctx).open("/")
					for k := i; k < len(now); k += windows {
						if w.isPage(p.s.url + now[k]) {
							links[k] = w.open(now[k]).check().pages()
						}
					}
				})
			}
		})
		now = nil
		for _, l := range slices.Concat(links...) {
			at := strings.TrimPrefix(l, p.s.url)
			kind := valued.ReplaceAllString(named.ReplaceAllString(at, "$1"), "")
			if !known[kind] {
				known[kind] = true
				now = append(now, at)
			}
		}
	}
	t.Logf("%d kinds of links", len(known))
	if len(known) < 40 {
		t.Error("the links do not lead to the pages of the site")
	}
}

// pages gives the addresses of this site that the page has a link to.
func (p *page) pages() []string {
	return run[[]string](p, `[...document.querySelectorAll('a[href]')].map(e => new URL(e.getAttribute('href'), location).href.split('#')[0]).filter(a => a.startsWith(location.origin))`)
}

// isPage tells a page from a file.
func (p *page) isPage(address string) bool {
	return run[bool](p, fmt.Sprintf(`fetch(%s).then(r => { r.body?.cancel(); return r.headers.get('Content-Type').startsWith('text/html') && !r.headers.has('Content-Disposition') })`, quote(address)))
}
