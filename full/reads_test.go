package full_test

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"iter"
	"maps"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/webpush/pushtest"
)

// marks has the columns that a GET request may change, because they say what a person saw or when somebody was here. A star is the whole table. Another site can send the browser of a person to a page, so a GET request must change nothing else.
var marks = map[string]string{
	"post_seen":       "*",         // the last post that the person saw in the feed
	"chat_read":       "*",         // the last message that the person saw in a topic
	"notify_item":     "seen mail", // the person saw the line, and a letter does not need it any more
	"moderate_person": "unseen",    // the person saw what a moderator did
	"moderate_action": "*",         // a moderator opened a case, and the record says so
	"account_session": "seen",      // the last use, exact to one hour
	"account_token":   "seen",      // the same for a token
	"notify_key":      "*",         // the key of the site for push messages, which the first page that needs it makes
}

// closed has the routes that show nothing here: the stream, which needs a running site, and the subjects without a pack, whose routes are the same as the ones of math.
var closed = regexp.MustCompile(`^(` + learn3.Stream + `|/(physics|chemistry|biology)(/.*)?)$`)

// ears is a feature that only keeps the routes of the site.
type ears struct{ mux *httpx.Mux }

func (*ears) Name() string          { return "ears" }
func (e *ears) Routes(m *httpx.Mux) { e.mux = m }

// maxScripts is the limit for the scripts of one page in bytes, before compression.
const maxScripts = 60 << 10

var script = regexp.MustCompile(`<script[^>]* src="([^"]+)"`)

// TestReadsChangeNothing opens each GET route of the site as three people and as a visitor, and compares the database before and after. It also adds the sizes of the scripts of each page. It finds the addresses by itself: it puts the ids of the things on the site in the pattern of a route until somebody gets a page. So a new route needs a line here only when nothing on the site fits.
func TestReadsChangeNothing(t *testing.T) {
	box := new(mailtest.Box)
	e := new(ears)
	withDB(t, new(networks).connected(full.Options{NoLimits: true, Mail: box, Push: new(pushtest.Box), More: []learn3.Feature{e}}), func(t *testing.T, d *db.DB, site *full.Site, _ string) {
		install(t, site)
		s := &things{pageTimes: enterAll(t, site), wrote: map[string][]string{}, scripts: map[string]int{}}
		s.fill(box, path.Base(t.Name())+"@example.org")
		hears(t, site)
		for _, m := range regexp.MustCompile(`/moderation/cases/(\w+)`).FindAllStringSubmatch(s.request("kim", "GET", "/moderation/queue", "").Body.String(), -1) {
			s.keep(m[1])
		}

		// Postgres needs a long time to read all tables, so it does this after each tenth route. SQLite says which route it is.
		step := 1
		if d.Dialect().Name() == "postgres" {
			step = 10
		}
		var routes []string
		for _, pattern := range e.mux.Patterns() {
			if address, ok := strings.CutPrefix(pattern, "GET "); ok && !closed.MatchString(address) {
				routes = append(routes, address)
			}
		}
		state := tables(t, d, marks)
		before := state()
		for some := range slices.Chunk(routes, step) {
			for _, address := range some {
				page := s.find(address)
				if page == "" {
					t.Errorf("GET %s: nothing on the site fits", address)
					continue
				}
				for _, who := range people {
					s.open(who, page)
				}
			}
			after := state()
			for name := range before {
				if !slices.Equal(after[name], before[name]) {
					t.Errorf("GET %s changes the table %s from\n%q to\n%q", strings.Join(some, ", "), name, before[name], after[name])
				}
			}
			before = after
		}
		t.Logf("the page with the most scripts has %d bytes of them", s.most)
	})
}

// things is a site with something of each kind, and the ids and secrets that it gave.
type things struct {
	*pageTimes
	ids   []string
	known map[string][]string // what fits in a part of a pattern that has no id
	asked map[string]string   // the parameters of the routes that need one
	wrote map[string][]string // the texts that each person sent

	scripts map[string]int // the size of each script in bytes, or nil when the test does not measure
	most    int            // the scripts of the page that has the most
}

