package full_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/webpush/pushtest"
)

// everyone has the readers of a public text. The empty name is a visitor.
const everyone = "kim lan minh -"

// raced says that the race detector is on.
var raced bool

// TestNobodyReadsMore opens each GET route of the site with each id of the site as each person, and looks in the answers for texts that this person may not read. Each text on the site has one word that no other text has. Each reader must also find the word on some page, so the test cannot pass with empty pages.
//
// The rules of one row are the same on both databases, which access.TestWhereIsCanRead checks. This test looks for a page that forgets to ask them, so SQLite is enough.
func TestNobodyReadsMore(t *testing.T) {
	if raced {
		t.Skip("the race detector needs some minutes for all these pages, and this test is not about work at the same time")
	}
	box := new(mailtest.Box)
	e := new(ears)
	withDB(t, new(networks).connected(full.Options{NoLimits: true, Mail: box, Push: new(pushtest.Box), More: []learn3.Feature{e}}), func(t *testing.T, d *db.DB, site *full.Site, _ string) {
		if d.Dialect().Name() != "sqlite" {
			t.Skip("SQLite is enough")
		}
		install(t, site)
		s := &secrets{things: &things{pageTimes: enterAll(t, site), wrote: map[string][]string{}}, readers: map[string]string{}}
		s.hide(box)
		hears(t, site)
		for _, m := range regexp.MustCompile(`/moderation/cases/(\w+)`).FindAllStringSubmatch(s.request("kim", "GET", "/moderation/queue", "").Body.String(), -1) {
			s.ids = append(s.ids, m[1])
		}

		var pages []string
		for _, pattern := range e.mux.Patterns() {
			address, ok := strings.CutPrefix(pattern, "GET ")
			if !ok || closed.MatchString(address) {
				continue
			}
			for page := range s.pages(address) {
				pages = append(pages, page)
			}
			if address = strings.TrimSuffix(address, "{$}"); strings.Contains(address, "{") {
				continue // these pages take no other thing in the query
			}
			for _, q := range s.queries() {
				pages = append(pages, address+"?"+q)
			}
		}

		type hit struct{ word, who string }
		found := map[hit]string{}
		var lock sync.Mutex
		var wg sync.WaitGroup
		work := make(chan string)
		for range 8 {
			wg.Go(func() {
				for page := range work {
					_, visitor := s.read("", page)
					for _, who := range people {
						h, text := s.read(who, page)
						if c := h.Get("Cache-Control"); text != visitor && !strings.Contains(c, "private") && !strings.Contains(c, "no-store") {
							t.Errorf("%q gets another answer than a visitor on %s, and a cache may keep it: %q", who, page, c)
						}
						where := fmt.Sprint(h)
						for word := range s.readers {
							if strings.Contains(text, word) || strings.Contains(where, word) {
								lock.Lock()
								if h := (hit{word, who}); found[h] == "" || len(page) < len(found[h]) {
									found[h] = page
								}
								lock.Unlock()
							}
						}
					}
				}
			})
		}
		for _, page := range pages {
			work <- page
		}
		close(work)
		wg.Wait()

		t.Logf("%d pages, %d texts", len(pages), len(s.readers))
		for _, word := range slices.Sorted(maps.Keys(s.readers)) {
			for _, who := range people {
				name := who
				if who == "" {
					name = "-"
				}
				may, page := slices.Contains(strings.Fields(s.readers[word]), name), found[hit{word, who}]
				if page != "" && !may {
					t.Errorf("%q finds %s on %s", who, word, page)
				}
				if page == "" && may {
					t.Errorf("%q does not find %s on any page", who, word)
				}
			}
		}
	})
}

// secrets is a site where each text has a word that shows who may read it.
type secrets struct {
	*things
	readers map[string]string // the names of the people who may read the text with a word
	refs    []string          // the things with their kinds
}

// is makes a text with a new word.
func (s *secrets) is(word, readers string) string {
	s.t.Helper()
	word = "zq" + word + "zq"
	if _, ok := s.readers[word]; ok {
		s.t.Errorf("two texts have the word %s", word)
	}
	s.readers[word] = readers
	return "A knot " + word
}

// make sends a new thing and keeps its id. It does not keep codes, because a code opens a page for everybody who has it.
func (s *secrets) make(who, route, kind string, in fields) string {
	s.t.Helper()
	m := s.do(who, route, in)
	thing := fmt.Sprint(m["id"])
	s.refs = append(s.refs, kind+":"+thing)
	return thing
}

