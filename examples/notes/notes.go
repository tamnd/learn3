// Command notes is an example of a program that takes one feature from learn3: it has its own people, its own sign-in and its own front page, and its people get the notes.
//
//	go run ./examples/notes
//
// Then open http://127.0.0.1:8080. The guide docs/library.md explains each step.
//
// The sign-in here asks for a name and for no password. That is good for a test on your own computer and for nothing else.
package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	_ "github.com/tamnd/learn3/db/sqlite" // the database of this example
	"github.com/tamnd/learn3/doc/mathml"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/note/noteapi"
	"github.com/tamnd/learn3/note/noteweb"
	"github.com/tamnd/learn3/ui"
)

// site is your own program.
type site struct {
	people *people
	notes  *note.Service
	app    *learn3.App
}

func open(ctx context.Context, d *db.DB, p *people) (*site, error) {
	math, err := mathml.New(nil)
	if err != nil {
		return nil, err
	}
	notes, err := note.New(d, note.Options{People: p, Math: math})
	if err != nil {
		return nil, err
	}
	// The next two are for the pages. A program that needs only the JSON routes leaves them out.
	shell, err := ui.New(ui.Options{Name: "My site", People: p.People, Live: learn3.Stream, Insecure: !secure})
	if err != nil {
		return nil, err
	}
	pages, err := noteweb.New(notes, shell, noteweb.Options{URL: base})
	if err != nil {
		return nil, err
	}
	app, err := learn3.New(learn3.Config{DB: d, Name: "My site", HTTP: httpx.Options{Authenticate: p.viewer, ErrorPage: shell.ErrorPage}}, notes, noteapi.New(notes), shell, pages)
	if err != nil {
		return nil, err
	}
	_, err = app.Migrate(ctx)
	return &site{people: p, notes: notes, app: app}, err
}

// handler has your own pages, and the pages of learn3 at all other addresses.
func (s *site) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.front)
	mux.HandleFunc("GET /signin", s.people.signInPage)
	mux.HandleFunc("POST /signin", s.people.signIn)
	mux.HandleFunc("POST /signout", s.people.signOut)
	mux.Handle("/", s.app.Handler())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// learn3 links to a person with this address, in the menu and in each mention.
		if handle, ok := strings.CutPrefix(r.URL.Path, "/@"); ok {
			s.people.page(w, r, handle)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// front is a page of your own that uses the service: it shows the last notes of the person.
func (s *site) front(w http.ResponseWriter, r *http.Request) {
	v, err := s.people.viewer(r)
	var list note.List
	if err == nil && v.SignedIn() {
		list, err = s.notes.Notes(r.Context(), v, 0)
	}
	if err != nil {
		log.Print(err)
		http.Error(w, "The server has a problem.", http.StatusInternalServerError)
		return
	}
	show(w, frontPage, map[string]any{"Name": s.people.name(v.User), "Notes": list.Notes[:min(5, len(list.Notes))]})
}

const (
	listen = "127.0.0.1:8080"

	// base is the address that people see. When yours begins with https://, a browser sends the cookies only through a safe connection.
	base = "http://" + listen
)

var secure = strings.HasPrefix(base, "https://")

func main() {
	ctx := context.Background()
	d, err := db.Open(ctx, "sqlite:notes.db")
	if err != nil {
		log.Fatal(err)
	}
	s, err := open(ctx, d, newPeople(access.Person{ID: 1, Handle: "kim", Name: "Kim"}, access.Person{ID: 2, Handle: "lan", Name: "Lan"}))
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(s.app.Run(ctx)) }()
	log.Printf("the site is at %s", base)
	srv := http.Server{Addr: listen, Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
