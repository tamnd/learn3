package chatapi_test

import (
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/chat/chatapi"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// crowd has the people p1, p2 and so on.
type crowd struct{}

func (crowd) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if i < 10 { // a larger number is a webhook
			out[i] = access.Person{ID: i, Handle: "p" + strconv.Itoa(int(i))}
		}
	}
	return out, nil
}
func (crowd) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }
func (crowd) Hidden(context.Context, id.ID) ([]id.ID, error)              { return nil, nil }
func (crowd) Blocks(context.Context, id.ID, id.ID) (bool, error)          { return false, nil }

// cards and known are for a library without sections.
func cards(context.Context, []ref.Ref) (map[ref.Ref]ref.Card, error) { return nil, nil }

func known(context.Context, access.Viewer, []ref.Ref) (map[ref.Ref]bool, error) { return nil, nil }

type item struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Text     string `json:"text"`
	Topic    string `json:"topic"`
	Channel  string `json:"channel"`
	Unread   int    `json:"unread"`
	Messages int    `json:"messages"`
	Version  int    `json:"version"`
	Resolved string `json:"resolved"`
	Older    string `json:"older"`
	Path     string `json:"path"`
	Message  string `json:"message"`
	Author   struct {
		Name string `json:"name"`
		Bot  bool   `json:"bot"`
	} `json:"author"`
	Items []item `json:"items"`
	Cover bool   `json:"cover"`
}

