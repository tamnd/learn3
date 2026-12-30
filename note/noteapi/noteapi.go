// Package noteapi has the JSON routes of notes.
package noteapi

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens.
const (
	Read  = "notes:read"
	Write = "notes:write"
)

// maxBody is enough for the longest note, also when each letter has three bytes.
const maxBody = 1 << 20

// API is the feature with the routes.
type API struct{ s *note.Service }

// New returns the routes for a service.
func New(s *note.Service) *API { return &API{s} }

// Name returns "note.api".
func (a *API) Name() string { return "note.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write, member := httpx.Scope(Read), httpx.Scope(Write), httpx.Member()
	m.JSON[listReq, httpx.List[note.Note]]("GET /api/v1/notes", a.list, member, read, httpx.Summary("Your notes without their texts, the one that you saved last first. With bin, the deleted ones. With ref, the ones about a thing, as stmt:math/thm:rank-nullity. With kind, only the notes of this kind, as understood"))
	m.JSON[note.Draft, note.Note]("POST /api/v1/notes", a.create, member, write, httpx.MaxBody(maxBody), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Write a note. With place, it is about a thing or about words in its text"))
	m.JSON[noteReq, note.Note]("GET /api/v1/notes/{id}", a.get, member, read, httpx.Summary("One note"))
	m.JSON[saveReq, note.Note]("PATCH /api/v1/notes/{id}", a.save, member, write, httpx.MaxBody(maxBody), httpx.Summary("Change a note. Send the version that you started from. The answer has the changes of other devices too"))
	m.JSON[noteReq, httpx.None]("DELETE /api/v1/notes/{id}", a.delete, member, write, httpx.Summary("Put a note in the bin, where it stays for 30 days"))
	m.JSON[noteReq, note.Note]("POST /api/v1/notes/{id}/restore", a.restore, member, write, httpx.Summary("Take a note out of the bin"))
	m.JSON[backReq, httpx.List[note.Note]]("GET /api/v1/notes/{id}/links", a.back, member, read, httpx.Summary("The notes that have a link to a note"))
	m.JSON[noteReq, httpx.List[note.Version]]("GET /api/v1/notes/{id}/versions", a.versions, member, read, httpx.Summary("The old versions of a note without their texts, the newest first"))
	m.JSON[versionReq, note.Version]("GET /api/v1/notes/{id}/versions/{n}", a.version, member, read, httpx.Summary("An old version with its text"))
	m.JSON[noteReq, httpx.List[note.Link]]("GET /api/v1/notes/{id}/shares", a.shares, member, read, httpx.Summary("The secret links of a note, without their secrets"))
	m.JSON[shareReq, note.Link]("POST /api/v1/notes/{id}/shares", a.share, member, write, httpx.Status(http.StatusCreated), httpx.Summary("Make a secret link. Everybody who has it can read the note on the page /n/ with the secret. Only this answer has the secret"))
	m.JSON[unshareReq, httpx.None]("DELETE /api/v1/notes/{id}/shares/{share}", a.unshare, member, write, httpx.Summary("Delete a secret link. It stops at once"))
	m.JSON[sharedReq, note.Shared]("GET /api/v1/shared/{secret}", a.shared, httpx.Summary("The note of a secret link"))
	m.JSON[namedReq, note.Note]("GET /api/v1/notes/named", a.named, member, read, httpx.Summary("The note that the link [[name]] goes to, with the parameter name"))
	m.Page("GET /api/v1/notes/export", a.export, member, read, httpx.Summary("All your notes as one zip file, with a Markdown file for each note and the old versions as JSON"))
	m.JSON[importReq, note.Imported]("POST /api/v1/notes/import", a.bring, member, write, httpx.MaxBody(note.MaxUpload), httpx.Summary("Make notes from a zip file with Markdown files. A note that is there never changes, and a file that is equal to it is left out"))
	m.JSON[dayReq, note.Note]("PUT /api/v1/notes/days/{day}", a.day, member, write, httpx.Summary("The page of a day, as 2027-03-01. It is made when it is not there"))
}

type listReq struct {
	Before id.ID   `query:"before" json:"-"`
	Bin    bool    `query:"bin" json:"-"`
	Ref    ref.Ref `query:"ref" json:"-"`
	Kind   string  `query:"kind" json:"-"`
}

type noteReq struct {
	ID id.ID `path:"id" json:"-"`
}

type saveReq struct {
	noteReq
	note.Save
}

type backReq struct {
	noteReq
	Before id.ID `query:"before" json:"-"`
}

type versionReq struct {
	noteReq
	N int `path:"n" json:"-"`
}

type shareReq struct {
	noteReq
	Ends time.Time `json:"ends,omitzero"` // without it, the link works until it is deleted
}

type unshareReq struct {
	noteReq
	Share string `path:"share" json:"-"`
}

type sharedReq struct {
	Secret string `path:"secret" json:"-"`
}

type namedReq struct {
	Name string `query:"name" json:"-"`
}

type importReq struct {
	Body io.Reader `body:"application/zip" json:"-"`
}

type dayReq struct {
	Day string `path:"day" json:"-"`
}

func list(l note.List, err error) (httpx.List[note.Note], error) {
	out := httpx.List[note.Note]{Items: l.Notes}
	if l.Next != 0 {
		out.Next = l.Next.String()
	}
	return out, err
}

// one fills the references of a note.
func (a *API) one(ctx context.Context, n note.Note, err error) (note.Note, error) {
	if err != nil {
		return note.Note{}, err
	}
	return n, a.s.Finish(ctx, access.From(ctx), doc.View{}, &n)
}

func (a *API) list(ctx context.Context, r listReq) (httpx.List[note.Note], error) {
	if r.Bin {
		return list(a.s.Bin(ctx, access.From(ctx), r.Before))
	}
	if !r.Ref.IsZero() {
		return list(a.s.About(ctx, access.From(ctx), r.Ref, r.Before))
	}
	if r.Kind != "" {
		return list(a.s.Find(ctx, access.From(ctx), note.Filter{Kinds: []note.Kind{note.Kind(r.Kind)}}, r.Before))
	}
	return list(a.s.Notes(ctx, access.From(ctx), r.Before))
}

func (a *API) create(ctx context.Context, d note.Draft) (note.Note, error) {
	n, err := a.s.Create(ctx, access.From(ctx), d)
	return a.one(ctx, n, err)
}

func (a *API) get(ctx context.Context, r noteReq) (note.Note, error) {
	n, err := a.s.Get(ctx, access.From(ctx), r.ID)
	return a.one(ctx, n, err)
}

func (a *API) save(ctx context.Context, r saveReq) (note.Note, error) {
	n, err := a.s.Save(ctx, access.From(ctx), r.ID, r.Save)
	return a.one(ctx, n, err)
}

func (a *API) delete(ctx context.Context, r noteReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) restore(ctx context.Context, r noteReq) (note.Note, error) {
	n, err := a.s.Restore(ctx, access.From(ctx), r.ID)
	return a.one(ctx, n, err)
}

func (a *API) back(ctx context.Context, r backReq) (httpx.List[note.Note], error) {
	return list(a.s.Back(ctx, access.From(ctx), r.ID, r.Before))
}

func (a *API) versions(ctx context.Context, r noteReq) (httpx.List[note.Version], error) {
	l, err := a.s.Versions(ctx, access.From(ctx), r.ID)
	return httpx.List[note.Version]{Items: l}, err
}

func (a *API) version(ctx context.Context, r versionReq) (note.Version, error) {
	return a.s.Version(ctx, access.From(ctx), r.ID, r.N)
}

func (a *API) shares(ctx context.Context, r noteReq) (httpx.List[note.Link], error) {
	l, err := a.s.Links(ctx, access.From(ctx), r.ID)
	return httpx.List[note.Link]{Items: l}, err
}

func (a *API) share(ctx context.Context, r shareReq) (note.Link, error) {
	return a.s.Share(ctx, access.From(ctx), r.ID, r.Ends)
}

func (a *API) unshare(ctx context.Context, r unshareReq) (httpx.None, error) {
	return httpx.None{}, a.s.Unshare(ctx, access.From(ctx), r.ID, r.Share)
}

func (a *API) shared(ctx context.Context, r sharedReq) (note.Shared, error) {
	return a.s.Read(ctx, access.From(ctx), doc.View{}, r.Secret)
}

func (a *API) named(ctx context.Context, r namedReq) (note.Note, error) {
	n, err := a.s.Named(ctx, access.From(ctx), r.Name)
	return a.one(ctx, n, err)
}

func (a *API) day(ctx context.Context, r dayReq) (note.Note, error) {
	n, err := a.s.Day(ctx, access.From(ctx), r.Day)
	return a.one(ctx, n, err)
}

func (a *API) export(w http.ResponseWriter, r *http.Request) error {
	var b bytes.Buffer // an error must not leave the person with half a file
	if err := a.s.Zip(r.Context(), access.From(r.Context()), &b); err != nil {
		return err
	}
	return httpx.Zip(w, "notes.zip", b.Bytes())
}

func (a *API) bring(ctx context.Context, r importReq) (note.Imported, error) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return note.Imported{}, err
	}
	var u note.Upload
	if err := u.Add("notes.zip", bytes.NewReader(b), int64(len(b))); err != nil {
		return note.Imported{}, err
	}
	return a.s.Import(ctx, access.From(ctx), &u)
}
