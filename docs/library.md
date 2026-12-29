# Use learn3 in your own program

Each feature of learn3 is a Go package, and you can take one without the others. This page puts the notes into a program that has its own people, its own sign-in and its own pages. The complete program is in [examples/notes](../examples/notes), and a test runs it with SQLite and with Postgres. Start it with:

```sh
go run github.com/tamnd/learn3/examples/notes@latest
```

Then open http://127.0.0.1:8080, sign in as Kim or Lan, and write a note.

[versions.md](versions.md) says which names stay the same in later versions.

## The parts of a feature

A feature has up to three packages. Take what you need.

| Package | What it has |
| --- | --- |
| `note` | The service: all actions, the rules and the tables. You can call it from your own code |
| `note/noteapi` | The JSON routes, as `POST /api/v1/notes` |
| `note/noteweb` | The pages for people. They need the package `ui`, which has the frame around each page |

The features do not import each other. When one can use another, it has a function for it in its `Options`, and you decide what to put there. An empty option means that the feature does without it.

## 1. Say who your people are

learn3 asks your program two questions. The first is who sends a request:

```go
func (p *people) viewer(r *http.Request) (access.Viewer, error) {
	c, err := r.Cookie("session")
	if err != nil {
		return access.Viewer{}, nil
	}
	return access.Viewer{User: p.sessions[c.Value]}, nil
}
```

A viewer with no `User` is a visitor. An error means that you cannot tell, and then the person gets an error page. The type of `User` is `id.ID`, which is a number of 63 bits, so the number of a row in your own table is good. Do not give the number 0 to a person.

The second question is what other people may see about a person: a name, a handle and the address of a picture. Your program answers it with the four methods of `access.People`. If nobody can block a person in your program, `Hidden` and `Blocks` return nothing.

```go
func (p *people) People(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error)
func (p *people) Handles(ctx context.Context, handles []string) (map[string]id.ID, error)
func (p *people) Hidden(ctx context.Context, viewer id.ID) ([]id.ID, error)
func (p *people) Blocks(ctx context.Context, a, b id.ID) (bool, error)
```

If you have no accounts yet, use the package `account` of learn3. It has these methods, and the pages to sign in.

## 2. Open a database

```go
import _ "github.com/tamnd/learn3/db/sqlite" // or db/postgres

d, err := db.Open(ctx, "sqlite:notes.db")
```

With SQLite, learn3 has a file of its own. With Postgres it can use the database that your program has already, but give it a schema of its own, because some of its tables have short names, as `event` and `job`:

```sql
CREATE SCHEMA learn3;
```

```go
d, err := db.Open(ctx, "postgres://me@localhost/mydata?search_path=learn3")
```

We test with Postgres 18.

## 3. Join the parts

```go
notes, err := note.New(d, note.Options{People: p, Math: math})
shell, err := ui.New(ui.Options{Name: "My site", People: p.People, Live: learn3.Stream})
pages, err := noteweb.New(notes, shell, noteweb.Options{URL: "https://example.org"})

app, err := learn3.New(
	learn3.Config{DB: d, HTTP: httpx.Options{Authenticate: p.viewer, ErrorPage: shell.ErrorPage}},
	notes, noteapi.New(notes), shell, pages,
)
_, err = app.Migrate(ctx)
```

`Migrate` makes the tables, or changes them after an update. learn3 reads no file, no flag and no environment variable, and it opens no port. All settings come from you.

## 4. Put it into your server

The app is an `http.Handler`. Give your own pages their addresses, and give all others to learn3:

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /{$}", front)
mux.HandleFunc("GET /signin", signInPage)
mux.HandleFunc("POST /signin", signIn)
mux.HandleFunc("POST /signout", signOut)
mux.Handle("/", app.Handler())

go app.Run(ctx)
http.ListenAndServe(":8080", mux)
```

`Run` does the work behind the pages: it empties the bin, brings events to the features that wait for them, and tells an open page that something is new. Run it in one process or in more, because they share the work.

These addresses are for your program to answer:

- `/signin`, where a visitor goes who opens a page for members, and `/signout`, which gets a `POST`. You can give other addresses in `ui.Options`. On a site with HTTPS, give your session cookie the attributes `Secure` and `HttpOnly`, as the example does.
- `/@kim`, the page of a person. The menu and each mention in a text link to it.
- `/`, which the name of the site links to.

The addresses of learn3 begin at the root, as `/notes` and `/assets`. They cannot begin with a prefix as `/learn/notes`. If your program uses them already, give learn3 its own name, as `learn.example.org`.

## 5. Use the service from your own code

The service has the same rules for everybody who calls it. You give it the viewer, and it shows only what this person may see.

```go
list, err := notes.Notes(ctx, viewer, 0)
n, err := notes.Create(ctx, viewer, note.Draft{Title: "Rank", Text: "The rank is at most $n$."})
```

An error of the service has a kind, and `errs.KindOf(err)` returns it, as `errs.NotFound` or `errs.Denied`.

## When a person leaves

`app.Export(ctx, person, w)` writes a zip file with all data of a person in all features. `app.Erase(ctx, person)` deletes this data in one transaction. Call it when you delete the account in your program.

## Change how it looks

`ui.Options.Shell` replaces the frame around each page with a template of yours, so the pages of learn3 can have your own header and menu. The package `ui` has the words of the pages in English and in Vietnamese. If you want to make all pages by yourself, leave out `ui` and `noteweb`, and use the service or the JSON routes.

## Take more features

[full/full.go](../full/full.go) shows how the program `learn3` joins all of them. If you want all features and only your own additions, start from `full.New`, which takes your features in `full.Options.More`. [architecture.md](architecture.md) has the packages and the rules between them.

## Write a feature of your own

[examples/questions](../examples/questions) is a feature with a table, two routes, an event, export and erase, in about 120 lines. A feature is a type with the method `Name`. It gets tables, routes, jobs and events when it has the methods for them, which `go doc github.com/tamnd/learn3` shows.
