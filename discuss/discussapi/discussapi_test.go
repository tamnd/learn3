package discussapi_test

import (
	"context"
	"encoding/json/v2"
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
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/discuss/discussapi"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

// cards knows all exercises.
func cards(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	for _, r := range refs {
		if r.Kind == ref.Exercise {
			out[r] = ref.Card{Ref: r, Title: r.Key, URL: "/" + r.Key}
		}
	}
	return out, nil
}

// names says that exr:rank had the name exr:old.
func names(_ context.Context, x ref.Ref) ([]ref.Ref, error) {
	list := []ref.Ref{x}
	if x.Key == "math/exr:rank" {
		list = append(list, ref.Ref{Kind: ref.Exercise, Key: "math/exr:old"})
	}
	return list, nil
}

// places knows an article of the person who signed up first, and two prompts in a page.
func places(ctx context.Context, spots []discuss.Spot) (map[discuss.Spot]discuss.Place, error) {
	out := map[discuss.Spot]discuss.Place{}
	for _, s := range spots {
		switch c := (ref.Card{Ref: s.About, Title: "On ranks", URL: "/ranks"}); {
		case s.About.Kind == ref.Article && s.N == 0:
			if v := access.From(ctx); v.SignedIn() && s.About == ref.Of(ref.Article, v.User) {
				c.Author = v.User
			}
			out[s] = discuss.Place{Card: c, Title: c.Title, Audience: access.Everybody}
		case s.About.Kind == ref.Section && s.N > 0 && s.N < 3:
			out[s] = discuss.Place{Card: c, Title: "Is it true?", HTML: "<p>Is it <b>true</b>?</p>", Audience: access.Everybody}
		}
	}
	return out, nil
}

// passage knows the text of each exercise.
func passage(_ context.Context, thing ref.Ref, _ string) (discuss.Passage, error) {
	return discuss.Passage{Edition: "1", Lang: "en", Text: "Find the rank of $A$.", Sum: thing.Key}, nil
}

// attempt says that each person has one finished work, whose id is the one of the person.
func attempt(ctx context.Context, x id.ID) (discuss.Attempt, error) {
	if access.From(ctx).User != x {
		return discuss.Attempt{}, errs.New(errs.NotFound, "there is no such attempt")
	}
	return discuss.Attempt{Exercise: ref.Ref{Kind: ref.Exercise, Key: "math/exr:rank"}, Text: "Take a row.\n\nIt is *zero*.", Hint: true}, nil
}

// forums says that each person has a channel with their own id. Everybody with an account can write there, and that person looks after it.
func forums(_ context.Context, v access.Viewer, channel id.ID) (discuss.Forum, error) {
	if !v.SignedIn() {
		return discuss.Forum{}, nil
	}
	return discuss.Forum{ID: channel, Name: "Talk", Audience: access.In(channel), Rights: discuss.ForumRights{Read: true, History: true, Write: true, Start: true, Close: channel == v.User}}, nil
}

type site struct {
	t   *testing.T
	url string
}

func each(t *testing.T, fn func(s *site)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		people, err := account.New(d, account.Options{SignUp: account.Open})
		if err != nil {
			t.Fatal(err)
		}
		ids, err := id.NewSource(0, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		questions, err := discuss.New(d, discuss.Options{IDs: ids, People: people, Cards: cards, Places: places, Passage: passage, Attempt: attempt, Forums: forums, Subject: "math", Newcomers: &discuss.Newcomers{}, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6}})
		if err != nil {
			t.Fatal(err)
		}
		api := accountapi.New(people, accountapi.Options{})
		app, err := learn3.New(learn3.Config{DB: d, Log: slog.New(slog.DiscardHandler), HTTP: httpx.Options{Authenticate: api.Authenticate}}, people, api, questions, discussapi.New(questions, discussapi.Options{Find: people.Find, Names: names}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(app.Handler())
		t.Cleanup(srv.Close)
		fn(&site{t, srv.URL})
	})
}

// answer has the fields of all answers that the tests read. The ids are strings, as in a browser.
type answer struct {
	Token   string   `json:"token"`
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	HTML    string   `json:"html"`
	Tried   string   `json:"tried"`
	Gives   string   `json:"gives"`
	About   string   `json:"about"`
	Card    ref.Card `json:"card"`
	Number  any      `json:"answers"` // the number of answers of a question, or the answers of a talk
	Marked  any      `json:"marked"`
	Version int      `json:"version"`
	Closed  bool     `json:"closed"`
	Channel string   `json:"channel"`
	May     struct {
		Answer bool `json:"answer"`
		Close  bool `json:"close"`
	} `json:"may"`
	Kind   string   `json:"kind"`
	Field  string   `json:"field"`
	Items  []answer `json:"items"`
	Next   string   `json:"next"`
	Thread any      `json:"thread"`
	Error  struct {
		State   string `json:"state"`
		Edition string `json:"edition"`
		Quote   string `json:"quote"`
	} `json:"error"`
	Proof struct {
		Stage   string   `json:"stage"`
		Verdict string   `json:"verdict"`
		Version int      `json:"version"`
		Hint    bool     `json:"hint"`
		Steps   []string `json:"steps"`
	} `json:"proof"`
	Check struct {
		Verdict   string `json:"verdict"`
		Version   int    `json:"version"`
		Confirmed bool   `json:"confirmed"`
		Remarks   []struct {
			Step int    `json:"step"`
			Text string `json:"text"`
			HTML string `json:"html"`
		} `json:"remarks"`
	} `json:"check"`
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
	if len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			s.t.Fatalf("%s: %v: %s", route, err, b)
		}
	}
	return out
}