// TestAPI lets p1 and p2 talk in the channel 7. p3 is not in it.
func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s, err := chat.New(d, chat.Options{People: crowd{}, Cards: cards, Known: known, Place: func(_ context.Context, v access.Viewer, space id.ID) (chat.Place, error) {
			if space != 7 || v.User == 0 || v.User > 2 {
				return chat.Place{}, nil
			}
			return chat.Place{ID: space, Name: "Talk", Audience: access.In(space), Rights: chat.Rights{Read: true, History: true, Write: true, Start: v.User == 1, Delete: v.User == 1, Hooks: v.User == 1}, Since: 1}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		chatapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int) (out item) {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1"+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Person", strconv.Itoa(person))
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != status {
				t.Fatalf("%s: the answer is %d %s, want %d", route, resp.StatusCode, b, status)
			}
			if status < 300 && len(b) > 0 {
				if err := json.Unmarshal(b, &out); err != nil {
					t.Fatal(err)
				}
			}
			return out
		}

		space := "/chat/" + id.ID(7).String()
		for i, x := range []struct {
			person      int
			route, body string
			want        bool
		}{{2, "GET ", "", true}, {2, "PUT ", `{"cover":false}`, false}, {2, "GET ", "", false}, {1, "GET ", "", true}, {2, "PUT ", `{"cover":true}`, true}} {
			if do(x.person, x.route+space+"/cover", x.body, 200).Cover != x.want {
				t.Errorf("step %d: the switch of the cover has no effect, or it has one for another person", i)
			}
		}
		do(3, "PUT "+space+"/cover", `{"cover":false}`, 404)
		a := do(1, "POST "+space+"/messages", `{"name":"Rank","text":"Hello","nonce":"a"}`, 201)
		if b := do(1, "POST "+space+"/messages", `{"name":"Rank","text":"Hello","nonce":"a"}`, 201); b.ID != a.ID || a.ID == "" {
			t.Errorf("the message %q is %q the second time", a.ID, b.ID)
		}
		b := do(2, "POST "+space+"/messages", `{"topic":"`+a.Topic+`","text":"Hi","reply":"`+a.ID+`"}`, 201)
		do(2, "POST "+space+"/messages", `{"name":"Mine","text":"Hi"}`, 403)
		do(2, "POST "+space+"/messages", `{"text":""}`, 422)
		do(3, "POST "+space+"/messages", `{"text":"Hi"}`, 404)
		do(0, "POST "+space+"/messages", `{"text":"Hi"}`, 401)

		if l := do(1, "GET "+space+"/topics", "", 200).Items; len(l) != 1 || l[0].Name != "Rank" || l[0].Unread != 1 || l[0].Messages != 2 {
			t.Errorf("the topics are %+v", l)
		}
		do(3, "GET "+space+"/topics", "", 404)
		if x := do(1, "GET /topics/"+a.Topic, "", 200); x.Name != "Rank" || x.Channel != id.ID(7).String() {
			t.Errorf("the topic is %+v", x)
		}
		for _, route := range []string{"GET " + space + "/messages", "GET /topics/" + a.Topic + "/messages"} {
			if l := do(2, route, "", 200).Items; len(l) != 2 || l[0].Text != "Hello" || l[1].Text != "Hi" {
				t.Errorf("%s gives %+v", route, l)
			}
			if x := do(2, route+"?after="+a.ID, "", 200); len(x.Items) != 1 || x.Items[0].ID != b.ID || x.Older != b.ID {
				t.Errorf("%s after the first message gives %+v", route, x)
			}
			do(3, route, "", 404)
		}
		if x := do(2, "GET /messages/"+a.ID, "", 200); x.Text != "Hello" {
			t.Errorf("the message is %+v", x)
		}
		do(3, "GET /messages/"+a.ID, "", 404)

		news := func(person, want int) {
			t.Helper()
			n := 0
			for _, x := range do(person, "GET /chat/unread?channel="+id.ID(7).String()+"&channel="+id.ID(8).String(), "", 200).Items {
				n += x.Unread
			}
			if n != want {
				t.Errorf("p%d has %d unread messages, want %d", person, n, want)
			}
		}
		news(1, 1)
		do(1, "POST /topics/"+a.Topic+"/read", `{"last":"`+b.ID+`"}`, 204)
		news(1, 0)
		news(2, 1)
		do(2, "POST "+space+"/read", "", 204)
		news(2, 0)
		news(3, 0)
		do(1, "GET /chat/unread?channel=x!", "", 422)

		// The author changes a text, and p1 can delete the ones of others.
		if x := do(1, "PATCH /messages/"+a.ID, `{"text":"Hello all","version":1}`, 200); x.Text != "Hello all" || x.Version != 2 {
			t.Errorf("the changed message is %+v", x)
		}
		do(1, "PATCH /messages/"+a.ID, `{"text":"Hello you","version":1}`, 409)
		do(2, "PATCH /messages/"+a.ID, `{"text":"Hello me","version":2}`, 403)
		if l := do(2, "GET /messages/"+a.ID+"/versions", "", 200).Items; len(l) != 2 || l[0].Text != "Hello" || l[1].Text != "Hello all" {
			t.Errorf("the texts are %+v", l)
		}
		do(3, "GET /messages/"+a.ID+"/versions", "", 404)

		do(2, "PUT /topics/"+a.Topic+"/done", "", 403)
		if x := do(1, "PUT /topics/"+a.Topic+"/done", "", 200); x.Resolved == "" {
			t.Errorf("the topic that is done is %+v", x)
		}
		if x := do(1, "DELETE /topics/"+a.Topic+"/done", "", 200); x.Resolved != "" {
			t.Errorf("the topic that is open again is %+v", x)
		}

		do(1, "POST /messages/"+a.ID+"/move", `{"name":"Basis","what":"later"}`, 403)
		do(1, "POST /messages/"+a.ID+"/move", `{}`, 422)
		c := do(1, "POST /messages/"+a.ID+"/move", `{"name":"Basis"}`, 200)
		if x := do(1, "GET /topics/"+c.Topic, "", 200); x.Name != "Basis" || c.Topic == a.Topic {
			t.Errorf("the message is in the topic %+v", x)
		}
		do(2, "DELETE /messages/"+a.ID, "", 403)
		do(1, "DELETE /messages/"+b.ID, "", 204)
		do(2, "GET /messages/"+b.ID, "", 404)
		do(1, "GET /chat/unread?"+strings.Repeat("channel=1&", 51), "", 422)

		// A program without an account writes with the secret address of a webhook.
		h := do(1, "POST "+space+"/hooks", `{"name":"Builds"}`, 201)
		do(2, "POST "+space+"/hooks", `{"name":"Mine"}`, 403)
		do(3, "GET "+space+"/hooks", "", 404)
		do(0, "GET "+space+"/hooks", "", 401)
		if l := do(1, "GET "+space+"/hooks", "", 200).Items; len(l) != 1 || l[0].Name != "Builds" || l[0].Path != "" {
			t.Errorf("the webhooks are %+v", l)
		}
		address, ok := strings.CutPrefix(h.Path, "/api/v1")
		if !ok {
			t.Fatalf("the address is %q", h.Path)
		}
		said := do(0, "POST "+address, `{"text":"All is well","topic":"Server"}`, 201)
		if x := do(2, "GET /messages/"+said.Message, "", 200); x.Text != "All is well" || x.Author.Name != "Builds" || !x.Author.Bot || x.Topic != said.Topic {
			t.Errorf("the message of the program is %+v", x)
		}
		do(0, "POST "+address, `{"text":""}`, 422)
		do(0, "POST /hooks/wrong", `{"text":"Hello"}`, 404)
		do(0, "DELETE /hooks/"+h.ID, "", 401)
		do(2, "DELETE /hooks/"+h.ID, "", 403)
		do(3, "DELETE /hooks/"+h.ID, "", 404)
		do(1, "DELETE /hooks/"+h.ID, "", 204)
		do(0, "POST "+address, `{"text":"Hello"}`, 404)
	}, event.Migrations, access.Migrations, db.Set{Feature: "chat", FS: (*chat.Service)(nil).Migrations()})
}
