package directapi_test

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
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/direct"
	"github.com/tamnd/learn3/direct/directapi"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// crowd has the people p1, p2, p3 and p4.
type crowd struct{}

func (crowd) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		out[i] = access.Person{ID: i, Handle: "p" + strconv.Itoa(int(i))}
	}
	return out, nil
}
func (crowd) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }
func (crowd) Hidden(context.Context, id.ID) ([]id.ID, error)              { return nil, nil }
func (crowd) Blocks(context.Context, id.ID, id.ID) (bool, error)          { return false, nil }

func find(_ context.Context, handle string) (id.ID, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(handle, "p"))
	if err != nil || n > 4 {
		return 0, errs.New(errs.NotFound, "there is no person with this user name")
	}
	return id.ID(n), nil
}

type item struct {
	ID       string `json:"id"`
	Handle   string `json:"handle"`
	In       bool   `json:"in"`
	Pair     bool   `json:"pair"`
	Request  bool   `json:"request"`
	Waiting  bool   `json:"waiting"`
	Write    bool   `json:"write"`
	People   []item `json:"people"`
	Items    []item `json:"items"`
	Who      string `json:"who"`
	New      any    `json:"new"` // a number in the counts
	Requests int    `json:"requests"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ids, err := id.NewSource(1, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := direct.New(d, direct.Options{
			People: crowd{}, IDs: ids,
			Texts: func(context.Context, access.Viewer, int, []id.ID) (map[id.ID]direct.Text, error) { return nil, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		directapi.New(s, find).Routes(m)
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
		do(0, "POST /direct", `{"to":["p2"]}`, 401)
		do(0, "GET /direct", "", 401)
		do(1, "POST /direct", `{"to":[]}`, 422)
		do(1, "POST /direct", `{"to":["p9"]}`, 404)
		do(1, "POST /direct", `{"to":["p1"]}`, 422)
		c := do(1, "POST /direct", `{"to":["p2"]}`, 200)
		if !c.Pair || !c.Write || c.Waiting || len(c.People) != 1 || c.People[0].Handle != "p2" || c.People[0].In {
			t.Errorf("the new conversation is %+v", c)
		}
		if again := do(1, "POST /direct", `{"to":["p2"]}`, 200); again.ID != c.ID {
			t.Errorf("the same people have the conversations %s and %s", c.ID, again.ID)
		}
		at := "/direct/" + c.ID
		do(3, "GET "+at, "", 404)

		// A message of the chat makes it a request.
		space, err := id.Parse(c.ID)
		if err != nil {
			t.Fatal(err)
		}
		say := func(from id.ID) {
			t.Helper()
			if err := d.Write(t.Context(), func(tx *db.Tx) error { return s.Sent(tx, space, from, ids.Next()) }); err != nil {
				t.Fatal(err)
			}
		}
		say(1)
		if c := do(1, "GET "+at, "", 200); !c.Waiting || c.Write {
			t.Errorf("the conversation of the sender is %+v", c)
		}
		if n := do(2, "GET /direct/unread", "", 200); n.Requests != 1 || n.New != 0.0 {
			t.Errorf("the numbers are %+v", n)
		}
		if list := do(2, "GET /direct/requests", "", 200).Items; len(list) != 1 || !list[0].Request || list[0].ID != c.ID {
			t.Errorf("the requests are %+v", list)
		}
		do(3, "POST "+at+"/accept", "", 404)
		do(2, "POST "+at+"/accept", "", 204)
		do(2, "POST "+at+"/refuse", "", 409)
		if list := do(2, "GET /direct", "", 200).Items; len(list) != 1 || !list[0].Write || list[0].New != true {
			t.Errorf("the conversations are %+v", list)
		}
		do(2, "POST "+at+"/leave", "", 204)
		if list := do(2, "GET /direct", "", 200).Items; len(list) != 0 {
			t.Errorf("the conversations after the end are %+v", list)
		}
		if list := do(1, "GET /direct", "", 200).Items; len(list) != 1 {
			t.Errorf("the conversations of the other person are %+v", list)
		}

		if who := do(3, "GET /direct/settings", "", 200).Who; who != "followed" {
			t.Errorf("at first %q can write", who)
		}
		do(3, "PUT /direct/settings", `{"who":"nobody"}`, 422)
		do(3, "PUT /direct/settings", `{"who":"anybody"}`, 200)
		if c := do(1, "POST /direct", `{"to":["p3"]}`, 200); !c.People[0].In {
			t.Error("a person who takes messages from everybody has to accept")
		}
		c = do(1, "POST /direct", `{"to":["p3", "p4"]}`, 200)
		space, err = id.Parse(c.ID)
		if err != nil {
			t.Fatal(err)
		}
		say(1)
		do(4, "POST /direct/"+c.ID+"/refuse", "", 204)
		do(4, "GET /direct/"+c.ID, "", 404)
		do(1, "GET /direct?before=what", "", 422)
	}, db.Set{Feature: "direct", FS: (*direct.Service)(nil).Migrations()})
}
