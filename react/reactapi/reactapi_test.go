package reactapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/react/reactapi"
	"github.com/tamnd/learn3/ref"
)

// crowd has the people 1 and 2.
type crowd struct{}

func (crowd) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		out[i] = access.Person{ID: i, Handle: "person" + strconv.Itoa(int(i))}
	}
	return out, nil
}
func (crowd) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }
func (crowd) Hidden(context.Context, id.ID) ([]id.ID, error)              { return nil, nil }
func (crowd) Blocks(context.Context, id.ID, id.ID) (bool, error)          { return false, nil }

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		reply, seen := ref.Of(ref.Post, 100), true
		s, err := react.New(d, react.Options{People: crowd{}, Cards: func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			if !seen || refs[0] != reply {
				return nil, nil
			}
			return map[ref.Ref]ref.Card{reply: {Ref: reply, Author: 1, Helps: true}}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		reactapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int, want string) {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1/reactions"+path, strings.NewReader(body))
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
			if resp.StatusCode != status || want != "" && strings.TrimSpace(string(b)) != want {
				t.Errorf("%s: the answer is %d %s, want %d %s", route, resp.StatusCode, b, status, want)
			}
		}
		object := "?object=" + url.QueryEscape(reply.String())
		thumb := object + "&what=" + url.QueryEscape("👍")

		do(0, "GET "+object, "", 200, `{"items":[]}`)
		do(2, "PUT ", `{"object":"`+reply.String()+`","what":"👍"}`, 200, `{"items":[{"what":"👍","count":1,"mine":true}]}`)
		do(2, "PUT ", `{"object":"`+reply.String()+`","what":"helped"}`, 200, `{"items":[{"what":"helped","count":1,"mine":true},{"what":"👍","count":1,"mine":true}]}`)
		do(1, "PUT ", `{"object":"`+reply.String()+`","what":"helped"}`, 403, "")
		do(0, "PUT ", `{"object":"`+reply.String()+`","what":"👍"}`, 401, "")
		do(2, "PUT ", `{"object":"post:zz","what":"👍"}`, 404, "")
		do(0, "GET "+object, "", 200, `{"items":[{"what":"helped","count":1},{"what":"👍","count":1}]}`)
		do(0, "GET /people"+object, "", 200, "")
		do(0, "GET ?object=post:zz", "", 404, "")
		do(2, "DELETE "+object+"&what=helped", "", 200, `{"items":[{"what":"👍","count":1,"mine":true}]}`)

		// A person can take a reaction back after the thing is hidden from them.
		seen = false
		do(2, "DELETE "+thumb, "", 200, `{"items":[]}`)
		seen = true
		do(2, "GET "+object, "", 200, `{"items":[]}`)
	}, event.Migrations, db.Set{Feature: "react", FS: (*react.Service)(nil).Migrations()})
}
