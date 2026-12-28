package tag

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

func concept(name string) ref.Ref { return ref.Ref{Kind: ref.Concept, Key: "math/" + name} }

func TestFollow(t *testing.T) {
	each(t, func(w *world) {
		me, other := access.Viewer{User: kim, Lang: "vi"}, access.Viewer{User: lan}
		knots := ref.Ref{Kind: ref.Tag, Key: "knots"}
		following := func(v access.Viewer, want ...string) {
			t.Helper()
			list, err := w.Following(w.ctx, v)
			w.ok(err)
			got := make([]string, len(list))
			for i, c := range list {
				got[i] = c.Title
			}
			if !slices.Equal(got, want) {
				t.Fatalf("%d follows %q, want %q", v.User, got, want)
			}
		}
		follows := func(x ref.Ref, want bool) {
			t.Helper()
			got, err := w.Follows(w.ctx, me, x)
			w.ok(err)
			if got != want {
				t.Fatalf("follows %v: %v, want %v", x, got, want)
			}
		}
		followers := func(want []id.ID, names ...ref.Ref) {
			t.Helper()
			got, err := w.Followers(w.ctx, names...)
			w.ok(err)
			if !slices.Equal(got, want) {
				t.Fatalf("the followers of %v are %v, want %v", names, got, want)
			}
		}
		kind := func(want errs.Kind, err error) {
			t.Helper()
			if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != want {
				t.Fatalf("the error is %v, want the kind %v", err, want)
			}
		}
		following(me)
		follows(knots, false)
		w.ok(w.Follow(w.ctx, me, ref.Ref{Kind: ref.Tag, Key: "Knots"}))
		w.ok(w.Follow(w.ctx, me, knots))
		w.ok(w.Follow(w.ctx, other, knots))
		// The row has the name that the concept has now.
		w.ok(w.Follow(w.ctx, me, concept("hạng")))
		w.ok(w.Follow(w.ctx, me, concept("old-rank")))
		w.ok(w.Follow(w.ctx, me, concept("line")))
		following(me, "#knots", "line", "rank vi")
		following(other, "#knots")
		follows(knots, true)
		follows(concept("rank"), true)
		follows(concept("old-rank"), true)
		follows(ref.Ref{Kind: ref.Tag, Key: "rank"}, false)
		followers([]id.ID{kim, lan}, knots)
		followers([]id.ID{kim}, concept("rank"), concept("old-rank"))
		followers([]id.ID{kim, lan}, knots, concept("rank"))
		followers(nil, concept("hạng"))
		followers(nil)

		// A row from the time before the concept got its name of today.
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("UPDATE tag_follow SET name = 'math/old-rank' WHERE name = 'math/rank'")
			return err
		}))
		w.ok(w.Follow(w.ctx, me, concept("rank")))
		following(me, "#knots", "line", "rank vi")
		follows(concept("rank"), true)
		w.ok(w.Unfollow(w.ctx, me, concept("rank")))
		w.ok(w.Unfollow(w.ctx, me, concept("rank")))
		following(me, "#knots", "line")

		kind(errs.NotFound, w.Follow(w.ctx, me, concept("nothing")))
		kind(errs.NotFound, w.Follow(w.ctx, me, ref.Ref{Kind: ref.Tag, Key: "12"}))
		kind(errs.NotFound, w.Follow(w.ctx, me, ref.Of(ref.Post, 1)))
		kind(errs.SignIn, w.Follow(w.ctx, access.Viewer{}, knots))
		kind(errs.SignIn, w.Unfollow(w.ctx, access.Viewer{}, knots))
		_, err := w.Following(w.ctx, access.Viewer{})
		kind(errs.SignIn, err)

		var b bytes.Buffer
		z := archive.New(&b)
		w.ok(w.Export(w.ctx, kim, z.Folder("tag")))
		w.ok(z.Close("Test"))
		r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		w.ok(err)
		f, err := r.Open("tag/following.json")
		w.ok(err)
		text, err := io.ReadAll(f)
		w.ok(err)
		if !strings.Contains(string(text), `"tag:knots"`) || !strings.Contains(string(text), `"concept:math/line"`) {
			t.Fatalf("the file is\n%s", text)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		following(me)
		following(other, "#knots")

		for i := range MaxFollows - 1 {
			w.ok(w.Follow(w.ctx, other, ref.Ref{Kind: ref.Tag, Key: fmt.Sprintf("t%d", i)}))
		}
		kind(errs.Invalid, w.Follow(w.ctx, other, ref.Ref{Kind: ref.Tag, Key: "more"}))
		w.ok(w.Follow(w.ctx, other, knots))
	})
}
