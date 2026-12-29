package main

import (
	"context"
	"crypto/rand"
	"html/template"
	"log"
	"net/http"
	"slices"
	"sync"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/id"
)

// people is the place for the accounts of your own program. It answers what learn3 asks: who sends this request, and who are these people.
type people struct {
	all []access.Person

	mu       sync.Mutex
	sessions map[string]id.ID
}

func newPeople(all ...access.Person) *people {
	return &people{all: all, sessions: map[string]id.ID{}}
}

// viewer returns the person who sent a request. Without a session, it is a visitor.
func (p *people) viewer(r *http.Request) (access.Viewer, error) {
	c, err := r.Cookie("session")
	if err != nil {
		return access.Viewer{}, nil //nolint:nilerr // no cookie is a visitor
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return access.Viewer{User: p.sessions[c.Value]}, nil
}

// People implements access.People.
func (p *people) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	found := map[id.ID]access.Person{}
	for _, x := range p.all {
		if slices.Contains(ids, x.ID) {
			found[x.ID] = x
		}
	}
	return found, nil
}

// Handles implements access.People.
func (p *people) Handles(_ context.Context, handles []string) (map[string]id.ID, error) {
	found := map[string]id.ID{}
	for _, x := range p.all {
		if slices.Contains(handles, x.Handle) {
			found[x.Handle] = x.ID
		}
	}
	return found, nil
}

// Hidden implements access.People. Nobody can block a person here.
func (p *people) Hidden(context.Context, id.ID) ([]id.ID, error) { return nil, nil }

// Blocks implements access.People.
func (p *people) Blocks(context.Context, id.ID, id.ID) (bool, error) { return false, nil }

func (p *people) name(person id.ID) string {
	for _, x := range p.all {
		if x.ID == person {
			return x.Name
		}
	}
	return ""
}

func (p *people) page(w http.ResponseWriter, r *http.Request, handle string) {
	for _, x := range p.all {
		if x.Handle == handle {
			show(w, personPage, x)
			return
		}
	}
	http.NotFound(w, r)
}

func (p *people) signInPage(w http.ResponseWriter, _ *http.Request) { show(w, signInPage, p.all) }

func (p *people) signIn(w http.ResponseWriter, r *http.Request) {
	found, err := p.Handles(r.Context(), []string{r.FormValue("handle")})
	person, ok := found[r.FormValue("handle")]
	if err != nil || !ok {
		http.Error(w, "There is no such person.", http.StatusUnprocessableEntity)
		return
	}
	session := rand.Text()
	p.mu.Lock()
	p.sessions[session] = person
	p.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "session", Value: session, Path: "/", Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (p *people) signOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("session"); err == nil {
		p.mu.Lock()
		delete(p.sessions, c.Value)
		p.mu.Unlock()
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func show(w http.ResponseWriter, page *template.Template, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := page.Execute(w, data); err != nil {
		log.Print(err)
	}
}

var frontPage = template.Must(template.New("front").Parse(`<!doctype html>
<html lang="en">
<title>My site</title>
<h1>My site</h1>
{{if .Name}}<p>Hello {{.Name}}. <a href="/notes/new">Write a note</a>, or read <a href="/notes">all your notes</a>.</p>
<ul>{{range .Notes}}<li><a href="/notes/{{.ID}}">{{.Title}}</a></li>{{end}}</ul>
<form method="post" action="/signout"><button>Sign out</button></form>
{{else}}<p><a href="/signin">Sign in</a></p>{{end}}
</html>
`))

var signInPage = template.Must(template.New("signin").Parse(`<!doctype html>
<html lang="en">
<title>Sign in</title>
<h1>Who are you?</h1>
<form method="post" action="/signin">{{range .}}<button name="handle" value="{{.Handle}}">{{.Name}}</button> {{end}}</form>
</html>
`))

var personPage = template.Must(template.New("person").Parse(`<!doctype html>
<html lang="en">
<title>{{.Name}}</title>
<h1>{{.Name}}</h1>
<p><a href="/">Back</a></p>
</html>
`))
