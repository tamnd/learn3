package post

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

func (w *world) picture(p id.ID, width int) id.ID {
	w.t.Helper()
	var b bytes.Buffer
	w.ok(png.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, 40))))
	out, err := w.pictures.Add(w.ctx, w.as(p), &b)
	w.ok(err)
	return out.ID
}

func alts(p Post) string {
	var out []string
	for _, x := range p.Pictures {
		out = append(out, x.Alt)
	}
	return strings.Join(out, ",")
}

func TestPictures(t *testing.T) {
	each(t, func(w *world) {
		a, b := w.picture(kim, 50), w.picture(kim, 60)
		for _, list := range [][]Attach{
			{{ID: 12345}},
			{{ID: a}, {ID: a}},
			{{ID: a, Alt: strings.Repeat("ă", MaxAlt+1)}},
			{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}},
			{{ID: a}, {ID: w.picture(lan, 50)}},
		} {
			_, err := w.Create(w.ctx, w.as(kim), Draft{Text: "x", Pictures: list})
			w.kind(errs.Invalid, err)
		}

		// A post can be only pictures.
		w.follows[lan] = []id.ID{kim}
		p := w.add(kim, Draft{Audience: Followers, Pictures: []Attach{{b, " a wide\n  field "}, {a, ""}}})
		if len(p.Pictures) != 2 || p.Pictures[0] != (Picture{N: 1, Alt: "a wide field", Width: 60, Height: 40}) || p.Pictures[1].Width != 50 {
			t.Fatalf("the pictures are %+v", p.Pictures)
		}
		_, err := w.Create(w.ctx, w.as(kim), Draft{Text: "again", Pictures: []Attach{{ID: a}}})
		w.kind(errs.Invalid, err)

		// Who can read the post can see its pictures, and nobody else.
		open := func(v id.ID, n int) error {
			c, err := w.Picture(w.ctx, w.as(v), p.ID, n, true)
			if err == nil {
				c.Close()
			}
			return err
		}
		w.ok(open(kim, 2))
		w.ok(open(lan, 1))
		w.kind(errs.NotFound, open(lan, 3))
		w.kind(errs.NotFound, open(minh, 1))
		w.kind(errs.NotFound, open(0, 1))
		q := w.add(kim, Draft{Text: "quote", Quote: p.ID})
		got, err := w.Get(w.ctx, w.as(lan), q.ID)
		w.ok(err)
		if len(got.Quote.Pictures) != 2 {
			t.Fatalf("the quote has the pictures %+v", got.Quote.Pictures)
		}
		if got, err = w.Get(w.ctx, w.as(minh), q.ID); err != nil || got.Quote.Pictures != nil {
			t.Fatalf("Minh sees %+v, %v", got.Quote, err)
		}

		// A new description is not a new version of the text. An edit without descriptions keeps them.
		got, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Alts: []string{"a field", "a hill"}, Version: 1})
		w.ok(err)
		w.same(alts(got), "a field,a hill")
		got, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "Now with a text", Version: got.Version})
		w.ok(err)
		w.same(alts(got), "a field,a hill")
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "x", Alts: []string{"one"}, Version: got.Version})
		w.kind(errs.Invalid, err)

		w.ok(w.Delete(w.ctx, w.as(kim), p.ID))
		w.kind(errs.NotFound, open(kim, 1))
		w.now = w.now.Add(25 * time.Hour)
		if n, err := w.pictures.Clean(w.ctx); err != nil {
			t.Fatal(n, err)
		}
		left, err := w.pictures.Get(w.ctx, []id.ID{a, b})
		w.ok(err)
		if len(left) != 0 {
			t.Fatalf("the pictures of the deleted post are there: %v", left)
		}
	})
}

func TestExportAndErasePictures(t *testing.T) {
	each(t, func(w *world) {
		a := w.picture(kim, 50)
		p := w.add(kim, Draft{Text: "x", Pictures: []Attach{{a, "a field"}}})
		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, kim, z.Folder("post")))
		w.ok(z.Close("Test"))
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		w.ok(err)
		f, err := zr.Open("post/posts.json")
		w.ok(err)
		out, err := io.ReadAll(f)
		w.ok(err)
		if !strings.Contains(string(out), "a field") || !strings.Contains(string(out), a.String()) {
			t.Errorf("the export is %s", out)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT COUNT(*) FROM post_picture")
			if n != 0 {
				t.Errorf("%d pictures of the post %s are left", n, p.ID)
			}
			return err
		}))
	})
}

// Without the feature for pictures a post has only text.
func TestNoPictures(t *testing.T) {
	each(t, func(w *world) {
		w.opt.Pictures = nil
		_, err := w.Create(w.ctx, w.as(kim), Draft{Text: "x", Pictures: []Attach{{ID: 1}}})
		w.kind(errs.Invalid, err)
		w.ok(w.Delete(w.ctx, w.as(kim), w.add(kim, Draft{Text: "x"}).ID))
	})
}
