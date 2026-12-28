package shelfapi_test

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
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/shelf"
	"github.com/tamnd/learn3/shelf/shelfapi"
)

// crowd has the people p1, p2 and so on.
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

type item struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Thing string `json:"thing"`
	Title string `json:"title"`
	By    struct {
		Handle string `json:"handle"`
	} `json:"by"`
	Take bool `json:"take"`
	Text *struct {
		HTML string `json:"html"`
	} `json:"text"`
	Items []item `json:"items"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ids, err := id.NewSource(1, nil)
		if err != nil {
			t.Fatal(err)
		}
		const space id.ID = 50
		// Everybody can read the shelf, and the people 1 and 2 can write there. Each person has one note, and there is one article.
		rack := func(_ context.Context, v access.Viewer, x id.ID) (shelf.Shelf, error) {
			if x != space {
				return shelf.Shelf{}, nil
			}
			return shelf.Shelf{ID: x, Name: "Notes", Group: ref.Card{Ref: ref.Of(ref.Group, id.ID(9))}, Rights: shelf.Rights{Read: true, Write: v.User == 1 || v.User == 2}}, nil
		}
		s, err := shelf.New(d, shelf.Options{
			People: crowd{}, IDs: ids, Shelves: rack,
			Open: func(ctx context.Context, v access.Viewer) ([]shelf.Shelf, error) {
				x, err := rack(ctx, v, space)
				return []shelf.Shelf{x}, err
			},
			Mine: func(_ context.Context, v access.Viewer, thing ref.Ref) (bool, error) {
				return thing.Kind == ref.Article || thing == ref.Of(ref.Note, v.User), nil
			},
			Cards: func(_ context.Context, _ access.Viewer, things []ref.Ref) (map[ref.Ref]ref.Card, error) {
				out := map[ref.Ref]ref.Card{}
				for _, x := range things {
					out[x] = ref.Card{Ref: x, Title: "A title"}
				}
				return out, nil
			},
			Text: func(context.Context, access.Viewer, doc.View, ref.Ref) (shelf.Text, error) {
				return shelf.Text{HTML: "<p>text</p>"}, nil
			},
			Member: func(context.Context, id.ID, id.ID) (bool, error) { return true, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		shelfapi.New(s, shelfapi.Options{}).Routes(m)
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
		at := "/shelf/" + space.String()
		note, article := ref.Of(ref.Note, id.ID(1)).String(), ref.Of(ref.Article, id.ID(7)).String()
		do(0, "GET /shelf", "", 401)
		if list := do(1, "GET /shelf", "", 200); len(list.Items) != 1 || list.Items[0].Name != "Notes" {
			t.Errorf("the shelves are %+v", list)
		}
		do(0, "POST "+at, `{"thing":"`+note+`"}`, 401)
		do(3, "POST "+at, `{"thing":"`+article+`"}`, 403)
		do(2, "POST "+at, `{"thing":"`+note+`"}`, 403)
		do(1, "POST /shelf/"+id.ID(51).String(), `{"thing":"`+note+`"}`, 404)
		one := do(1, "POST "+at, `{"thing":"`+note+`"}`, 200)
		if one.Thing != note || one.By.Handle != "p1" || !one.Take || one.Title != "A title" {
			t.Errorf("the entry is %+v", one)
		}
		do(1, "POST "+at, `{"thing":"`+note+`"}`, 409)
		two := do(2, "POST "+at, `{"thing":"`+article+`"}`, 200)
		if list := do(0, "GET "+at, "", 200); len(list.Items) != 2 || list.Items[0].ID != two.ID {
			t.Errorf("the shelf has %+v", list)
		}
		if got := do(0, "GET /shelved/"+one.ID, "", 200); got.Text == nil || got.Text.HTML != "<p>text</p>" {
			t.Errorf("the note is %+v", got)
		}
		if got := do(0, "GET /shelved/"+two.ID, "", 200); got.Text != nil || got.Thing != article {
			t.Errorf("the article is %+v", got)
		}
		do(2, "DELETE /shelved/"+one.ID, "", 403)
		do(1, "DELETE /shelved/"+one.ID, "", 204)
		do(1, "GET /shelved/"+one.ID, "", 404)
	}, db.Set{Feature: "shelf", FS: (*shelf.Service)(nil).Migrations()})
}
