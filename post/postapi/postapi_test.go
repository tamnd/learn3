package postapi_test

import (
	"context"
	"encoding/json/v2"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/blob/blobapi"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/post/postapi"
	"github.com/tamnd/learn3/ref"
)

// everybody has one list for each person, with the id of the person.
func everybody(_ context.Context, _ access.Viewer, list id.ID) ([]id.ID, error) {
	if list == 1 {
		return nil, errs.New(errs.NotFound, "no list")
	}
	return []id.ID{list}, nil
}

// tagged finds the one post whose id is the tag, and says that there are more.
func tagged(tag string) (post.Find, error) {
	x, err := id.Parse(tag)
	if err != nil {
		return nil, errs.New(errs.NotFound, "no tag")
	}
	return func(context.Context, access.Viewer, id.ID) ([]id.ID, id.ID, error) { return []id.ID{x}, x, nil }, nil
}

type site struct {
	t   *testing.T
	url string
	app *learn3.App
}

func each(t *testing.T, fn func(s *site)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		people, err := account.New(d, account.Options{SignUp: account.Open})
		if err != nil {
			t.Fatal(err)
		}
		var app *learn3.App
		cards := func(ctx context.Context, r []ref.Ref) (map[ref.Ref]ref.Card, error) { return app.Cards(ctx, r) }
		ids, err := id.NewSource(0, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		files, err := blob.NewFolder(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { files.Close() })
		pictures, err := blob.NewPictures(d, blob.Options{Store: files, IDs: ids})
		if err != nil {
			t.Fatal(err)
		}
		posts, err := post.New(d, post.Options{IDs: ids, Pictures: pictures, People: people, Follows: people.Following, Cards: cards, Newcomers: &post.Newcomers{}, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6}})
		if err != nil {
			t.Fatal(err)
		}
		api := accountapi.New(people, accountapi.Options{})
		app, err = learn3.New(learn3.Config{DB: d, Log: slog.New(slog.DiscardHandler), HTTP: httpx.Options{Authenticate: api.Authenticate}}, people, api, pictures, blobapi.New(pictures), posts, postapi.New(posts, postapi.Options{Find: people.Find, List: everybody, Tagged: tagged}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(app.Handler())
		t.Cleanup(srv.Close)
		fn(&site{t, srv.URL, app})
	})
}

// do sends a request, checks the status, and returns the answer.
func (s *site) do(token, route, body string, want int) (out answer) {
	s.t.Helper()
	method, path, _ := strings.Cut(route, " ")
	r, err := http.NewRequestWithContext(s.t.Context(), method, s.url+"/api/v1"+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(body, "\x89PNG") {
		r.Header.Set("Content-Type", "image/png")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	if resp.StatusCode != want {
		s.t.Fatalf("%s: the status is %d, want %d: %s", route, resp.StatusCode, want, b)
	}
	if kind := resp.Header.Get("Content-Type"); kind == "image/png" {
		out.Kind = kind
	} else if len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			s.t.Fatalf("%s: %v: %s", route, err, b)
		}
	}
	return out
}

// answer has the fields of all answers that the tests read. The ids are strings, as in a browser.
type answer struct {
	Kind     string         `json:"-"` // of a picture
	Token    string         `json:"token"`
	ID       string         `json:"id"`
	Text     string         `json:"text"`
	HTML     string         `json:"html"`
	Version  int            `json:"version"`
	Field    string         `json:"field"`
	Before   string         `json:"before"`
	Post     *answer        `json:"post"`
	Quote    *answer        `json:"quote"`
	Replies  any            `json:"replies"`
	Items    []answer       `json:"items"`
	Next     string         `json:"next"`
	Pictures []post.Picture `json:"pictures"`
	Poll     *post.Poll     `json:"poll"`
	Author   struct {
		ID     string `json:"id"`
		Handle string `json:"handle"`
	} `json:"author"`
}

func (s *site) signUp(handle string) string {
	s.t.Helper()
	return s.do("", "POST /account/signup", `{"handle":"`+handle+`","password":"a long secret of nobody","year":1990}`, 201).Token
}

