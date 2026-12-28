package access_test

import (
	"errors"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

type row struct {
	ID     id.ID
	Author id.ID
	access.Audience
}

// The filter in SQL and the check in Go must agree for each viewer and each row.
func TestWhereIsCanRead(t *testing.T) {
	set := db.Set{Feature: "x", FS: fstest.MapFS{"0001_x.sql": {Data: []byte("CREATE TABLE x (id {{id}}, author {{int}} NOT NULL, aud {{int}} NOT NULL, aud_id {{int}} NOT NULL) {{strict}}")}}}
	const people, spaces = 10, 5
	var rows []row
	for author := range people + 1 {
		rows = append(rows,
			row{Author: id.ID(author)},
			row{Author: id.ID(author), Audience: access.Everybody},
			row{Author: id.ID(author), Audience: access.In(0)}, // wrong data must not open anything
			row{Author: id.ID(author), Audience: access.Audience{Level: 3}},
			row{Author: id.ID(author), Audience: access.In(id.ID(author))},
		)
		for s := range spaces {
			rows = append(rows, row{Author: id.ID(author), Audience: access.In(id.ID(100 + s))})
		}
	}
	for i := range rows {
		rows[i].ID = id.ID(i + 1)
	}
	viewers := []access.Viewer{{}, {Spaces: []id.ID{0}}, {Staff: true}}
	for p := 1; p <= people; p++ {
		v := access.Viewer{User: id.ID(p), Staff: p == 3}
		for s := range spaces {
			if (p>>s)&1 == 1 {
				v.Spaces = append(v.Spaces, id.ID(100+s))
			}
		}
		if p%4 == 0 {
			v.Spaces = append(v.Spaces, 1, 2) // follows two people
		}
		viewers = append(viewers, v)
	}
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		err := d.Write(t.Context(), func(tx *db.Tx) error {
			for _, r := range rows {
				if _, err := tx.Exec("INSERT INTO x (id, author, aud, aud_id) VALUES (?, ?, ?, ?)", r.ID, r.Author, r.Level, r.Space); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range viewers {
			var want []id.ID
			for _, r := range rows {
				if v.CanRead(r.Author, r.Audience) {
					want = append(want, r.ID)
				}
			}
			for _, name := range []string{"", "x"} {
				where, args := v.Where(name)
				err := d.Read(t.Context(), func(tx *db.Tx) error {
					got, err := tx.All[id.ID]("SELECT id FROM x WHERE "+where+" ORDER BY id", args...)
					if !slices.Equal(got, want) {
						t.Errorf("viewer %+v: got %v, want %v", v, got, want)
					}
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}, set)
}

func TestCanRead(t *testing.T) {
	visitor, ann := access.Viewer{}, access.Viewer{User: 1, Spaces: []id.ID{7}}
	for _, c := range []struct {
		name   string
		v      access.Viewer
		author id.ID
		a      access.Audience
		want   bool
	}{
		{"a visitor and a private thing with no author", visitor, 0, access.Audience{}, false},
		{"a visitor and a public thing", visitor, 2, access.Everybody, true},
		{"a visitor and a space", visitor, 2, access.In(7), false},
		{"the author", ann, 1, access.Audience{}, true},
		{"the author after leaving the space", ann, 1, access.In(8), true},
		{"a member", ann, 2, access.In(7), true},
		{"not a member", ann, 2, access.In(8), false},
		{"staff", access.Viewer{User: 1, Staff: true}, 2, access.Audience{}, false},
	} {
		if got := c.v.CanRead(c.author, c.a); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestViewer(t *testing.T) {
	ctx := t.Context()
	if v := access.From(ctx); v.SignedIn() {
		t.Error("an empty context has a person")
	}
	if v := access.From(access.With(ctx, access.Viewer{User: 5})); v.User != 5 {
		t.Errorf("the viewer is %+v", v)
	}
	if !(access.Viewer{}).Allows("notes:write") {
		t.Error("a session has no scopes")
	}
	token := access.Viewer{Token: true}
	if token.Allows("notes:read") {
		t.Error("a token with no scopes can read")
	}
	token.Scopes = []string{"notes:read"}
	if !token.Allows("notes:read") || token.Allows("notes:write") {
		t.Error("the scopes of a token are wrong")
	}
}

func TestLinks(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		note := ref.Of(ref.Note, 9)
		err := d.Write(t.Context(), func(tx *db.Tx) error {
			made, tok, err := access.NewLink(tx, 1, note, time.Time{})
			if err != nil {
				return err
			}
			_, old, err := access.NewLink(tx, 1, note, time.Now().Add(-time.Second))
			if err != nil {
				return err
			}
			if got, err := access.OpenLink(tx, tok); err != nil || got != note {
				t.Errorf("OpenLink = %v, %v", got, err)
			}
			for _, s := range []string{old, "", "x"} {
				if _, err := access.OpenLink(tx, s); !errors.Is(err, errs.ErrNotFound) {
					t.Errorf("OpenLink(%q) = %v", s, err)
				}
			}
			list, err := access.Links(tx, note)
			if err != nil || len(list) != 2 {
				t.Fatalf("Links = %v, %v", list, err)
			}
			if made.Hash == "" || made.Hash != list[0].Hash && made.Hash != list[1].Hash {
				t.Errorf("the new link %+v is not in %+v", made, list)
			}
			if err := access.DeleteLink(tx, 2, list[0].Hash); !errors.Is(err, errs.ErrNotFound) {
				t.Errorf("another person deletes a link: %v", err)
			}
			if err := access.DeleteLink(tx, 1, list[0].Hash); err != nil {
				t.Error(err)
			}
			if err := access.EraseLinks(tx, 1); err != nil {
				return err
			}
			if list, err := access.Links(tx, note); err != nil || len(list) != 0 {
				t.Errorf("after erase: %v, %v", list, err)
			}
			return access.DeleteLinksOf(tx, note)
		})
		if err != nil {
			t.Fatal(err)
		}
	}, access.Migrations)
}