func (s *site) signUp(handle string) string {
	s.t.Helper()
	return s.do("", "POST /account/signup", `{"handle":"`+handle+`","password":"a long secret of nobody","year":1990}`, 201).Token
}

func titles(l answer) string {
	var out []string
	for _, x := range l.Items {
		out = append(out, x.Title)
	}
	return strings.Join(out, "|")
}

func TestThreads(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		s.do("", "POST /threads", `{"title":"Why?"}`, 401)
		if a := s.do(kim, "POST /threads", `{"title":""}`, 422); a.Field != "title" {
			t.Errorf("the field is %q", a.Field)
		}
		if a := s.do(kim, "POST /threads", `{"title":"Why?","about":"concept:math/none"}`, 422); a.Field != "about" {
			t.Errorf("the field is %q", a.Field)
		}
		old := s.do(kim, "POST /threads", `{"title":"Why the rank?","text":"See $x$.","tried":"All rows.","about":"exercise:math/exr:old","lang":"en"}`, 201)
		if old.Version != 1 || old.Card.URL != "/math/exr:old" || !strings.Contains(old.HTML, "<code") || old.Tried != "All rows." {
			t.Errorf("the question is %+v", old)
		}
		other := s.do(lan, "POST /threads", `{"title":"What is a line?"}`, 201)

		for query, want := range map[string]string{
			"":                              "What is a line?|Why the rank?",
			"?by=kim":                       "Why the rank?",
			"?about=exercise:math/exr:rank": "Why the rank?",
			"?about=exercise:math/exr:new":  "",
			"?before=" + other.ID:           "Why the rank?",
		} {
			if got := titles(s.do("", "GET /threads"+query, "", 200)); got != want {
				t.Errorf("%q has the questions %q, want %q", query, got, want)
			}
		}
		s.do("", "GET /threads?by=nobody", "", 404)
		s.do("", "GET /threads?near=true", "", 401)
		s.do(kim, "GET /threads?near=true", "", 404) // this site does not know what a person can answer

		one := "/threads/" + old.ID
		hint := s.do(lan, "POST "+one+"/comments", `{"text":"Look at the rows.","gives":"hint"}`, 201)
		s.do(lan, "POST /threads/"+other.ID+"/comments", `{"text":"A hint","gives":"hint"}`, 422)
		reply := s.do(kim, "POST "+one+"/comments", `{"text":"Thank you.","reply_to":"`+hint.ID+`"}`, 201)
		if hint.Gives != "hint" || reply.Thread != old.ID {
			t.Errorf("the texts are %+v and %+v", hint, reply)
		}
		talk := s.do("", "GET "+one+"/comments?page=1", "", 200)
		if list, ok := talk.Number.([]any); !ok || len(list) != 1 {
			t.Errorf("the talk is %+v", talk)
		}

		// Only the person who asked can mark an answer.
		s.do(lan, "PUT "+one+"/answer", `{"answer":"`+hint.ID+`"}`, 403)
		s.do(kim, "PUT "+one+"/answer", `{}`, 422)
		if a := s.do(kim, "PUT "+one+"/answer", `{"answer":"`+hint.ID+`"}`, 200); a.Marked != hint.ID {
			t.Errorf("the mark is on %v, want %s", a.Marked, hint.ID)
		}
		if got := titles(s.do("", "GET /threads?open=true", "", 200)); got != "What is a line?" {
			t.Errorf("the open questions are %q", got)
		}
		s.do(kim, "DELETE "+one+"/answer", "", 204)
		if a := s.do("", "GET "+one, "", 200); a.Marked != nil {
			t.Errorf("the mark is on %v", a.Marked)
		}

		// A change needs the version that the person saw.
		if a := s.do(kim, "PATCH "+one, `{"title":"Why this rank?","version":1}`, 200); a.Title != "Why this rank?" || a.Text != "See $x$." || a.Version != 2 {
			t.Errorf("the question is %+v", a)
		}
		s.do(kim, "PATCH "+one, `{"title":"Again","version":1}`, 409)
		s.do(lan, "PATCH "+one, `{"title":"Mine","version":2}`, 403)
		if a := s.do("", "GET "+one+"/versions", "", 200); titles(a) != "Why the rank?|Why this rank?" {
			t.Errorf("the versions are %q", titles(a))
		}
		s.do(lan, "PATCH /comments/"+hint.ID, `{"text":"Look at the columns.","version":1}`, 200)
		if a := s.do("", "GET /comments/"+hint.ID, "", 200); a.Text != "Look at the columns." || a.Gives != "hint" {
			t.Errorf("the answer is %+v", a)
		}
		if a := s.do("", "GET /comments/"+hint.ID+"/versions", "", 200); len(a.Items) != 2 {
			t.Errorf("the versions are %+v", a.Items)
		}

		s.do(lan, "DELETE /comments/"+reply.ID, "", 403)
		s.do(kim, "DELETE /comments/"+reply.ID, "", 204)
		s.do("", "GET /comments/"+reply.ID, "", 404)
		s.do(kim, "DELETE "+one, "", 204)
		if got := titles(s.do("", "GET /threads", "", 200)); got != "What is a line?" {
			t.Errorf("the questions are %q", got)
		}
	})
}