// hide puts the texts on the site. Lan is a member of the hidden group of Kim, and Minh is not. Kim is the owner of the site.
func (s *secrets) hide(box *mailtest.Box) {
	s.t.Helper()
	const theorem, exercise = "stmt:math/thm:one-point", "exercise:math/exr:meet"
	s.do("lan", "PUT /account/people/following/kim", nil)
	address := "zqmailkimzq@" + strings.ToLower(path.Base(s.t.Name())) + ".example"
	s.readers["zqmailkimzq"] = "kim"
	s.do("kim", "POST /account/mail", fields{"address": address, "password": secret})
	s.do("", "POST /account/mail/confirm", fields{"code": path.Base(box.Link(s.t, address))})
	s.do("lan", "POST /account/tokens", fields{"name": s.is("token", "lan"), "scopes": []string{"posts:read"}, "days": 5})

	// Posts.
	s.make("kim", "POST /posts", "post", fields{"text": s.is("public", everyone)})
	near := s.make("kim", "POST /posts", "post", fields{"text": s.is("near", "kim lan"), "audience": "followers", "poll": fields{"choices": []string{s.is("choice", "kim lan"), "No"}, "days": 2}})
	s.make("lan", "POST /posts", "post", fields{"text": s.is("nearreply", "kim lan"), "reply_to": near})
	s.do("lan", "PUT /reactions", fields{"object": "post:" + near, "what": "👍"})
	lost := s.make("lan", "POST /posts", "post", fields{"text": s.is("lost", "")})
	s.do("lan", "DELETE /posts/"+lost, nil)
	list := s.make("kim", "POST /lists", "list", fields{"name": s.is("list", "kim"), "about": s.is("listabout", "kim")})
	s.do("kim", "PUT /lists/"+list+"/people/lan", nil)

	// An account on another network.
	s.readers["zqbsky"] = "lan"
	s.form("lan", "/settings/networks/bluesky", "name", "zqbsky.bsky.social", "password", appPassword)

	// Articles.
	s.make("kim", "POST /drafts", "article", fields{"title": s.is("draft", "kim"), "slug": "draft", "text": s.is("drafttext", "kim"), "summary": s.is("summary", "kim"), "lang": "en"})
	article := s.do("kim", "POST /drafts", fields{"title": s.is("article", everyone), "slug": "on-knots", "text": s.is("articletext", everyone), "lang": "en"})
	s.do("kim", "POST /drafts/"+fmt.Sprint(article["id"])+"/publish", fields{"version": article["version"]})
	s.refs = append(s.refs, "article:"+fmt.Sprint(article["id"]))
	next := s.do("kim", "GET /drafts/"+fmt.Sprint(article["id"]), nil)
	s.do("kim", "PATCH /drafts/"+fmt.Sprint(article["id"]), fields{"text": s.is("nexttext", "kim"), "version": next["version"]})

	// The work of one person.
	note := s.make("kim", "POST /notes", "note", fields{"title": s.is("note", "kim"), "text": s.is("notetext", "kim") + " about [[math/line]]"})
	s.do("kim", "POST /notes/"+note+"/shares", fields{})
	bin := s.make("lan", "POST /notes", "note", fields{"title": s.is("bin", "lan"), "text": "A knot."})
	s.do("lan", "DELETE /notes/"+bin, nil)
	s.make("kim", "POST /paths", "path", fields{"steps": []fields{{"ref": exercise, "note": s.is("stepnote", "kim")}}, "title": s.is("path", "kim"), "why": s.is("why", "kim")})
	s.make("lan", "POST /paths", "path", fields{"steps": []fields{{"ref": exercise}}, "title": s.is("publicpath", everyone), "public": true})
	for _, who := range []string{"kim", "lan"} {
		s.make(who, "POST /practice", "attempt", fields{"exercise": exercise, "text": s.is("attempt"+who, who), "do": "compare"})
	}

	// Questions.
	thread := s.make("lan", "POST /threads", "thread", fields{"title": s.is("thread", everyone), "text": s.is("threadtext", everyone), "about": theorem, "lang": "en"})
	s.do("minh", "POST /reports", fields{"object": "thread:" + thread, "reason": "other", "note": s.is("report", "kim minh")})
	comment := s.make("minh", "POST /threads/"+thread+"/comments", "comment", fields{"text": s.is("gone", "")})
	s.do("minh", "DELETE /comments/"+comment, nil)

	// The hidden group.
	const both = "kim lan"
	group := s.make("kim", "POST /groups", "group", fields{"name": s.is("group", both), "template": "circle"})
	s.do("kim", "PATCH /groups/"+group, fields{"door": "hidden", "about": s.is("groupabout", both), "rules": s.is("rules", both)})
	code := fmt.Sprint(s.do("kim", "POST /groups/"+group+"/invites", fields{"uses": 5})["code"])
	s.do("lan", "POST /groups/"+group+"/join", fields{"code": code, "agree": true})
	s.readers[code] = "kim"
	role := fmt.Sprint(s.do("kim", "POST /groups/"+group+"/roles", fields{"name": s.is("role", both), "rights": []string{"pin"}})["id"])
	room := map[string]string{}
	for _, kind := range []string{"chat", "forum", "news", "plan", "shelf"} {
		room[kind] = s.make("kim", "POST /groups/"+group+"/channels", "channel", fields{"name": s.is(kind, both), "kind": kind})
	}
	s.make("lan", "POST /chat/"+room["chat"]+"/messages", "message", fields{"name": s.is("topic", both), "text": s.is("message", both)})
	s.do("lan", "DELETE /messages/"+s.make("lan", "POST /chat/"+room["chat"]+"/messages", "message", fields{"name": "Old", "text": s.is("oldmessage", "")}), nil)
	hook := fmt.Sprint(s.do("kim", "POST /chat/"+room["chat"]+"/hooks", fields{"name": s.is("hook", "kim")})["id"])
	asked := s.make("lan", "POST /threads", "thread", fields{"title": s.is("forumthread", both), "text": s.is("forumtext", both), "channel": room["forum"], "lang": "en"})
	s.make("kim", "POST /threads/"+asked+"/comments", "comment", fields{"text": s.is("forumreply", both)})
	news := s.make("kim", "POST /posts", "post", fields{"text": s.is("newspost", both), "channel": room["news"]})
	s.make("lan", "POST /posts", "post", fields{"text": s.is("newsreply", both), "reply_to": news})
	s.make("kim", "POST /paths", "path", fields{"steps": []fields{{"ref": exercise}}, "title": s.is("groupplan", both), "channel": room["plan"]})
	lent := s.make("kim", "POST /notes", "note", fields{"title": s.is("lent", both), "text": s.is("lenttext", both)})
	s.make("kim", "POST /shelf/"+room["shelf"], "entry", fields{"thing": "note:" + lent})
	s.make("kim", "POST /meetings", "meeting", fields{"channel": room["plan"], "title": s.is("meeting", both), "place": s.is("place", both), "note": s.is("agenda", both), "starts": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339), "minutes": 60, "zone": "UTC"})

	s.readers["zqcallzq"] = both
	study := s.make("kim", "POST /groups/"+group+"/study", "room", fields{"address": "https://call.example.org/zqcallzq"})
	s.do("kim", "PUT /study/"+study+"/here", fields{"doing": "read"})

	// A channel of the group that only its owner sees.
	lair := s.make("kim", "POST /groups/"+group+"/channels", "channel", fields{"name": s.is("lair", "kim"), "kind": "chat"})
	s.do("kim", "PUT /channels/"+lair+"/rules", fields{"rules": []fields{{"allow": []string{}, "deny": []string{"view"}}}})
	s.make("kim", "POST /chat/"+lair+"/messages", "message", fields{"name": s.is("lairtopic", "kim"), "text": s.is("lairtext", "kim")})

	// A group of Minh that everybody can find, but not read.
	other := s.make("minh", "POST /groups", "group", fields{"name": "Knots", "template": "circle"})
	s.do("minh", "PATCH /groups/"+other, fields{"door": "listed"})
	den := s.make("minh", "POST /groups/"+other+"/channels", "channel", fields{"name": s.is("den", "minh"), "kind": "chat"})
	s.make("minh", "POST /chat/"+den+"/messages", "message", fields{"name": s.is("dentopic", "minh"), "text": s.is("dentext", "minh")})

	// A conversation. The owner of the site reads only the message that somebody reported.
	talk := s.make("lan", "POST /direct", "channel", fields{"to": []string{"minh"}})
	s.make("lan", "POST /chat/"+talk+"/messages", "message", fields{"text": s.is("direct", "lan minh")})
	s.do("minh", "POST /direct/"+talk+"/accept", nil)
	bad := s.make("lan", "POST /chat/"+talk+"/messages", "message", fields{"text": s.is("reported", "kim lan minh")})
	s.do("minh", "POST /reports", fields{"object": "message:" + bad, "reason": "spam"})

	s.ids = nil
	for _, r := range s.refs {
		s.ids = append(s.ids, r[strings.Index(r, ":")+1:])
	}
	for _, room := range append(slices.Collect(maps.Values(room)), lair, den, talk) {
		for _, who := range []string{"kim", "minh"} {
			list, _ := s.quiet(who, "/api/v1/chat/"+room+"/topics")["items"].([]any)
			for _, x := range list {
				s.ids = append(s.ids, fmt.Sprint(x.(fields)["id"]))
			}
		}
	}
	var pictures, kinds, keys []string
	for _, r := range s.refs {
		kind, key, _ := strings.Cut(r, ":")
		pictures, kinds, keys = append(pictures, r+".png"), append(kinds, kind), append(keys, key)
	}
	slices.Sort(kinds)
	s.known = map[string][]string{
		"{handle}": {"@kim", "@lan", "@minh", "kim", "lan", "minh"}, "{who}": {"@kim", "@lan", "@minh"}, "{$}": {""}, "{list}": {"followers", "following"},
		"{slug}": {"on-knots", "draft"}, "{n}": {"1", "2"}, "{step}": {"1"}, "{role}": {role}, "{hook}": {hook}, "{day}": {time.Now().UTC().Format(time.DateOnly)},
		"{tag}": {"math"}, "{subject}": {"math"}, "{ref}": append([]string{"concept:math%2Fline"}, s.refs...), "{path}": {"L1"}, "{label}": {"thm:one-point", "exr:meet"},
		"{name}": {"5fcdd66e53837497.svg"}, "{more...}": {"line"}, "{file}": {"learn3.css"}, "{thing...}": pictures, "{kind}": slices.Compact(kinds), "{key...}": keys,
		"{hash}": {"0000000000000000"}, "{format}": {"wide"}, "{picture}": {"wide.png"}, "{version}": {"1"}, "{figure}": {"knot"}, "{seed}": {"1.svg"},
	}
}

