package groupapi_test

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
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupapi"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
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
	ID      string `json:"id"`
	Name    string `json:"name"`
	Handle  string `json:"handle"`
	Code    string `json:"code"`
	Member  bool   `json:"member"`
	Members int    `json:"members"`
	Co      bool   `json:"co"`
	Roles   []item `json:"roles"`
	Items   []item `json:"items"`
	Closed  bool   `json:"closed"`
	Right   string `json:"right"`
	Has     bool   `json:"has"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s, err := group.New(d, group.Options{People: crowd{}, Kinds: []group.Kind{{Name: "test", Rights: group.View | group.Write}}, Goal: func(_ context.Context, section ref.Ref) (ref.Ref, error) { return section, nil }})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		groupapi.New(s, find).Routes(m)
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
		// has compares the names and handles in a list.
		has := func(person int, route, want string) {
			t.Helper()
			var got []string
			for _, i := range do(person, route, "", 200).Items {
				got = append(got, i.Name+i.Handle)
			}
			if s := strings.Join(got, " "); s != want {
				t.Errorf("%s for %d: the answer has %q, want %q", route, person, s, want)
			}
		}

		do(0, "POST /groups", `{"name":"x"}`, 401)
		do(1, "POST /groups", `{"name":""}`, 422)
		do(1, "POST /groups", `{"name":"x","template":"club"}`, 422)
		at := "/groups/" + do(1, "POST /groups", `{"name":"Algebra","template":"class"}`, 201).ID
		do(1, "PATCH "+at, `{"rules":"Be kind"}`, 200)
		do(2, "PATCH "+at, `{"name":"Mine"}`, 403)
		has(1, "GET /groups", "Algebra")
		has(0, "GET /groups?which=public", "Algebra")
		do(2, "GET /groups?which=all", "", 422)

		// A class wants a request, and the group has rules.
		do(2, "POST "+at+"/join", `{}`, 422)
		if do(2, "POST "+at+"/join", `{"agree":true,"words":"I am new"}`, 200).Member {
			t.Error("the person did not have to wait")
		}
		has(2, "GET /groups?which=asked", "Algebra")
		do(2, "GET "+at+"/members", "", 403)
		do(2, "GET "+at+"/requests", "", 403)
		has(1, "GET "+at+"/requests", "p2")
		do(1, "POST "+at+"/requests/p2", `{"accept":true}`, 204)
		do(1, "POST "+at+"/requests/p2", `{"accept":true}`, 404)
		has(2, "GET "+at+"/members", "p1 p2")

		// An invite brings a person in at once.
		do(2, "POST "+at+"/invites", `{}`, 403)
		code := do(1, "POST "+at+"/invites", `{"uses":2}`, 201).Code
		if g := do(3, "POST "+at+"/join", `{"code":"`+code+`","agree":true}`, 200); !g.Member {
			t.Error("the invite did not work")
		}
		if n := len(do(1, "GET "+at+"/invites", "", 200).Items); n != 1 {
			t.Errorf("there are %d invites", n)
		}
		do(1, "DELETE "+at+"/invites/"+code, "", 204)
		do(4, "POST "+at+"/join", `{"code":"`+code+`","agree":true}`, 404)

		roles := do(1, "GET "+at+"/roles", "", 200).Items
		if len(roles) == 0 {
			t.Fatal("the class has no roles")
		}
		role := "/roles/" + roles[len(roles)-1].ID
		do(3, "PUT "+at+"/members/p2"+role, "", 403)
		do(1, "PUT "+at+"/members/p2"+role, "", 204)
		if got := do(1, "GET "+at+"/members/p2", "", 200).Roles; len(got) != 1 {
			t.Errorf("the member has the roles %v", got)
		}
		do(1, "DELETE "+at+"/members/p2"+role, "", 204)

		// A channel is closed from the start when a rule hides it.
		do(1, "POST "+at+"/channels", `{"name":"Files","kind":"shelf"}`, 422)
		do(1, "POST "+at+"/channels", `{"name":"Talk","kind":"test"}`, 201)
		exam := do(1, "POST "+at+"/channels", `{"name":"Exam","kind":"test","rules":[{"deny":["view"]},{"person":"0000000000002","allow":["view"]}]}`, 201)
		if !exam.Closed {
			t.Error("the channel is open")
		}
		ch := "/channels/" + exam.ID
		has(1, "GET "+at+"/channels", "Talk Exam")
		has(2, "GET "+at+"/channels", "Talk Exam")
		do(3, "GET "+ch, "", 404)
		do(0, "GET "+ch, "", 404)
		if n := len(do(1, "GET "+ch+"/rules", "", 200).Items); n != 2 {
			t.Errorf("there are %d rules", n)
		}
		do(1, "PUT "+ch+"/rules", `{"rules":[{"allow":["fly"]}]}`, 422)
		do(1, "PUT "+ch+"/rules", `{"rules":[{"person":"0000000000002","allow":["view"],"deny":["write"]}]}`, 204)
		for _, r := range do(1, "GET "+ch+"/members/p2/rights", "", 200).Items {
			if r.Has != (r.Right == "view") {
				t.Errorf("the right %s is %v", r.Right, r.Has)
			}
		}
		do(1, "PATCH "+ch, `{"move":"up","about":"In June"}`, 200)
		has(1, "GET "+at+"/channels", "Exam Talk")
		do(1, "DELETE "+ch, "", 204)
		do(1, "GET "+ch, "", 404)

		do(1, "PUT "+at+"/goal", `{"until":"2001-01-01"}`, 422)
		do(1, "PUT "+at+"/goal", `{"thing":"section:math/L1/01-lines"}`, 204)
		do(3, "PUT "+at+"/goal", `{"thing":"section:math/L1/01-lines"}`, 403)
		do(3, "PUT "+at+"/place", `{"show":true}`, 204)
		do(0, "GET "+at+"/goal", "", 401)
		do(1, "GET "+at+"/goal", "", 200)
		do(1, "DELETE "+at+"/goal", "", 204)

		do(1, "PUT "+at+"/co-owners/p2", "", 204)
		do(1, "DELETE "+at+"/members/p3", "", 204)
		do(3, "GET "+at+"/members", "", 403)
		do(3, "POST "+at+"/join", `{"agree":true}`, 403)
		has(1, "GET "+at+"/removed", "p3")
		do(1, "DELETE "+at+"/removed/p3", "", 204)
		has(1, "GET "+at+"/removed", "")

		do(1, "DELETE "+at+"/members/p1", "", 409)
		do(2, "PUT "+at+"/owner", `{"handle":"p2"}`, 403)
		do(1, "PUT "+at+"/owner", `{"handle":"p2"}`, 204)
		do(2, "DELETE "+at+"/co-owners/p1", "", 204)
		do(1, "DELETE "+at+"/members/p1", "", 204)
		do(1, "DELETE "+at, "", 403)
		do(2, "DELETE "+at, "", 204)
		do(2, "GET "+at, "", 404)
	}, event.Migrations, db.Set{Feature: "group", FS: (*group.Service)(nil).Migrations()})
}
