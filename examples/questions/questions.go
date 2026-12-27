// Command questions is an example of a feature of your own: people ask questions about a theorem or a concept.
//
//	go run ./examples/questions
//	curl -H 'X-User: 0000000000007' --json '{"about":"concept:math/rank","text":"Why is the rank at most $n$?"}' http://127.0.0.1:8080/api/v1/questions
//	curl 'http://127.0.0.1:8080/api/v1/questions?about=concept:math/rank'
//
// The file feature.go has the feature. This file puts it into a server that knows its people already. Here the person comes from the header X-User, which is good for a test on your own computer and for nothing else.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	_ "github.com/tamnd/learn3/db/sqlite" // the database of this example
	"github.com/tamnd/learn3/id"
)

// login is the place for the sign-in of your own program.
func login(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, err := id.Parse(r.Header.Get("X-User")); err == nil {
			r = r.WithContext(access.With(r.Context(), access.Viewer{User: user}))
		}
		next.ServeHTTP(w, r)
	})
}

func open(ctx context.Context, d *db.DB) (*learn3.App, error) {
	q, err := newQuestions(d)
	if err != nil {
		return nil, err
	}
	app, err := learn3.New(learn3.Config{DB: d, Name: "Questions"}, q)
	if err != nil {
		return nil, err
	}
	_, err = app.Migrate(ctx)
	return app, err
}

func main() {
	ctx := context.Background()
	d, err := db.Open(ctx, "sqlite:questions.db")
	if err != nil {
		log.Fatal(err)
	}
	app, err := open(ctx, d)
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(app.Run(ctx)) }()
	log.Print("the questions are at http://127.0.0.1:8080/api/v1/questions")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", login(app.Handler())))
}
