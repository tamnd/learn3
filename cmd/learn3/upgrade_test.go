package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
)

// deed is one request that puts something into an old site. The words in {} are the ids of earlier answers.
type deed struct {
	since string // the first minor version that can do it
	who   string
	name  string // the name of the id in the answer, for later requests
	route string
	body  string
}

// deeds fill a site. Each feature that keeps something in the database has a line here.
var deeds = []deed{
	{"0.1", "lan", "", "PUT /account/people/following/kim", ``},
	{"0.1", "kim", "post", "POST /posts", `{"text": "Two lines meet in one point. #geometry $a^2+b^2$"}`},
	{"0.1", "lan", "reply", "POST /posts", `{"text": "Not when they are parallel.", "reply_to": "{post}"}`},
	{"0.1", "lan", "poll", "POST /posts", `{"text": "Which chapter is next?", "poll": {"choices": ["One", "Two"], "days": 7}}`},
	{"0.1", "lan", "quote", "POST /posts", `{"text": "I keep this one.", "quote": "{post}"}`},
	{"0.1", "kim", "", "PUT /posts/{poll}/vote", `{"choice": 1}`},
	{"0.1", "kim", "", "PUT /reactions", `{"object": "post:{reply}", "what": "👍"}`},
	{"0.1", "kim", "list", "POST /lists", `{"name": "Geometers", "public": true}`},
	{"0.1", "kim", "", "PUT /lists/{list}/people/lan", ``},
	{"0.1", "lan", "", "POST /reports", `{"object": "post:{post}", "reason": "spam", "note": "A test"}`},
	{"0.3", "lan", "note", "POST /notes", `{"title": "Lines", "text": "See [[Second]] and @thm:one-point. $x$"}`},
	{"0.3", "lan", "second", "POST /notes", `{"title": "Second", "text": "The other one."}`},
	{"0.3", "lan", "", "POST /notes/{note}/shares", `{}`},
	{"0.4", "kim", "draft", "POST /drafts", `{"title": "What is a line?", "text": "A line has no width.", "slug": "what-is-a-line"}`},
	{"0.4", "kim", "", "POST /drafts/{draft}/publish", `{"version": 1}`},
	{"0.4", "lan", "", "PUT /progress/sections", `{"section": "section:math/L1/01-lines/02-two-lines"}`},
	{"0.4", "lan", "", "PUT /progress/concepts", `{"concept": "concept:math/line", "answer": "can"}`},
	{"0.4", "lan", "try", "POST /practice", `{"exercise": "exercise:math/exr:meet", "text": "They meet at one point."}`},
	{"0.4", "lan", "", "POST /review/cards", `{"sources": ["stmt:math/thm:one-point"]}`},
	{"0.5", "lan", "thread", "POST /threads", `{"title": "When do lines meet?", "text": "I look for a rule.", "tried": "I drew two of them.", "about": "concept:math/line"}`},
	{"0.5", "kim", "answer", "POST /threads/{thread}/comments", `{"text": "When they are not parallel."}`},
	{"0.5", "lan", "", "PUT /threads/{thread}/answer", `{"answer": "{answer}"}`},
	{"0.5", "lan", "path", "POST /paths", `{"title": "To determinants", "goals": ["concept:math/determinant"]}`},
	{"0.5", "kim", "", "POST /tags/following", `{"ref": "tag:geometry"}`},
	{"0.6", "kim", "group", "POST /groups", `{"name": "Topology", "template": "community"}`},
	{"0.6", "lan", "", "POST /groups/{group}/join", `{}`},
	{"0.6", "kim", "chat", "POST /groups/{group}/channels", `{"name": "Books", "kind": "chat"}`},
	{"0.6", "kim", "forum", "POST /groups/{group}/channels", `{"name": "Exercises", "kind": "forum"}`},
	{"0.6", "kim", "plan", "POST /groups/{group}/channels", `{"name": "Weeks", "kind": "plan"}`},
	{"0.6", "kim", "shelf", "POST /groups/{group}/channels", `{"name": "Notes", "kind": "shelf"}`},
	{"0.6", "lan", "message", "POST /chat/{chat}/messages", `{"name": "Chapter 1", "text": "Who has the book?"}`},
	{"0.6", "kim", "", "POST /chat/{chat}/messages", `{"name": "Chapter 1", "text": "I have it.", "reply": "{message}"}`},
	{"0.6", "lan", "talk", "POST /direct", `{"to": ["kim"]}`},
	{"0.6", "lan", "", "POST /chat/{talk}/messages", `{"text": "Hello Kim"}`},
	{"0.6", "kim", "", "POST /direct/{talk}/accept", ``},
	{"0.6", "kim", "", "POST /chat/{talk}/messages", `{"text": "Hello Lan"}`},
	{"0.6", "kim", "", "POST /meetings", `{"channel": "{plan}", "title": "Chapter 1", "starts": "{soon}", "zone": "Europe/Berlin"}`},
	{"0.6", "kim", "own", "POST /notes", `{"title": "For all", "text": "Bring a pen."}`},
	{"0.6", "kim", "", "POST /shelf/{shelf}", `{"thing": "note:{own}"}`},
}