func TestForum(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		channel := s.do(kim, "GET /account", "", 200).ID
		s.do("", "GET /threads?channel="+channel, "", 404)
		if a := s.do(lan, "POST /threads", `{"title":"Hello","kind":"discussion"}`, 422); a.Field != "kind" {
			t.Errorf("the field is %q", a.Field)
		}
		s.do(lan, "POST /threads", `{"title":"What is a line?"}`, 201)
		one := s.do(lan, "POST /threads", `{"title":"Hello","kind":"discussion","channel":"`+channel+`"}`, 201)
		if one.Channel != channel || one.Kind != "discussion" || !one.May.Answer || one.May.Close {
			t.Errorf("the thread is %+v", one)
		}
		if got := titles(s.do(kim, "GET /threads?channel="+channel, "", 200)); got != "Hello" {
			t.Errorf("the channel has %q", got)
		}
		if got := titles(s.do(kim, "GET /threads", "", 200)); got != "What is a line?" {
			t.Errorf("the site has %q", got)
		}

		s.do(lan, "PUT /threads/"+one.ID+"/closed", `{"closed":true}`, 403)
		if a := s.do(kim, "PUT /threads/"+one.ID+"/closed", `{"closed":true}`, 200); !a.Closed || a.May.Answer || !a.May.Close {
			t.Errorf("the closed thread is %+v", a)
		}
		s.do(lan, "POST /threads/"+one.ID+"/comments", `{"text":"Hello Kim"}`, 403)
		if a := s.do(kim, "PUT /threads/"+one.ID+"/closed", `{"closed":false}`, 200); a.Closed {
			t.Error("the thread is still closed")
		}
		s.do(lan, "POST /threads/"+one.ID+"/comments", `{"text":"Hello Kim"}`, 201)
	})
}

