package full_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/account/keytest"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/webpush/pushtest"
)

// stays has the columns that keep the id of a person after the account is gone, and why.
var stays = map[string]string{
	"event actor":               "the events of 90 days, which have ids and no texts",
	"event author":              "the same",
	"event object":              "the same",
	"event data":                "the same",
	"moderate_case author":      "the record of the moderators, for one year",
	"moderate_report person":    "the same",
	"moderate_action person":    "the same",
	"moderate_action moderator": "the same",
}

// shared has the columns with texts of a person that belong to a group with other members.
var shared = map[string]bool{
	"group_group name": true, "group_role name": true, "group_channel name": true, "group_audit name": true,
	"chat_hook name": true, "meet_meeting title": true, "path_path title": true,
}

// unused has the tables that are empty in this test.
var unused = map[string]string{
	"event_failed": "nothing failed",
	"job":          "the jobs start with the site",
	"library_gone": "there is only one edition",
	"search_kind":  "the index is up to date",
	"search_build": "the same",
}

// A person who leaves with an account that has something of each kind. First the member of a group goes, and then its owner.
func TestEraseMember(t *testing.T) { erase(t, "lan", "kim") }

// The owner of a group goes first, and the group stays for the others.
func TestEraseOwner(t *testing.T) { erase(t, "kim", "lan", "minh") }