// people has the ones who open each page. The last one is a visitor.
var people = []string{"kim", "lan", "minh", ""}

// find returns an address of a pattern that somebody can open, or nothing. The ids in it come first the next time, because the routes of one feature follow each other.
func (s *things) find(pattern string) string {
	for _, who := range people {
		for page := range s.pages(pattern) {
			if s.open(who, page) < 400 {
				slices.SortStableFunc(s.ids, func(a, b string) int {
					return strings.Count(page, b) - strings.Count(page, a)
				})
				return page
			}
		}
	}
	return ""
}

func (s *things) open(who, page string) int {
	s.t.Helper()
	r := httptest.NewRequestWithContext(s.t.Context(), http.MethodGet, page, nil)
	if who != "" {
		r.Header.Set("Authorization", "Bearer "+s.tokens[who])
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	if strings.HasPrefix(w.Header().Get("Location"), "/signin?") {
		return http.StatusUnauthorized
	}
	if w.Code >= 500 {
		s.t.Errorf("%s gives %d", page, w.Code)
	}
	if s.scripts != nil && strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		if size := s.weigh(w.Body.String()); size > maxScripts {
			s.t.Errorf("%s has %d bytes of scripts, and the limit is %d", page, size, maxScripts)
		}
	}
	return w.Code
}

// weigh adds the sizes of the scripts that a page names.
func (s *things) weigh(page string) (sum int) {
	seen := map[string]bool{}
	for _, m := range script.FindAllStringSubmatch(page, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		if s.scripts[m[1]] == 0 {
			w := s.request("", http.MethodGet, m[1], "")
			if w.Code != http.StatusOK || w.Body.Len() == 0 {
				s.t.Errorf("the script %s gives %d", m[1], w.Code)
			}
			s.scripts[m[1]] = max(w.Body.Len(), 1)
		}
		sum += s.scripts[m[1]]
	}
	s.most = max(s.most, sum)
	return sum
}

var hole = regexp.MustCompile(`\{[^}]*\}`)

// pages gives the addresses that a pattern can have here.
func (s *things) pages(pattern string) iter.Seq[string] {
	query := ""
	if q := s.asked[pattern]; q != "" {
		query = "?" + q
	}
	return func(yield func(string) bool) {
		list := []string{pattern}
		for {
			i := slices.IndexFunc(list, func(p string) bool { return hole.MatchString(p) })
			if i < 0 {
				break
			}
			var next []string
			for _, p := range list {
				at := hole.FindString(p)
				values := s.known[at]
				if values == nil {
					values = s.ids
				}
				for _, v := range values {
					next = append(next, strings.Replace(p, at, v, 1))
				}
			}
			list = next
		}
		for _, p := range list {
			if !yield(p + query) {
				return
			}
		}
	}
}

var word = regexp.MustCompile(`^[0-9A-Za-z_-]{10,}$`)

// do uses the API.
func (s *things) do(who, route string, in any) map[string]any {
	s.t.Helper()
	method, address, _ := strings.Cut(route, " ")
	body := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			s.t.Fatal(err)
		}
		body = string(b)
		for name, v := range in.(fields) {
			if text, ok := v.(string); ok && slices.Contains([]string{"text", "title", "name"}, name) {
				s.wrote[who] = append(s.wrote[who], text)
			}
		}
	}
	return s.answer(route, s.request(who, method, "/api/v1"+address, body))
}

// answer keeps each id and secret of an answer.
func (s *things) answer(route string, w *httptest.ResponseRecorder) map[string]any {
	s.t.Helper()
	if w.Code/100 != 2 {
		s.t.Errorf("%s gives %d %s", route, w.Code, w.Body)
		return nil
	}
	if w.Body.Len() == 0 {
		return nil
	}
	var out any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		s.t.Fatal(err)
	}
	s.keep(out)
	m, _ := out.(map[string]any)
	return m
}

