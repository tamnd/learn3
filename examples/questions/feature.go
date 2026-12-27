package main

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/doc/mathml"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// questions is the feature. Its methods are the interfaces of the package learn3.
type questions struct {
	db   *db.DB
	ids  *id.Source
	html doc.Renderer
}

type question struct {
	ID     id.ID     `json:"id"`
	Author id.ID     `json:"author"`
	About  ref.Ref   `json:"about"`
	Text   string    `json:"text"`
	HTML   string    `json:"html"`
	At     time.Time `json:"at"`
}

func newQuestions(d *db.DB) (*questions, error) {
	ids, err := id.NewSource(0, nil)
	if err != nil {
		return nil, err
	}
	math, err := mathml.New(nil)
	return &questions{d, ids, doc.Renderer{Math: math}}, err
}

func (q *questions) Name() string { return "question" }

func (q *questions) Migrations() fs.FS { return files }

func (q *questions) Routes(m *httpx.Mux) {
	m.JSON[askReq, question]("POST /api/v1/questions", q.ask, httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Ask a question"))
	m.JSON[listReq, httpx.List[question]]("GET /api/v1/questions", q.list, httpx.Summary("List the questions about one thing"))
}

type askReq struct {
	About ref.Ref `json:"about"`
	Text  string  `json:"text"`
}

func (q *questions) ask(ctx context.Context, r askReq) (question, error) {
	if r.About.IsZero() {
		return question{}, errs.Field("about", "say what the question is about")
	}
	text, problems := doc.Parse(r.Text, doc.Post)
	html, more := q.html.Render(text)
	for _, p := range append(problems, more...) {
		return question{}, errs.Field("text", "line %d: %s", p.Line, p.Message)
	}
	v := question{q.ids.Next(), access.From(ctx).User, r.About, r.Text, html, time.Now().UTC().Truncate(time.Millisecond)}
	err := q.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO question (id, author, aud, aud_id, about, text, html, at) VALUES (?, ?, ?, 0, ?, ?, ?, ?)",
			v.ID, v.Author, access.Public, v.About, v.Text, v.HTML, v.At)
		if err != nil {
			return err
		}
		return event.Append(tx, event.Event{Kind: "question.asked", Actor: v.Author, Object: ref.Of("question", v.ID), About: []ref.Ref{v.About}, Author: v.Author, Audience: access.Everybody}, nil)
	})
	v.HTML = doc.Fill(v.HTML, doc.View{})
	return v, err
}

type listReq struct {
	About ref.Ref `query:"about" json:"-"`
}

func (q *questions) list(ctx context.Context, r listReq) (out httpx.List[question], err error) {
	// The filter of access keeps out each row that the viewer may not read.
	where, args := access.From(ctx).Where("question")
	err = q.db.Read(ctx, func(tx *db.Tx) (err error) {
		out.Items, err = tx.All[question]("SELECT id, author, about, text, html, at FROM question WHERE about = ? AND "+where+" ORDER BY id DESC LIMIT 50", append([]any{r.About}, args...)...)
		return err
	})
	for i := range out.Items {
		out.Items[i].HTML = doc.Fill(out.Items[i].HTML, doc.View{})
	}
	return out, err
}

// Export gives a person everything that they wrote.
func (q *questions) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	return q.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[question]("SELECT id, author, about, text, html, at FROM question WHERE author = ? ORDER BY id", person)
		if err != nil || len(list) == 0 {
			return err
		}
		return f.JSON("questions.json", list)
	})
}

// Erase deletes everything that a person wrote.
func (q *questions) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM question WHERE author = ?", person)
	return err
}