// A program that sends a post again after a broken connection does not make a second one.
func TestPostOnce(t *testing.T) {
	each(t, func(s *site) {
		kim := s.signUp("kim")
		send := func(text string, want int) (a answer) {
			t.Helper()
			r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/api/v1/posts", strings.NewReader(`{"text":"`+text+`"}`))
			if err != nil {
				t.Fatal(err)
			}
			r.Header = http.Header{"Content-Type": {"application/json"}, "Authorization": {"Bearer " + kim}, "Idempotency-Key": {"7c0e"}}
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if err := json.UnmarshalRead(resp.Body, &a); err != nil || resp.StatusCode != want {
				t.Fatalf("the status is %d, want %d: %+v %v", resp.StatusCode, want, a, err)
			}
			return a
		}
		send(" ", 422)
		first := send("A matrix.", 201)
		if again := send("A matrix.", 201); again.ID != first.ID || again.HTML != first.HTML {
			t.Errorf("the second answer is %+v, want %+v", again, first)
		}
		send("Another matrix.", 422)
		if a := s.do("", "GET /posts", "", 200); texts(a) != "A matrix." {
			t.Errorf("the posts are %s", texts(a))
		}
	})
}

func texts(l answer) string {
	var out []string
	for _, p := range l.Items {
		out = append(out, p.Text)
	}
	return strings.Join(out, "|")
}

func TestPosts(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")

		s.do("", "POST /posts", `{"text":"Who am I?"}`, 401)
		if a := s.do(kim, "POST /posts", `{"text":"   "}`, 422); a.Field != "text" {
			t.Fatalf("the error is for the field %q", a.Field)
		}
		p := s.do(kim, "POST /posts", `{"text":"The *rank* of a matrix. Ask @lan."}`, 201)
		if !strings.Contains(p.HTML, "<em>rank</em>") || !strings.Contains(p.HTML, `href="/@lan"`) {
			t.Fatalf("the HTML is %s", p.HTML)
		}

		r := s.do(lan, "POST /posts", `{"text":"It is the number of pivots.","reply_to":"`+p.ID+`"}`, 201)
		q := s.do(lan, "POST /posts", `{"text":"Good question.","quote":"`+p.ID+`"}`, 201)
		if q.Quote == nil || q.Quote.ID != p.ID {
			t.Fatalf("the quote is %+v", q.Quote)
		}
		talk := s.do("", "GET /posts/"+p.ID+"/talk", "", 200)
		if list, _ := talk.Replies.([]any); talk.Post.ID != p.ID || len(list) != 1 {
			t.Fatalf("the talk is %+v", talk)
		}

		s.do(lan, "PATCH /posts/"+p.ID, `{"text":"Mine now.","version":1}`, 403)
		if e := s.do(kim, "PATCH /posts/"+p.ID, `{"text":"The rank of $A$.","version":1}`, 200); e.Version != 2 {
			t.Fatalf("the version is %d", e.Version)
		}
		s.do(kim, "PATCH /posts/"+p.ID, `{"text":"An old page.","version":1}`, 409)
		v := s.do("", "GET /posts/"+p.ID+"/versions", "", 200)
		if len(v.Items) != 2 || !strings.Contains(v.Items[0].HTML, `href="/@lan"`) {
			t.Fatalf("the versions are %+v", v.Items)
		}

		if got := texts(s.do("", "GET /posts", "", 200)); got != "Good question.|The rank of $A$." {
			t.Fatalf("the public posts are %s", got)
		}
		if got := texts(s.do("", "GET /people/Kim/posts", "", 200)); got != "The rank of $A$." {
			t.Fatalf("the posts of Kim are %s", got)
		}
		s.do("", "GET /people/nobody/posts", "", 404)
		if got := texts(s.do("", "GET /lists/"+p.Author.ID+"/posts", "", 200)); got != "The rank of $A$." {
			t.Fatalf("the posts of the list are %s", got)
		}
		s.do("", "GET /lists/"+id.ID(1).String()+"/posts", "", 404)
		l := s.do("", "GET /tags/"+p.ID+"/posts", "", 200)
		if got := texts(l); got != "The rank of $A$." || l.Next != p.ID {
			t.Fatalf("the posts with the tag are %s, and the next page is %q", got, l.Next)
		}
		s.do("", "GET /tags/none/posts", "", 404)

		s.do(lan, "DELETE /posts/"+r.ID, "", 204)
		s.do(lan, "GET /posts/"+r.ID, "", 404)
		s.do(lan, "GET /posts/word", "", 404)
	})
}