func (s *things) keep(v any) {
	switch v := v.(type) {
	case string:
		if v = path.Base(v); word.MatchString(v) && !slices.Contains(s.ids, v) {
			s.ids = append(s.ids, v)
		}
	case []any:
		for _, x := range v {
			s.keep(x)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			s.keep(v[k])
		}
	}
}

type fields = map[string]any

// fill makes something of each kind. Lan is a member of the group of Kim, and Minh is not.
func (s *things) fill(box *mailtest.Box, me string) {
	s.t.Helper()
	id := func(m fields) string { return fmt.Sprint(m["id"]) }
	const line, theorem, exercise = "concept:math/line", "stmt:math/thm:one-point", "exercise:math/exr:meet"

	// The people.
	s.send("kim", "PUT /api/v1/account/picture", "image/png", drawing(s.t, 300, 300))
	s.do("lan", "PUT /account/people/following/kim", nil)
	s.do("kim", "POST /account/invites", fields{"uses": 1})
	s.do("kim", "POST /account/mail", fields{"address": me, "password": secret})
	s.keep(box.Link(s.t, me))

	// Posts, lists and articles. One picture waits for its post.
	s.send("kim", "POST /api/v1/pictures", "image/png", drawing(s.t, 200, 200))
	picture := id(s.send("lan", "POST /api/v1/pictures", "image/png", drawing(s.t, 300, 200)))
	post := id(s.do("lan", "POST /posts", fields{"text": "I read about #math.", "about": line, "pictures": []fields{{"id": picture, "alt": "Two lines"}}}))
	s.do("kim", "POST /posts", fields{"text": "Me too.", "reply_to": post})
	s.do("kim", "PUT /reactions", fields{"object": "post:" + post, "what": "👍"})
	list := id(s.do("kim", "POST /lists", fields{"name": "Friends", "public": true}))
	s.do("kim", "PUT /lists/"+list+"/people/lan", nil)
	draft := s.do("kim", "POST /drafts", fields{"title": "On lines", "slug": "on-lines", "text": "A line.", "series": "Geometry", "lang": "en"})
	s.do("kim", "POST /drafts/"+id(draft)+"/publish", fields{"version": draft["version"]})
	s.do("minh", "POST /reports", fields{"object": "post:" + post, "reason": "spam"})
	s.form("kim", "/settings/networks/bluesky", "name", "kim.bsky.social", "password", appPassword)
	s.form("kim", "/posts", "text", "For the others too.", "also", "bluesky")

	// The work of one person.
	note := s.do("kim", "POST /notes", fields{"title": "Straight things", "text": "A line."})
	s.do("kim", "PATCH /notes/"+id(note), fields{"text": "A line is straight.", "version": note["version"]})
	s.do("kim", "POST /notes/"+id(note)+"/shares", fields{})
	way := s.do("kim", "POST /paths", fields{"steps": []fields{{"ref": exercise}}, "title": "Determinants"})
	step := fmt.Sprint(way["steps"].([]any)[0].(fields)["id"])
	attempt := map[string]string{}
	for _, who := range []string{"kim", "lan"} {
		attempt[who] = id(s.do(who, "POST /practice", fields{"exercise": exercise, "text": "Let $x = 1$, says " + who + ".\n\nThen $y = 2$.", "do": "compare"}))
		s.do(who, "PUT /practice/"+attempt[who]+"/verdict", fields{"verdict": "right"})
	}
	s.do("kim", "POST /review/cards", fields{"sources": []string{theorem}})
	s.keep(s.card("kim", "section:math/L1/01-lines"))

	// Questions.
	thread := id(s.do("lan", "POST /threads", fields{"title": "Why?", "text": "I do not see it.", "about": theorem, "lang": "en"}))
	s.do("kim", "POST /threads/"+thread+"/comments", fields{"text": "Two lines meet."})
	s.do("lan", "POST /errors", fields{"about": theorem, "text": "A sign is wrong."})

	s.do("kim", "POST /proofs", fields{"attempt": attempt["kim"]})

	// A group with a channel of each kind, and a conversation of two people.
	group := id(s.do("kim", "POST /groups", fields{"name": "Topology", "template": "circle"}))
	s.do("lan", "POST /groups/"+group+"/join", fields{"code": s.do("kim", "POST /groups/"+group+"/invites", fields{"uses": 5})["code"]})
	s.do("kim", "POST /groups/"+group+"/roles", fields{"name": "Helper", "rights": []string{"pin"}})
	s.do("kim", "PUT /groups/"+group+"/goal", fields{"thing": "section:math/L1/01-lines"})
	s.do("lan", "PUT /groups/"+group+"/place", fields{"show": true})
	channel := map[string]string{}
	s.do("lan", "POST /want/offers", fields{"object": "section:math/L1/01-lines", "to": "kim"})
	for _, kind := range []string{"chat", "forum", "news", "plan", "shelf"} {
		channel[kind] = id(s.do("kim", "POST /groups/"+group+"/channels", fields{"name": "My " + kind, "kind": kind}))
	}
	message := s.do("lan", "POST /chat/"+channel["chat"]+"/messages", fields{"name": "Books", "text": "Who has the book?"})
	s.do("lan", "PATCH /messages/"+id(message), fields{"text": "Who has this book?", "version": message["version"]})
	s.do("kim", "POST /chat/"+channel["chat"]+"/hooks", fields{"name": "Robot"})
	s.do("lan", "POST /threads", fields{"title": "When?", "text": "I look for a day.", "channel": channel["forum"], "lang": "en"})
	s.do("kim", "POST /posts", fields{"text": "We begin.", "channel": channel["news"]})
	s.do("kim", "POST /paths", fields{"goals": []string{"concept:math/determinant"}, "title": "Our plan", "channel": channel["plan"]})
	s.do("kim", "POST /shelf/"+channel["shelf"], fields{"thing": "note:" + id(note)})
	s.do("kim", "POST /meetings", fields{"channel": channel["plan"], "title": "Chapter 1", "starts": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339), "minutes": 60, "zone": "UTC"})
	s.keep(regexp.MustCompile(`/calendar/(\w+)/`).FindStringSubmatch(s.request("kim", "POST", "/meetings/calendar", "").Body.String())[1])
	study := id(s.do("kim", "POST /groups/"+group+"/study", fields{"address": "https://call.example.org/room"}))
	s.do("lan", "PUT /study/"+study+"/here", fields{"doing": "cards"})
	talk := id(s.do("lan", "POST /direct", fields{"to": []string{"minh"}}))
	s.do("lan", "POST /chat/"+talk+"/messages", fields{"text": "Hello"})

	s.known = map[string][]string{
		"{handle}": {"@kim", "kim", "lan"}, "{who}": {"@lan"}, "{$}": {""}, "{list}": {"followers"}, "{slug}": {"on-lines"},
		"{n}": {"1"}, "{step}": {step}, "{day}": {time.Now().UTC().Format(time.DateOnly)}, "{tag}": {"math"}, "{subject}": {"math", "algebra"},
		"{version}": {"1"}, "{figure}": {"knot"}, "{seed}": {"1.svg"},
		"{hash}": {"0000000000000000"}, "{format}": {"wide"}, "{thing...}": {"volume:math/L1.png"}, "{kind}": {"volume"}, "{key...}": {"math/L1"}, "{picture}": {"wide.png"},
		"{ref}": {"concept:math%2Fline", "concept:math"}, "{path}": {"L1"}, "{label}": {"thm:one-point"}, "{name}": {"5fcdd66e53837497.svg"},
		"{more...}": {"line", "01-lines/02-two-lines"},
		"{file}":    {regexp.MustCompile(`/assets/([^"]+)`).FindStringSubmatch(s.request("", "GET", "/", "").Body.String())[1]},
	}
	s.asked = map[string]string{
		"/api/v1/reactions": "object=post:" + post, "/api/v1/reactions/people": "object=post:" + post, "/reactions": "object=post:" + post,
		"/api/v1/notes/named": "name=Straight+things", "/api/v1/talk": "about=article:" + id(draft), "/talk": "about=article:" + id(draft),
		"/questions/errors/new": "about=" + exercise, "/questions/proofs/new": "attempt=" + attempt["lan"],
		"/shelf/put": "thing=note:" + id(note), "/report": "object=post:" + post, "/badge": "of=/notifications", "/share": "of=post:" + post, "/learn/send": "thing=volume:math/L1",
		"/share/card": "kind=sentence&about=section:math/L1/01-lines", "/share/card/{picture}": "kind=sentence&about=section:math/L1/01-lines",
		"/settings/networks/mastodon/back": "error=access_denied",
		"/oembed":                          "url=https://learn.example/math/L1",
		"/api/v1/paths/way":                "goal=concept:math/determinant", "/search": "q=line", "/api/v1/search": "q=line",
	}
}