// questions are the requests that must have the same answer before and after the update.
var questions = []deed{
	{since: "0.1", route: "/account"},
	{since: "0.1", route: "/account/people/following"},
	{since: "0.1", route: "/account/tokens"},
	{since: "0.1", route: "/people/kim"},
	{since: "0.1", route: "/people/lan/posts"},
	{since: "0.1", route: "/posts/{post}"},
	{since: "0.1", route: "/posts/{post}/talk"},
	{since: "0.1", route: "/posts/{poll}"},
	{since: "0.1", route: "/posts/{quote}"},
	{since: "0.1", route: "/reactions?object=post:{reply}"},
	{since: "0.1", route: "/lists"},
	{since: "0.1", route: "/lists/{list}/people"},
	{since: "0.1", route: "/timeline"},
	{since: "0.1", route: "/tags/geometry/posts"},
	{since: "0.1", route: "/reports"},
	{since: "0.5", route: "/concepts"},
	{since: "0.3", route: "/notes"},
	{since: "0.3", route: "/notes/{note}"},
	{since: "0.3", route: "/notes/{second}/links"},
	{since: "0.3", route: "/notes/{note}/shares"},
	{since: "0.4", route: "/articles"},
	{since: "0.4", route: "/articles/{draft}"},
	{since: "0.4", route: "/drafts"},
	{since: "0.4", route: "/progress/sections"},
	{since: "0.4", route: "/progress/concepts?concept=concept:math/line"},
	{since: "0.4", route: "/practice"},
	{since: "0.4", route: "/practice/{try}"},
	{since: "0.4", route: "/review/cards"},
	{since: "0.4", route: "/review"},
	{since: "0.5", route: "/threads"},
	{since: "0.5", route: "/threads/{thread}"},
	{since: "0.5", route: "/threads/{thread}/comments"},
	{since: "0.5", route: "/paths"},
	{since: "0.5", route: "/paths/{path}"},
	{since: "0.5", route: "/tags/following"},
	{since: "0.5", route: "/notifications"},
	{since: "0.5", route: "/search?q=parallel"},
	{since: "0.6", route: "/groups"},
	{since: "0.6", route: "/groups/{group}"},
	{since: "0.6", route: "/groups/{group}/channels"},
	{since: "0.6", route: "/groups/{group}/members"},
	{since: "0.6", route: "/chat/{chat}/messages"},
	{since: "0.6", route: "/chat/{talk}/messages"},
	{since: "0.6", route: "/direct"},
	{since: "0.6", route: "/meetings?channel={plan}"},
	{since: "0.6", route: "/shelf/{shelf}"},
}

// TestUpgrade fills a site with the program of an older release, updates it with learn3 migrate, and asks the same questions again. The variable LEARN3_OLD names a folder with the old programs, each at <version>/learn3, as v0.5.1/learn3.
func TestUpgrade(t *testing.T) {
	folder := os.Getenv("LEARN3_OLD")
	if folder == "" {
		t.Skip("LEARN3_OLD is not set")
	}
	folder, err := filepath.Abs(folder)
	if err != nil {
		t.Fatal(err)
	}
	old, err := filepath.Glob(filepath.Join(folder, "v*", "learn3"))
	if err != nil || len(old) == 0 {
		t.Fatalf("%s has no programs: %v", folder, err)
	}
	for _, program := range old {
		version := filepath.Base(filepath.Dir(program))
		for name, address := range map[string]func(testing.TB) string{
			"sqlite":   func(testing.TB) string { return "sqlite:learn3.db" },
			"postgres": dbtest.Address,
		} {
			t.Run(version+"/"+name, func(t *testing.T) {
				t.Parallel()
				upgrade(t, program, strings.TrimPrefix(version, "v"), address(t))
			})
		}
	}
}