// erase deletes people, one after the other, and looks for each of them in all columns of all tables. A new table needs a line in fill or more, so that this test says something about it.
func erase(t *testing.T, order ...string) {
	box := new(mailtest.Box)
	withDB(t, new(networks).connected(full.Options{NoLimits: true, Mail: box, Push: new(pushtest.Box)}), func(t *testing.T, d *db.DB, site *full.Site, _ string) {
		install(t, site)
		s := &things{pageTimes: enterAll(t, site), wrote: map[string][]string{}}
		host := strings.ToLower(path.Base(t.Name())) + ".example"
		s.fill(box, "kim@"+host)
		s.more(box, host)
		hears(t, site)
		person := map[string]id.ID{}
		for _, who := range order {
			x, err := id.Parse(fmt.Sprint(s.do(who, "GET /account", nil)["id"]))
			if err != nil {
				t.Fatal(err)
			}
			person[who] = x
		}
		state := tables(t, d, nil)
		for name, rows := range state() {
			if len(rows) == 0 && unused[name] == "" {
				t.Errorf("the table %s is empty, so this test says nothing about it", name)
			}
		}
		for _, who := range order {
			if err := site.App.Erase(t.Context(), person[who]); err != nil {
				t.Fatal(err)
			}
			hears(t, site)
			if _, err := site.App.Bus().Forget(t.Context(), time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			trace := regexp.MustCompile(fmt.Sprintf(`(?i)\b(%d|%s|%sh?)\b`, person[who], person[who], who))
			for name, rows := range state() {
				if strings.HasPrefix(name, "library_") {
					continue // the texts of the handbook
				}
				for _, row := range rows {
					for cell := range strings.SplitSeq(row, " | ") {
						column, value, _ := strings.Cut(cell, "=")
						column = name + " " + column
						wrote := slices.ContainsFunc(s.wrote[who], func(text string) bool { return strings.Contains(value, text) })
						if trace.MatchString(value) && stays[column] == "" || wrote && !shared[column] {
							t.Errorf("%s is gone, and %s still has %.200s", who, column, value)
						}
					}
				}
			}
		}
	})
}

// more fills the tables that fill leaves empty.
func (s *things) more(box *mailtest.Box, host string) {
	s.t.Helper()
	id := func(m fields) string { return fmt.Sprint(m["id"]) }
	const line, section, exercise = "concept:math/line", "section:math/L1/01-lines", "exercise:math/exr:meet"

	// The account.
	s.do("lan", "PATCH /account", fields{"handle": "lanh", "bio": "I like knots of Lan.", "links": []string{"https://example.org/lan"}, "mastodon": "@lan@example.social"})
	s.do("kim", "PATCH /account", fields{"links": []string{"https://example.org/kim"}, "mastodon": "@kim@example.social"})
	s.do("lan", "POST /account/tokens", fields{"name": "Laptop of Lan", "scopes": []string{"post:read"}, "days": 5})
	for _, who := range []string{"kim", "lan"} {
		s.do(who, "POST /account/mail", fields{"address": who + "@" + host, "password": secret})
		s.do("", "POST /account/mail/confirm", fields{"code": path.Base(box.Link(s.t, who+"@"+host))})
		s.do("", "POST /account/signin/mail", fields{"address": who + "@" + host})
		options, err := json.Marshal(s.do(who, "POST /account/keys/options", fields{"password": secret})["options"])
		if err != nil {
			s.t.Fatal(err)
		}
		s.do(who, "POST /account/keys", fields{"name": "Phone of " + who, "credential": jsontext.Value(keytest.New(s.t, "https://learn.example").Make(options))})
		s.do(who, "POST /account/keys/options", fields{"password": secret})
	}
	s.do("kim", "POST /want/offers", fields{"object": exercise, "to": "lanh"})
	s.do("lan", "PUT /account/people/muted/minh", nil)
	s.do("kim", "PUT /account/people/muted/minh", nil)

	// Polls and other texts with a history.
	poll := s.do("lan", "POST /posts", fields{"text": "Which day of Lan?", "poll": fields{"choices": []string{"Monday of Lan", "Friday of Lan"}, "days": 3}})
	s.do("kim", "PUT /posts/"+id(poll)+"/vote", fields{"choice": 1})
	s.do("minh", "PUT /posts/"+id(poll)+"/vote", fields{"choice": 2})
	ask := s.do("kim", "POST /posts", fields{"text": "Which day of Kim?", "poll": fields{"choices": []string{"Tuesday of Kim", "Sunday of Kim"}, "days": 3}})
	s.do("lan", "PUT /posts/"+id(ask)+"/vote", fields{"choice": 1})
	for _, who := range []string{"kim", "lan"} {
		s.form(who, "/look", "zone", "Asia/Tokyo")
		post := s.do(who, "POST /posts", fields{"text": "The first words of " + who})
		s.do(who, "PATCH /posts/"+id(post), fields{"text": "The next words of " + who, "version": post["version"]})
		thread := s.do(who, "POST /threads", fields{"title": "A question of " + who, "text": "The first question of " + who, "about": line, "lang": "en"})
		s.do(who, "PATCH /threads/"+id(thread), fields{"title": "A question of " + who, "text": "The next question of " + who, "version": thread["version"]})
		s.do(who, "POST /tags/following", fields{"ref": "tag:knots"})
		s.form(who, "/settings/networks/bluesky", "name", who+".bsky.social", "password", appPassword)
		s.form(who, "/settings/networks/mastodon", "server", "example.social")
		s.form(who, "/posts", "text", "For Bluesky too, says "+who, "also", "bluesky")
		s.do(who, "PUT /review/settings", fields{"minutes": 7, "zone": "Asia/Tokyo"})
		s.do(who, "POST /review/cards", fields{"sources": []string{line}})
		card := s.do(who, "GET /review", nil)["items"].([]any)[0].(fields)
		s.do(who, "POST /review/answers", fields{"answers": []fields{{"card": card["id"], "grade": "good", "count": 0}}})
		s.do(who, "PUT /progress/sections", fields{"section": section})
		s.do(who, "PUT /progress/concepts", fields{"concept": line, "answer": "can"})
		s.do(who, "POST /want", fields{"title": "A talk of " + who, "address": "https://example.org/" + who})
		s.do(who, "PUT /learned/readers", fields{"who": "everybody"})
		s.do(who, "POST /learned", fields{"object": "volume:math/L1"})
		s.card(who, section)
		s.do(who, "PUT /rhythm", fields{"goal": 4})
		s.do(who, "POST /rhythm/pauses", fields{"from": "2027-03-01", "weeks": 1})
		s.do(who, "PUT /notifications/settings", fields{"topics": fields{"replies": fields{"page": true, "mail": "soon", "push": true}}, "quiet_from": 20, "zone": "Asia/Tokyo"})
		s.do(who, "PUT /direct/settings", fields{"who": "followed"})
		s.do(who, "POST /notes", fields{"title": "Links of " + who, "text": "See [[Strokes of " + who + "]]."})
		way := s.do(who, "POST /paths", fields{"steps": []fields{{"ref": exercise}}, "title": "The way of " + who})
		s.do(who, "PUT /paths/"+id(way)+"/steps/"+fmt.Sprint(way["steps"].([]any)[0].(fields)["id"])+"/tick", nil)
		list := s.do("minh", "POST /lists", fields{"name": "Writers", "public": true})
		s.do(who, "PUT /lists/"+id(list)+"/follow", nil)
		s.do("minh", "PUT /lists/"+id(list)+"/people/"+map[string]string{"kim": "kim", "lan": "lanh"}[who], nil)
		phone := pushtest.Browser(s.t, who)
		s.form(who, "/notifications/devices", "endpoint", phone.Endpoint, "p256dh", phone.P256dh, "auth", phone.Auth)
		draft := s.do(who, "POST /drafts", fields{"title": "Text of " + who, "slug": "text", "text": "A line of " + who + " is [[math/line]] #knots.", "lang": "en"})
		s.do(who, "POST /drafts/"+id(draft)+"/publish", fields{"version": draft["version"]})
	}

	// A proof, and what a reader says about it.
	proof := s.do("minh", "POST /practice", fields{"exercise": exercise, "text": "It is so.", "do": "compare"})
	s.do("minh", "PUT /practice/"+id(proof)+"/verdict", fields{"verdict": "right"})
	thread := s.do("minh", "POST /proofs", fields{"attempt": id(proof)})
	for _, who := range []string{"kim", "lan"} {
		s.do(who, "PUT /threads/"+id(thread)+"/check", fields{"verdict": "gap", "text": "The check of " + who, "remarks": []fields{{"step": 1, "text": "The remark of " + who}}, "lang": "en", "proof": 1})
	}

	// A group with rights for one person, a group that waits for an answer, and a group that sent a person away.
	groups := map[string]string{}
	for _, name := range []string{"Rights", "Waits", "Away"} {
		groups[name] = id(s.do("minh", "POST /groups", fields{"name": name}))
		s.do("minh", "PATCH /groups/"+groups[name], fields{"door": "open"})
	}
	s.do("minh", "PATCH /groups/"+groups["Waits"], fields{"door": "listed"})
	role := s.do("minh", "POST /groups/"+groups["Rights"]+"/roles", fields{"name": "Reader", "rights": []string{"pin"}})
	room := s.do("minh", "POST /groups/"+groups["Rights"]+"/channels", fields{"name": "Room", "kind": "chat"})
	s.do("minh", "PUT /groups/"+groups["Rights"]+"/goal", fields{"thing": section})
	plan := s.do("minh", "POST /groups/"+groups["Rights"]+"/channels", fields{"name": "Our plan", "kind": "plan"})
	meeting := s.do("minh", "POST /meetings", fields{"channel": id(plan), "title": "The first evening", "starts": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)})["items"].([]any)[0].(fields)
	for _, who := range []string{"kim", "lan"} {
		handle := map[string]string{"kim": "kim", "lan": "lanh"}[who]
		me := s.do(who, "GET /account", nil)
		s.do(who, "POST /groups/"+groups["Waits"]+"/join", fields{"words": "Please, says " + who})
		s.do(who, "POST /groups/"+groups["Rights"]+"/join", fields{})
		s.do(who, "POST /groups/"+groups["Away"]+"/join", fields{})
		s.do(who, "PUT /groups/"+groups["Rights"]+"/place", fields{"show": true})
		s.do(who, "PUT /meetings/"+id(meeting)+"/people", fields{"come": true})
		s.do(who, "PUT /study/"+id(s.do(who, "POST /groups/"+groups["Rights"]+"/study", fields{}))+"/here", fields{"doing": "notes"})
		s.do("minh", "DELETE /groups/"+groups["Away"]+"/members/"+handle, nil)
		s.do("minh", "PUT /groups/"+groups["Rights"]+"/members/"+handle+"/roles/"+id(role), nil)
		s.do("minh", "PUT /channels/"+id(room)+"/rules", fields{"rules": []fields{{"person": id(me), "allow": []string{"pin"}, "deny": []string{}}}})
		s.do(who, "PUT /chat/"+id(room)+"/cover", fields{"cover": false})
		message := s.do(who, "POST /chat/"+id(room)+"/messages", fields{"name": "Topic of " + who, "text": "The message of " + who})
		s.do("minh", "GET /topics/"+fmt.Sprint(message["topic"]), nil)
		s.open(who, "/topics/"+fmt.Sprint(message["topic"]))
		s.open(who, "/feed")
		s.open(who, "/notifications")
		s.form(who, "/chat/settings", "away", "on")
	}

	// A moderator.
	s.form("kim", "/moderation/sites", "do", "add", "host", "bad.example")
	bad := id(s.do("lan", "POST /posts", fields{"text": "A bad post of Lan"}))
	s.do("minh", "POST /reports", fields{"object": "post:" + bad, "reason": "spam", "note": "Look"})
	s.do("lan", "POST /reports", fields{"object": "post:" + id(ask), "reason": "spam", "note": "The report of Lan"})
	for _, m := range regexp.MustCompile(`/moderation/cases/\w+`).FindAllString(s.request("kim", "GET", "/moderation/queue", "").Body.String(), -1) {
		s.open("kim", m)
		s.form("kim", m, "kind", "hide", "reason", "Not so, says the moderator")
	}
	for _, a := range s.do("lan", "GET /moderation/actions", nil)["items"].([]any) {
		s.do("lan", "POST /moderation/actions/"+id(a.(fields))+"/appeal", fields{"text": "The appeal of Lan"})
	}

	// An answer that a program can ask for again.
	for _, who := range []string{"kim", "lan"} {
		r := httptest.NewRequestWithContext(s.t.Context(), http.MethodPost, "/api/v1/posts", strings.NewReader(`{"text":"Once, says `+who+`"}`))
		r.Header.Set("Authorization", "Bearer "+s.tokens[who])
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "the-key-of-"+who)
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		s.answer("POST /posts", w)
	}
}

// form sends a form of a page, and returns the answer.
func (s *things) form(who, page string, pairs ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	f := url.Values{}
	for pair := range slices.Chunk(pairs, 2) {
		f.Set(pair[0], pair[1])
	}
	r := httptest.NewRequestWithContext(s.t.Context(), http.MethodPost, page, strings.NewReader(f.Encode()))
	r.Header.Set("Authorization", "Bearer "+s.tokens[who])
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	if w.Code >= 400 {
		s.t.Errorf("%s gives %d", page, w.Code)
	}
	return w
}
