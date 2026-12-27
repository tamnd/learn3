package listapi_test

import (
	"context"
	"encoding/json"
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
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/list"
	"github.com/tamnd/learn3/list/listapi"
)

// crowd has the people p1, p2 and p3.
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
	if err != nil || n > 3 {
		return 0, errs.New(errs.NotFound, "there is no person with this user name")
	}
	return id.ID(n), nil
}

type item struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Handle  string `json:"handle"`
	People  any    `json:"people"`
	Follows bool   `json:"follows"`
	Items   []item `json:"items"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s, err := list.New(d, list.Options{People: crowd{}})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		listapi.New(s, find).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		// do returns the answer and the names or handles in it.
		do := func(person int, route, body string, status int) (out item, names string) {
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
			for _, i := range out.Items {
				names += i.Name + i.Handle + " "
			}
			return out, strings.TrimSpace(names)
		}
		has := func(person int, route, want string) {
			t.Helper()
			if _, got := do(person, route, "", 200); got != want {
				t.Errorf("%s for %d: the answer has %q, want %q", route, person, got, want)
			}
		}

		do(0, "GET /lists", "", 401)
		do(0, "POST /lists", `{"name":"x"}`, 401)
		do(1, "POST /lists", `{"name":""}`, 422)
		l, _ := do(1, "POST /lists", `{"name":"Topology"}`, 201)
		at := "/lists/" + l.ID
		do(1, "PUT "+at+"/people/p2", "", 204)
		do(1, "PUT "+at+"/people/p3", "", 204)
		do(1, "PUT "+at+"/people/p4", "", 404)
		do(2, "GET "+at, "", 404)
		has(1, "GET "+at+"/people", "p3 p2")
		has(2, "GET /people/p1/lists", "")

		if l, _ = do(1, "PATCH "+at, `{"name":"Knots","public":true}`, 200); l.Name != "Knots" {
			t.Errorf("the name is %q", l.Name)
		}
		do(2, "PATCH "+at, `{"name":"Mine"}`, 403)
		has(0, "GET /people/p1/lists", "Knots")
		has(2, "GET /lists?which=with", "Knots")
		has(2, "GET /lists", "")
		do(2, "GET /lists?which=all", "", 422)
		do(2, "PUT "+at+"/follow", "", 204)
		if l, _ = do(2, "GET "+at, "", 200); !l.Follows {
			t.Error("the person does not follow the list")
		}
		has(2, "GET /lists?which=followed", "Knots")
		do(2, "DELETE "+at+"/follow", "", 204)
		has(2, "GET /lists?which=followed", "")
		do(2, "DELETE "+at+"/people/p3", "", 403)
		do(2, "DELETE "+at+"/people/p2", "", 204)
		do(1, "PUT "+at+"/people/p2", "", 403)
		has(0, "GET "+at+"/people", "p3")
		do(2, "DELETE "+at, "", 403)
		do(1, "DELETE "+at, "", 204)
		do(1, "GET "+at, "", 404)
	}, event.Migrations, db.Set{Feature: "list", FS: (*list.Service)(nil).Migrations()})
}