func upgrade(t *testing.T, program, version, database string) {
	where := []string{"--data", t.TempDir(), "--database", database}
	// The first versions gave all parameters of the address to the server of the database.
	plain := []string{where[0], where[1], where[2], regexp.MustCompile(`pool_max_conns=\d+&?`).ReplaceAllString(database, "")}
	with := where
	if older(version, "0.4") {
		with = plain
	}
	can := func(d deed) bool { return !older(version, d.since) }
	const secret = "a long secret of nobody"
	command := func(stdin string, args ...string) {
		t.Helper()
		c := exec.CommandContext(t.Context(), program, append(args, with...)...)
		c.Stdin = strings.NewReader(stdin)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("learn3 %s of %s: %v\n%s", args[0], version, err, out)
		}
	}
	command("", "migrate")
	command(secret+"\n", "user", "add", "kim", "--name", "Kim", "--role", "owner")
	command(secret+"\n", "user", "add", "lan", "--name", "Lan")
	pack := filepath.Join(t.TempDir(), "small.pack")
	smallPack(t, pack)
	if !older(version, "0.2") {
		command("", "pack", "add", pack)
	}

	server := launchOf(t, program, with...)
	defer func() { server.kill() }()
	tokens, ids := map[string]string{}, []string{"{soon}", time.Now().AddDate(0, 0, 7).UTC().Format(time.RFC3339)}
	ask := func(who, route, body string) (status int, answer []byte) {
		t.Helper()
		method, path, found := strings.Cut(strings.NewReplacer(ids...).Replace(route), " ")
		if !found {
			method, path = http.MethodGet, method
		}
		status, answer, err := request(t.Context(), method, server.base+"/api/v1"+path, tokens[who], "", []byte(strings.NewReplacer(ids...).Replace(body)))
		if err != nil {
			t.Fatal(err)
		}
		return status, answer
	}
	for _, who := range []string{"kim", "lan"} {
		var in struct {
			Token string `json:"token"`
		}
		status, answer := ask("", "POST /account/signin", fmt.Sprintf(`{"handle": %q, "password": %q}`, who, secret))
		if err := json.Unmarshal(answer, &in); status != http.StatusCreated || err != nil || in.Token == "" {
			t.Fatalf("%s cannot sign in at %s: %d %s", who, version, status, answer)
		}
		tokens[who] = in.Token
	}
	for _, d := range deeds {
		if !can(d) {
			continue
		}
		status, answer := ask(d.who, d.route, d.body)
		if status/100 != 2 {
			t.Errorf("%s at %s: %d %s", d.route, version, status, answer)
			continue
		}
		if d.name != "" {
			var made struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(answer, &made); err != nil || made.ID == "" {
				t.Fatalf("%s has no id: %v %s", d.route, err, answer)
			}
			ids = append(ids, "{"+d.name+"}", made.ID)
		}
	}
	if t.Failed() {
		return
	}
	// The effects of the events come a moment later.
	time.Sleep(3 * time.Second)
	type key struct{ who, route string }
	before := map[key]any{}
	for _, q := range questions {
		if !can(q) {
			continue
		}
		for who := range tokens {
			status, answer := ask(who, q.route, "")
			var v any
			if err := json.Unmarshal(answer, &v); err == nil && status == http.StatusOK {
				before[key{who, q.route}] = v
			}
		}
		if before[key{"kim", q.route}] == nil && before[key{"lan", q.route}] == nil {
			t.Errorf("nobody has an answer to %s at %s", q.route, version)
		}
	}
	server.kill()
	command("", "backup")

	var out bytes.Buffer
	migrate := func() {
		t.Helper()
		if err := run(t.Context(), append([]string{"migrate"}, where...), none, nil, &out, &out); err != nil {
			t.Fatalf("learn3 migrate after %s: %v\n%s", version, err, &out)
		}
	}
	migrate()
	// The backup has the database only with SQLite. There the test goes on with the backup of the old program, in a new folder.
	if strings.HasPrefix(database, "sqlite:") {
		list, err := filepath.Glob(filepath.Join(where[1], "backups", "*.zip"))
		if err != nil || len(list) != 1 {
			t.Fatalf("the backups of %s are %q, %v", version, list, err)
		}
		where = []string{"--data", filepath.Join(t.TempDir(), "restored"), "--database", database}
		if err := run(t.Context(), append([]string{"restore", list[0]}, where...), none, nil, &out, &out); err != nil {
			t.Fatalf("learn3 restore after %s: %v\n%s", version, err, &out)
		}
		migrate()
	}
	if older(version, "0.2") {
		if err := run(t.Context(), append([]string{"pack", "add", pack}, where...), none, nil, &out, &out); err != nil {
			t.Fatalf("learn3 pack add after %s: %v\n%s", version, err, &out)
		}
	}
	inside(t, where, func(s *site) {
		free(t, s.db)
		if err := s.App.Bus().Drain(t.Context()); err != nil {
			t.Error(err)
		}
		if err := s.db.Read(t.Context(), func(tx *db.Tx) error {
			failed, err := tx.All[string]("SELECT error FROM event_failed ORDER BY seq")
			if len(failed) > 0 {
				t.Errorf("events of %s that the new version cannot read: %q", version, failed)
			}
			return err
		}); err != nil {
			t.Error(err)
		}
	})
	server = launch(t, where...)
	for k, want := range before {
		status, answer := ask(k.who, k.route, "")
		var got any
		if err := json.Unmarshal(answer, &got); err != nil || status != http.StatusOK {
			t.Errorf("%s asks %s after the update from %s: %d %s", k.who, k.route, version, status, answer)
			continue
		}
		if diff := lost(want, got, ""); diff != nil {
			t.Errorf("%s asks %s after the update from %s:\n%s", k.who, k.route, version, strings.Join(diff, "\n"))
		}
	}
	// The site goes on: the same people do everything again, with the features that the old version did not have.
	for _, d := range deeds {
		if d.name == "draft" || d.since == "0.1" && d.name == "" || strings.Contains(d.route, "{draft}") {
			continue
		}
		status, answer := ask(d.who, d.route, d.body)
		if status/100 != 2 {
			t.Errorf("%s after the update from %s: %d %s", d.route, version, status, answer)
			continue
		}
		var made struct {
			ID string `json:"id"`
		}
		if d.name != "" {
			if err := json.Unmarshal(answer, &made); err != nil {
				t.Error(err)
			}
			ids = append([]string{"{" + d.name + "}", made.ID}, ids...)
		}
	}
	if log := server.log.String(); strings.Contains(log, "level=ERROR") {
		t.Errorf("the log of the server has an error:\n%s", log)
	}
}

// older reports whether a version as 0.5.1 is older than a minor version as 0.6.
func older(version, minor string) bool {
	var a, b [2]int
	_, _ = fmt.Sscanf(version, "%d.%d", &a[0], &a[1])
	_, _ = fmt.Sscanf(minor, "%d.%d", &b[0], &b[1])
	return slices.Compare(a[:], b[:]) < 0
}

// lost compares two answers in JSON. New members are allowed, but each old one must be there with its old value.
func lost(want, got any, at string) (out []string) {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: %v is now %v", at, want, got)}
		}
		for k, v := range w {
			if n, ok := g[k]; ok {
				out = append(out, lost(v, n, at+"."+k)...)
			} else {
				out = append(out, fmt.Sprintf("%s.%s: %v is gone", at, k, v))
			}
		}
		slices.Sort(out)
		return out
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return []string{fmt.Sprintf("%s: %v is now %v", at, want, got)}
		}
		for i := range w {
			out = append(out, lost(w[i], g[i], fmt.Sprintf("%s[%d]", at, i))...)
		}
		return out
	}
	if !reflect.DeepEqual(want, got) {
		return []string{fmt.Sprintf("%s: %v is now %v", at, want, got)}
	}
	return nil
}