// quiet reads a page of the API as JSON, or nothing.
func (s *secrets) quiet(who, page string) (out fields) {
	s.t.Helper()
	w := s.request(who, "GET", page, "")
	if w.Code != http.StatusOK {
		return nil
	}
	return s.answer(page, w)
}

// queries returns the questions that a page can get. One question has the same thing in all fields, because a page reads only the fields that it knows.
func (s *secrets) queries() (list []string) {
	for _, r := range append(slices.Clone(s.refs), "stmt:math/thm:one-point", "exercise:math/exr:meet", "concept:math/line") {
		_, thing, _ := strings.Cut(r, ":")
		q := url.Values{}
		for _, name := range []string{"object", "about", "thing", "ref", "goal", "exercise", "concept"} {
			q.Set(name, r)
		}
		for _, name := range []string{"channel", "quote", "reply", "from", "at", "person", "card", "note", "attempt", "to"} {
			q.Set(name, thing)
		}
		q.Set("url", "https://example.com/paths/"+thing)
		list = append(list, q.Encode())
	}
	for _, who := range []string{"kim", "lan", "minh"} {
		list = append(list, "by="+who, "to="+who, "person="+who)
	}
	return append(list, "q=knot", "q=knot&page=2", "bin=1", "which=public", "which=mine", "past=true", "name=knot", "words=knot")
}

// requestName is the name of one request, which is in each error of the API.
var requestName = regexp.MustCompile(`"request":"\w+"`)

// read returns the headers and the text of a page, also when the page is an error. The text has the headers too, and the texts of the files in a zip file.
func (s *secrets) read(who, page string) (http.Header, string) {
	r := httptest.NewRequestWithContext(s.t.Context(), http.MethodGet, page, nil)
	if who != "" {
		r.Header.Set("Authorization", "Bearer "+s.tokens[who])
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	if w.Code >= 500 {
		s.t.Errorf("%s gives %d", page, w.Code)
	}
	body := w.Body.Bytes()
	text := fmt.Sprint(w.Code, " ", requestName.ReplaceAllString(string(body), ""))
	if bytes.HasPrefix(body, []byte("PK")) {
		z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			s.t.Errorf("%s: %v", page, err)
			return w.Header(), text
		}
		for _, f := range z.File {
			text += " " + f.Name
			if in, err := f.Open(); err == nil {
				b, _ := io.ReadAll(in)
				text += " " + string(b)
				in.Close()
			}
		}
	}
	return w.Header(), text
}