func TestRooms(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		me := s.do(kim, "GET /account", "", 200).ID
		article := "article:" + me

		if a := s.do("", "GET /talk?about="+article, "", 200); a.Title != "" {
			t.Errorf("the empty room is %+v", a)
		}
		s.do("", "GET /talk?about=user:"+me, "", 404)
		s.do("", "GET /talk?about=section:math/a", "", 404)
		s.do("", "GET /talk?about=section:math/a&n=3", "", 404)
		s.do("", "POST /talk", `{"about":"`+article+`","text":"Good."}`, 401)
		s.do(lan, "POST /talk", `{"about":"`+article+`","text":""}`, 422)
		first := s.do(lan, "POST /talk", `{"about":"`+article+`","text":"Good."}`, 201)
		s.do(kim, "POST /talk", `{"about":"`+article+`","text":"Thank you.","reply_to":"`+first.ID+`"}`, 201)
		s.do(lan, "POST /talk", `{"about":"section:math/a","n":2,"text":"Yes."}`, 201)
		if list, ok := s.do("", "GET /talk?about="+article, "", 200).Number.([]any); !ok || len(list) != 1 {
			t.Errorf("the comments are %+v", list)
		}
		if got := titles(s.do("", "GET /threads", "", 200)); got != "" {
			t.Errorf("the questions are %q", got)
		}
		if a := s.do("", "GET /threads?talks=true", "", 200); titles(a) != "Is it true?" || a.Items[0].Kind != "talk" {
			t.Errorf("the talks are %+v", a.Items)
		}

		s.do(lan, "PATCH /talk", `{"about":"`+article+`","closed":true}`, 403)
		if a := s.do(kim, "PATCH /talk", `{"about":"`+article+`","closed":true}`, 200); !a.Closed {
			t.Errorf("the room is %+v", a)
		}
		s.do(lan, "POST /talk", `{"about":"`+article+`","text":"More."}`, 403)
		if a := s.do(kim, "PATCH /talk", `{"about":"`+article+`","closed":false}`, 200); a.Closed {
			t.Errorf("the room is %+v", a)
		}
		s.do(lan, "POST /talk", `{"about":"`+article+`","text":"More."}`, 201)
	})
}

func TestErrors(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		const fault = `{"about":"exercise:math/exr:rank","quote":"rank of $A$","lang":"en","text":"There is no $A$."}`
		s.do("", "POST /errors", fault, 401)
		if a := s.do(kim, "POST /errors", `{"about":"exercise:math/exr:rank","text":""}`, 422); a.Field != "text" {
			t.Errorf("the field is %q", a.Field)
		}
		if a := s.do(kim, "POST /errors", `{"about":"user:1","text":"Wrong."}`, 422); a.Field != "about" {
			t.Errorf("the field is %q", a.Field)
		}
		r := s.do(kim, "POST /errors", fault, 201)
		if e := r.Error; r.Kind != "erratum" || e.State != "open" || e.Edition != "1" || e.Quote != "rank of $A$" || r.Card.URL != "/math/exr:rank" {
			t.Errorf("the report is %+v", r)
		}
		for query, want := range map[string]int{"": 0, "?errors=true": 1, "?errors=true&open=true&about=exercise:math/exr:rank": 1, "?errors=true&by=lan": 0} {
			if got := len(s.do("", "GET /threads"+query, "", 200).Items); got != want {
				t.Errorf("%q has %d threads, want %d", query, got, want)
			}
		}
		s.do(lan, "POST /threads/"+r.ID+"/comments", `{"text":"Yes."}`, 201)

		// Nobody here is an editor, and nothing changed in the book.
		s.do(kim, "PATCH /errors/"+r.ID, `{"state":"fixed"}`, 403)
		s.do(lan, "PUT /errors/"+r.ID+"/right", `{"right":true}`, 403)
		if a := s.do(kim, "PUT /errors/"+r.ID+"/right", `{"right":true}`, 200); a.Error.State != "open" {
			t.Errorf("the report is %+v", a.Error)
		}
		q := s.do(kim, "POST /threads", `{"title":"Why?"}`, 201)
		s.do(kim, "PATCH /errors/"+q.ID, `{"state":"fixed"}`, 404)
	})
}

