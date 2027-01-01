package roomapi_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/room"
	"github.com/tamnd/learn3/room/roomapi"
)

type item struct {
	ID     string `json:"id"`
	Work   int    `json:"work"`
	Rest   int    `json:"rest"`
	Most   int    `json:"most"`
	Ended  string `json:"ended"`
	Items  []item `json:"items"`
	People []struct {
		Person struct {
			Name string `json:"name"`
		} `json:"person"`
		Doing string `json:"doing"`
	} `json:"people"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ids, err := id.NewSource(1, nil)
		if err != nil {
			t.Fatal(err)
		}
		hub := live.NewHub(d, live.Options{Log: slog.New(slog.DiscardHandler)})
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- hub.Run(ctx) }()
		defer func() {
			stop()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}()
		for !hub.Running() {
			time.Sleep(time.Millisecond)
		}
		s, err := room.New(d, room.Options{
			Group: func(_ context.Context, v access.Viewer, x id.ID) (ref.Card, error) {
				if v.User > 2 {
					return ref.Card{}, errs.New(errs.Denied, "only for members")
				}
				return ref.Card{Ref: ref.Of(ref.Group, x), Title: "Topology"}, nil
			},
			Members: func(_ context.Context, _ access.Viewer, _ id.ID, people []id.ID) (out []access.Person, err error) {
				for _, p := range people {
					out = append(out, access.Person{ID: p, Name: "Person " + strconv.Itoa(int(p))})
				}
				return out, nil
			},
			Live: func() *live.Hub { return hub }, IDs: ids,
		})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		roomapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int) (out item) {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1"+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Person", strconv.Itoa(person))
			if body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != status {
				t.Fatalf("%s as %d gives %d, want %d: %s", route, person, resp.StatusCode, status, b)
			}
			if status == http.StatusOK {
				if err := json.Unmarshal(b, &out); err != nil {
					t.Fatal(err)
				}
			}
			return out
		}
		group := "/groups/" + id.ID(50).String() + "/study"
		if a := do(1, "GET "+group, "", 200); len(a.Items) != 0 {
			t.Errorf("a group without a room has %+v", a.Items)
		}
		do(0, "GET "+group, "", 401)
		do(3, "GET "+group, "", 403)
		do(3, "POST "+group, "{}", 403)
		do(1, "POST "+group, `{"work": 1}`, 422)
		x := do(1, "POST "+group, `{"work": 50, "rest": 10}`, 200)
		if x.Work != 50 || x.Rest != 10 || len(x.People) != 0 || x.Ended != "" {
			t.Errorf("the new room is %+v", x)
		}
		if y := do(2, "POST "+group, "{}", 200); y.ID != x.ID {
			t.Errorf("the second person is in %s and not in %s", y.ID, x.ID)
		}
		here := "/study/" + x.ID + "/here"
		open, err := id.Parse(x.ID)
		if err != nil {
			t.Fatal(err)
		}
		// The hub hears who is there through the database.
		until := func(n int) {
			t.Helper()
			for range 5000 {
				if len(hub.Visits(open)) == n {
					return
				}
				time.Sleep(time.Millisecond)
			}
			t.Fatalf("there are %v, want %d", hub.Visits(open), n)
		}
		do(1, "PUT "+here, `{"doing": "read"}`, 200)
		until(1)
		do(1, "PUT "+here, `{"doing": "sleep"}`, 422)
		do(3, "PUT "+here, `{"doing": "read"}`, 404)
		if y := do(2, "PUT "+here, `{"doing": "cards"}`, 200); len(y.People) != 2 || y.People[1].Person.Name != "Person 2" || y.People[1].Doing != "cards" {
			t.Errorf("the room has %+v", y.People)
		}
		until(2)
		if a := do(1, "GET "+group, "", 200); len(a.Items) != 1 || a.Items[0].Ended != "" || len(a.Items[0].People) != 2 {
			t.Errorf("the group has %+v", a.Items)
		}
		do(1, "DELETE "+here, "", 200)
		until(1)
		if y := do(2, "DELETE "+here, "", 200); y.Ended == "" || y.Most != 2 {
			t.Errorf("after the last one left, the room is %+v", y)
		}
		do(2, "PUT "+here, `{"doing": "cards"}`, 409)
		if a := do(1, "GET "+group, "", 200); len(a.Items) != 1 || a.Items[0].Ended == "" {
			t.Errorf("after the end, the group has %+v", a.Items)
		}
	}, event.Migrations, access.Migrations, db.Set{Feature: "room", FS: (*room.Service)(nil).Migrations()})
}
