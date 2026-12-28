package full_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/id"
)

// thing is an answer of the API with the fields that the tests here need.
type thing struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Text     string  `json:"text"`
	HTML     string  `json:"html"`
	Topic    string  `json:"topic"`
	Code     string  `json:"code"`
	Unread   int     `json:"unread"`
	Card     *thing  `json:"card"`
	Channel  string  `json:"channel"`
	Audience string  `json:"audience"`
	Title    string  `json:"title"`
	Items    []thing `json:"items"`
}

// program returns a function that asks the API with a token of a person.
func program(t *testing.T, site *full.Site, url, handle string, scopes ...string) func(route, body string, status int) thing {
	t.Helper()
	person, err := site.Accounts.Find(t.Context(), handle)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := site.Accounts.NewToken(t.Context(), person, "test", scopes, 1)
	if err != nil {
		t.Fatal(err)
	}
	return func(route, body string, status int) (out thing) {
		t.Helper()
		method, path, _ := strings.Cut(route, " ")
		q, err := http.NewRequestWithContext(t.Context(), method, url+"/api/v1"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Authorization", "Bearer "+token)
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Body.Close() }()
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if r.StatusCode != status {
			t.Fatalf("%s: %s gives %d %s, want %d", handle, route, r.StatusCode, b, status)
		}
		if status < 300 && len(b) > 0 {
			if err := json.Unmarshal(b, &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
}

// Three friends talk in the first channel of their circle. A person who leaves loses the texts at once, a closed channel is only for some of them, and the texts go away with the group.
func TestChat(t *testing.T) {
	withDB(t, full.Options{NoLimits: true}, func(t *testing.T, d *db.DB, site *full.Site, url string) {
		install(t, site)
		scopes := []string{"groups:read", "groups:write", "chat:read", "chat:write"}
		enter(t, site, url, "lan", "Lan")
		enter(t, site, url, "minh", "Minh")
		kim, lan, minh := program(t, site, url, "kim", scopes...), program(t, site, url, "lan", scopes...), program(t, site, url, "minh", scopes...)

		at := "/groups/" + kim("POST /groups", `{"name":"Linear algebra"}`, 201).ID
		code := kim("POST "+at+"/invites", `{"uses":2}`, 201).Code
		lan("POST "+at+"/join", `{"code":"`+code+`"}`, 200)
		channels := kim("GET "+at+"/channels", "", 200).Items
		if len(channels) != 3 || channels[0].Kind != "plan" || channels[0].Name != "Plan" || channels[1].Kind != "chat" || channels[1].Name != "Talk" || channels[2].Kind != "shelf" || channels[2].Name != "Notes" {
			t.Fatalf("the circle has the channels %+v", channels)
		}
		talk := "/chat/" + channels[1].ID
		minh("GET "+talk+"/topics", "", 404)

		a := kim("POST "+talk+"/messages", `{"about":"exercise:math/exr:meet","text":"Does @thm:one-point help, @lan?"}`, 201)
		if !strings.Contains(a.HTML, "#thm:one-point") {
			t.Errorf("the message has the HTML %s", a.HTML)
		}
		if l := lan("GET "+talk+"/topics", "", 200).Items; len(l) != 1 || l[0].Card == nil || l[0].Card.Title == "" || l[0].Unread != 1 {
			t.Errorf("lan sees the topics %+v", l)
		}
		lan("POST "+talk+"/messages", `{"topic":"`+a.Topic+`","text":"Yes","reply":"`+a.ID+`"}`, 201)
		lan("POST "+talk+"/read", "", 204)
		if l := lan("GET /chat/unread?channel="+channels[1].ID, "", 200).Items; len(l) != 0 {
			t.Errorf("lan did not read %+v", l)
		}

		// A person who comes later reads the old texts, and they are not new.
		minh("POST "+at+"/join", `{"code":"`+code+`"}`, 200)
		if l := minh("GET /topics/"+a.Topic+"/messages", "", 200).Items; len(l) != 2 || l[1].Text != "Yes" {
			t.Errorf("minh reads %+v", l)
		}
		if l := minh("GET "+talk+"/topics", "", 200).Items; len(l) != 1 || l[0].Unread != 0 {
			t.Errorf("minh sees the topics %+v", l)
		}

		// Kim closes the channel for everybody except Lan.
		friend, err := site.Accounts.Find(t.Context(), "lan")
		if err != nil {
			t.Fatal(err)
		}
		kim("PUT /channels/"+channels[1].ID+"/rules", `{"rules":[{"deny":["view"]},{"person":"`+friend.String()+`","allow":["view"]}]}`, 204)
		minh("GET /topics/"+a.Topic+"/messages", "", 404)
		minh("GET /messages/"+a.ID, "", 404)
		lan("POST "+talk+"/messages", `{"topic":"`+a.Topic+`","text":"Only we two"}`, 201)
		if l := kim("GET "+talk+"/messages", "", 200).Items; len(l) != 3 {
			t.Errorf("kim reads %+v", l)
		}

		lan("DELETE "+at+"/members/lan", "", 204)
		lan("GET /topics/"+a.Topic+"/messages", "", 404)
		lan("POST "+talk+"/messages", `{"text":"I am still here"}`, 404)

		kim("DELETE "+at, "", 204)
		kim("GET /messages/"+a.ID, "", 404)
		hears(t, site)
		if err := d.Read(t.Context(), func(tx *db.Tx) error {
			left, err := tx.All[id.ID]("SELECT id FROM chat_message UNION ALL SELECT id FROM chat_topic")
			if len(left) > 0 {
				t.Errorf("the texts %v are left", left)
			}
			return err
		}); err != nil {
			t.Error(err)
		}
	})
}

// The scopes of the chat are in the list from which a person chooses the rights of a token.
func TestChatScopes(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, _ string) {
		for _, s := range []string{"chat:read", "chat:write"} {
			if !slices.Contains(site.App.Scopes(), s) {
				t.Errorf("there is no scope %s", s)
			}
		}
	})
}