func TestProofs(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		me := s.do(kim, "GET /account", "", 200).ID
		s.do("", "POST /proofs", `{"attempt":"`+me+`"}`, 401)
		s.do(lan, "POST /proofs", `{"attempt":"`+me+`"}`, 404)
		p := s.do(kim, "POST /proofs", `{"attempt":"`+me+`","tried":"Is the *row* right?","lang":"en"}`, 201)
		if p.Kind != "proof" || p.About != "exercise:math/exr:rank" || p.Tried != "Is the *row* right?" || p.Proof.Stage != "waiting" || p.Proof.Version != 1 || !p.Proof.Hint || strings.Join(p.Proof.Steps, "|") != "<p>Take a row.</p>\n|<p>It is <em>zero</em>.</p>\n" {
			t.Errorf("the proof is %+v", p)
		}
		s.do(kim, "POST /proofs", `{"attempt":"`+me+`"}`, 409)

		if l := s.do("", "GET /threads", "", 200); len(l.Items) != 0 {
			t.Errorf("the questions have %d proofs", len(l.Items))
		}
		if l := s.do("", "GET /threads?proofs=true&open=true", "", 200); len(l.Items) != 1 || l.Items[0].ID != p.ID {
			t.Errorf("the proofs that wait are %+v", l.Items)
		}

		route := "PUT /threads/" + p.ID + "/check"
		s.do(kim, route, `{"verdict":"correct","proof":1}`, 403)
		if a := s.do(lan, route, `{"verdict":"right","proof":1}`, 422); a.Field != "verdict" {
			t.Errorf("the field is %q", a.Field)
		}
		s.do(lan, route, `{"verdict":"correct","proof":2}`, 409)
		c := s.do(lan, route, `{"verdict":"wrong","proof":1,"remarks":[{"step":2,"text":"Why?"}]}`, 200)
		if c.Check.Verdict != "wrong" || c.Check.Version != 1 || c.Check.Confirmed || len(c.Check.Remarks) != 1 || c.Check.Remarks[0].Step != 2 || c.Check.Remarks[0].HTML != "<p>Why?</p>\n" {
			t.Errorf("the check is %+v", c)
		}
		s.do(lan, "PATCH /comments/"+c.ID, `{"text":"New","version":1}`, 422)

		s.do(kim, "PUT /threads/"+p.ID+"/answer", `{"answer":"`+c.ID+`"}`, 200)
		if c := s.do("", "GET /comments/"+c.ID, "", 200); !c.Check.Confirmed {
			t.Error("the author agrees, and the check is not confirmed")
		}
		if l := s.do("", "GET /threads?proofs=true&open=true", "", 200); len(l.Items) != 0 {
			t.Errorf("a checked proof still waits: %+v", l.Items)
		}
		p = s.do(kim, "PATCH /threads/"+p.ID, `{"text":"Take *two* rows.","version":1}`, 200)
		if p.Proof.Stage != "waiting" || p.Proof.Version != 2 || len(p.Proof.Steps) != 1 {
			t.Errorf("the new proof is %+v", p)
		}
	})
}
