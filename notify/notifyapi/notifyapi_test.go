package notifyapi_test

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
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/notify"
	"github.com/tamnd/learn3/notify/notifyapi"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/webpush/pushtest"
)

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

func cards(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	for _, r := range refs {
		out[r] = ref.Card{Ref: r, Title: "The " + r.String(), URL: "/" + r.Key}
	}
	return out, nil
}

type answer struct {
	Items []struct {
		What   string                    `json:"what"`
		People []struct{ Handle string } `json:"people"`
		Count  int                       `json:"count"`
		New    bool                      `json:"new"`
		ID     string                    `json:"id"`
		Name   string                    `json:"name"`
	} `json:"items"`
	Until     string                    `json:"until"`
	New       int                       `json:"new"`
	Topics    map[string]notify.Channel `json:"topics"`
	Letters   string                    `json:"letters"`
	QuietFrom int                       `json:"quiet_from"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		bus := event.NewBus(d, slog.New(slog.DiscardHandler))
		s, err := notify.New(d, notify.Options{
			Kinds: []string{"answer"},
			News: func(_ context.Context, e event.Event) ([]notify.News, error) {
				return []notify.News{{Person: 1, What: notify.Answered, About: e.About[0], Object: e.Object, Actor: e.Actor}}, nil
			},
			Cards: cards, People: crowd{}, Push: new(pushtest.Box),
			Sessions: func(context.Context, id.ID) (map[id.ID]string, error) {
				return map[id.ID]string{7: "Firefox, Linux"}, nil
			},
			Viewer: func(_ context.Context, p id.ID) (access.Viewer, error) { return access.Viewer{User: p}, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		s.Subscribe(bus)
		answered := func(actor id.ID) {
			t.Helper()
			if err := d.Write(t.Context(), func(tx *db.Tx) error {
				return event.Append(tx, event.Event{Kind: "answer", Actor: actor, Object: ref.Of(ref.Comment, 50+actor), About: []ref.Ref{ref.Of(ref.Thread, id.ID(9))}}, nil)
			}); err != nil {
				t.Fatal(err)
			}
			if err := bus.Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		notifyapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int) (out answer) {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1/notifications"+path, strings.NewReader(body))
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
			if status == http.StatusOK {
				if err := json.Unmarshal(b, &out); err != nil {
					t.Fatal(err)
				}
			}
			return out
		}

		do(0, "GET ", "", 401)
		do(0, "POST /seen", `{}`, 401)
		do(0, "GET /settings", "", 401)
		do(0, "PUT /settings", `{}`, 401)
		do(1, "GET ?before=x!", "", 422)
		if got := do(1, "GET ", "", 200); got.Items == nil || len(got.Items) != 0 || got.New != 0 {
			t.Errorf("the empty list is %+v", got)
		}

		answered(2)
		answered(3)
		got := do(1, "GET ", "", 200)
		if len(got.Items) != 1 || got.Items[0].What != "answered" || got.Items[0].Count != 2 || !got.Items[0].New || len(got.Items[0].People) != 2 || got.Items[0].People[0].Handle != "p3" || got.New != 2 {
			t.Fatalf("the list is %+v", got)
		}
		if again := do(1, "GET ", "", 200); again.New != 2 {
			t.Errorf("reading the list marked it as seen: %+v", again)
		}
		answered(4)
		do(2, "POST /seen", `{"until":"`+got.Until+`"}`, 204) // another person
		do(1, "POST /seen", `{"until":"`+got.Until+`"}`, 204)
		if got = do(1, "GET ", "", 200); len(got.Items) != 2 || got.New != 1 || !got.Items[0].New || got.Items[1].New {
			t.Errorf("after the mark the list is %+v", got)
		}

		if got = do(1, "GET /settings", "", 200); got.Letters != "day" || got.QuietFrom != 22 || got.Topics["replies"] != (notify.Channel{Page: true, Mail: notify.Digest, Push: true}) {
			t.Errorf("the settings are %+v", got)
		}
		do(1, "PUT /settings", `{"letters":"often"}`, 422)
		do(1, "PUT /settings", `{"topics":{"moderation":{"page":false,"mail":"off"}}}`, 422)
		do(1, "PUT /settings", `{"quiet_from":0,"topics":{"thanks":{"page":false,"mail":"soon"}}}`, 200)
		if got = do(1, "GET /settings", "", 200); got.Letters != "day" || got.QuietFrom != 0 || got.Topics["thanks"] != (notify.Channel{Mail: notify.Soon}) || !got.Topics["replies"].Page {
			t.Errorf("the settings are %+v", got)
		}

		do(0, "GET /devices", "", 401)
		if got = do(1, "GET /devices", "", 200); got.Items == nil || len(got.Items) != 0 {
			t.Errorf("without a device the list is %+v", got)
		}
		if err := s.AddDevice(t.Context(), access.Viewer{User: 1, Session: 7}, pushtest.Browser(t, "one")); err != nil {
			t.Fatal(err)
		}
		if got = do(1, "GET /devices", "", 200); len(got.Items) != 1 || got.Items[0].Name != "Firefox, Linux" {
			t.Fatalf("the devices are %+v", got)
		}
		do(2, "DELETE /devices/"+got.Items[0].ID, "", 204) // another person
		if again := do(1, "GET /devices", "", 200); len(again.Items) != 1 {
			t.Error("another person removed the device")
		}
		do(1, "DELETE /devices/"+got.Items[0].ID, "", 204)
		if got = do(1, "GET /devices", "", 200); len(got.Items) != 0 {
			t.Errorf("after the end the devices are %+v", got)
		}
	}, event.Migrations, db.Set{Feature: "notify", FS: (*notify.Service)(nil).Migrations()})
}