func TestPictures(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		var b strings.Builder
		if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 30, 20))); err != nil {
			t.Fatal(err)
		}
		s.do("", "POST /pictures", b.String(), 401)
		s.do(kim, "POST /pictures", "\x89PNG and no more", 422)
		x := s.do(kim, "POST /pictures", b.String(), 201)
		if a := s.do(kim, "GET /pictures/"+x.ID, "", 200); a.Kind != "image/png" {
			t.Errorf("the type is %q", a.Kind)
		}
		s.do(lan, "GET /pictures/"+x.ID, "", 404)
		s.do(kim, "GET /pictures/word", "", 404)

		p := s.do(kim, "POST /posts", `{"pictures":[{"id":"`+x.ID+`","alt":"a field"}]}`, 201)
		if len(p.Pictures) != 1 || p.Pictures[0] != (post.Picture{N: 1, Alt: "a field", Width: 30, Height: 20}) {
			t.Fatalf("the pictures are %+v", p.Pictures)
		}
		if a := s.do("", "GET /posts/"+p.ID+"/pictures/1?large", "", 200); a.Kind != "image/png" {
			t.Errorf("the type is %q", a.Kind)
		}
		s.do("", "GET /posts/"+p.ID+"/pictures/2", "", 404)
		s.do(kim, "GET /pictures/"+x.ID, "", 404)
		if e := s.do(kim, "PATCH /posts/"+p.ID, `{"text":"","alts":["a hill"],"version":1}`, 200); e.Pictures[0].Alt != "a hill" {
			t.Errorf("the pictures are %+v", e.Pictures)
		}
	})
}

func TestPolls(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		if a := s.do(kim, "POST /posts", `{"text":"Which one?","poll":{"choices":["one"],"days":1}}`, 422); a.Field != "choice" {
			t.Fatalf("the error is for the field %q", a.Field)
		}
		p := s.do(kim, "POST /posts", `{"text":"Which one?","poll":{"choices":["*one*","two"],"days":1}}`, 201)
		if p.Poll == nil || len(p.Poll.Choices) != 2 || p.Poll.Choices[0].HTML != "<em>one</em>" {
			t.Fatalf("the poll is %+v", p.Poll)
		}
		s.do("", "PUT /posts/"+p.ID+"/vote", `{"choice":2}`, 401)
		s.do(lan, "PUT /posts/"+p.ID+"/vote", `{"choice":3}`, 422)
		if a := s.do(lan, "PUT /posts/"+p.ID+"/vote", `{"choice":2}`, 200); a.Poll.Voted != 2 || a.Poll.Choices[1].Votes != 1 {
			t.Fatalf("the poll is %+v", a.Poll)
		}
		s.do(lan, "PUT /posts/"+p.ID+"/vote", `{"choice":1}`, 409)
		if a := s.do("", "GET /posts/"+p.ID, "", 200); a.Poll.Results || a.Poll.Voters != 1 || a.Poll.Choices[1].Votes != 0 {
			t.Fatalf("a visitor sees %+v", a.Poll)
		}
	})
}

func TestTimeline(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		s.do("", "GET /timeline", "", 401)
		p := s.do(kim, "POST /posts", `{"text":"For my followers.","audience":"followers"}`, 201)
		s.do(lan, "GET /posts/"+p.ID, "", 404)
		if got := texts(s.do(lan, "GET /timeline", "", 200)); got != "" {
			t.Fatalf("the timeline has %s", got)
		}
		s.do(lan, "PUT /account/people/following/kim", "", 200)
		if got := texts(s.do(lan, "GET /timeline", "", 200)); got != "For my followers." {
			t.Fatalf("the timeline has %q", got)
		}
		if a := s.do(lan, "POST /timeline/seen", `{"post":"`+p.ID+`"}`, 200); a.Before != "" {
			t.Fatalf("the first visit has %s", a.Before)
		}

		for range 51 {
			s.do(kim, "POST /posts", `{"text":"One of many."}`, 201)
		}
		l := s.do(lan, "GET /timeline", "", 200)
		if len(l.Items) != 50 || l.Next == "" {
			t.Fatalf("the page has %d posts and the next one is %q", len(l.Items), l.Next)
		}
		if l = s.do(lan, "GET /timeline?before="+l.Next, "", 200); len(l.Items) != 2 || l.Next != "" {
			t.Fatalf("the last page has %d posts and the next one is %q", len(l.Items), l.Next)
		}
	})
}

// A token can do only what its scopes say.
func TestScopes(t *testing.T) {
	each(t, func(s *site) {
		kim := s.signUp("kim")
		reader := s.do(kim, "POST /account/tokens", `{"name":"reader","scopes":["posts:read"],"days":30}`, 201).Token
		s.do(reader, "GET /timeline", "", 200)
		s.do(reader, "POST /posts", `{"text":"I only read."}`, 403)
		for _, want := range []string{postapi.Read, postapi.Write} {
			if !strings.Contains(strings.Join(s.app.Scopes(), " "), want) {
				t.Errorf("the scope %s is missing", want)
			}
		}
	})
}