// card writes a sentence about a section and shares it with a link. It returns the address of the link.
func (s *things) card(who, section string) string {
	s.t.Helper()
	s.form(who, "/notes/understood", "section", section, "text", "The sentence of "+who)
	link := regexp.MustCompile(`/s/[\w-]+`).FindString(s.form(who, "/share/card", "kind", "sentence", "about", section, "set", "1", "name", "1").Body.String())
	if link == "" {
		s.t.Error("the card has no link")
	}
	return link
}

// send gives the API a file.
func (s *things) send(who, route, kind string, data []byte) map[string]any {
	s.t.Helper()
	method, address, _ := strings.Cut(route, " ")
	r := httptest.NewRequestWithContext(s.t.Context(), method, address, bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+s.tokens[who])
	r.Header.Set("Content-Type", kind)
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return s.answer(route, w)
}

// tables returns a function that reads all rows of all tables. Each row is one text with the names of its columns. The columns in without are left out, and a star is the whole table.
func tables(t *testing.T, d *db.DB, without map[string]string) func() map[string][]string {
	t.Helper()
	find := "SELECT table_name || ' ' || column_name FROM information_schema.columns WHERE table_schema = current_schema() ORDER BY table_name, ordinal_position"
	if d.Dialect().Name() == "sqlite" {
		find = "SELECT m.name || ' ' || p.name FROM sqlite_master m JOIN pragma_table_info(m.name) p WHERE m.type = 'table' ORDER BY m.name, p.cid"
	}
	all := func(query string) (list []string) {
		t.Helper()
		if err := d.Read(t.Context(), func(tx *db.Tx) (err error) {
			list, err = tx.All[string](query)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return list
	}
	columns := map[string][]string{}
	for _, line := range all(find) {
		name, column, _ := strings.Cut(line, " ")
		if free := without[name]; free != "*" && !slices.Contains(strings.Fields(free), column) {
			columns[name] = append(columns[name], fmt.Sprintf(`'%s=' || COALESCE(CAST("%s" AS TEXT), 'NULL')`, column, column))
		}
	}
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(columns)) {
		parts = append(parts, fmt.Sprintf(`SELECT '%s ' || %s FROM "%s"`, name, strings.Join(columns[name], ` || ' | ' || `), name))
	}
	query := strings.Join(parts, " UNION ALL ")
	return func() map[string][]string {
		t.Helper()
		out := map[string][]string{}
		for name := range columns {
			out[name] = nil
		}
		for _, row := range all(query) {
			name, rest, _ := strings.Cut(row, " ")
			out[name] = append(out[name], rest)
		}
		for _, rows := range out {
			slices.Sort(rows)
		}
		return out
	}
}
