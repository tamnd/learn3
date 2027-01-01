package account

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
)

// web is the pages on other sites. The looks come from several goroutines.
type web struct {
	sync.Mutex
	pages map[string]string
	looks []string
}

func (w *web) page(_ context.Context, address string) (string, error) {
	w.Lock()
	defer w.Unlock()
	w.looks = append(w.looks, address)
	if p, ok := w.pages[address]; ok {
		return p, nil
	}
	return "", errors.New("there is no such page")
}

func TestPlaces(t *testing.T) {
	each(t, Options{URL: "https://learn.example"}, func(w *world) {
		ctx := w.t.Context()
		other := &web{pages: map[string]string{}}
		w.opt.Page = other.page
		kim := w.add("kim")
		save := func(links ...string) error { return w.Edit(ctx, kim, Edit{Links: &links}) }
		want := func(list ...Place) {
			w.t.Helper()
			p, err := w.Profile(ctx, 0, "kim")
			w.ok(err)
			if !slices.Equal(p.Links, list) {
				w.t.Fatalf("the links are %+v, want %+v", p.Links, list)
			}
		}
		for _, bad := range []string{"http://github.com/kim", "github", "https://192.0.2.1/", "https://[2001:db8::1]/", "https://kim:word@example.org/", "https://example.org:8080/", "javascript:alert(1)", "https://learn.example/@lan", "https://example.org/" + strings.Repeat("a", 200)} {
			if err := save(bad); errs.KindOf(err) != errs.Invalid {
				w.t.Errorf("%s: %v", bad, err)
			}
		}
		w.kind(errs.Invalid, save("a.example", "b.example", "c.example", "d.example", "e.example"))
		w.ok(save(" github.com/kim ", "", "https://Kim.example#me", "https://kim.example/"))
		const hub, own = "https://github.com/kim", "https://kim.example/"
		want(Place{hub, false}, Place{own, false})

		// A page proves a link when it links back with rel="me". A plain link is no proof, because each person can write one.
		other.pages[hub] = `<p>&lt;a rel="me" href="https://learn.example/@kim"&gt;</p><a href="https://learn.example/@kim">x</a><a rel="me" href="https://learn.example/@lan">y</a>`
		other.pages[own] = `<head><link rel="ME" href="https://learn.example/@Kim/"></head>`
		w.ok(w.Prove(ctx))
		want(Place{hub, false}, Place{own, true})
		other.pages[hub] = `<a class="u" rel="nofollow me" href="https://learn.example/@kim">learn.example/@kim</a>`
		w.ok(w.Prove(ctx))
		if len(other.looks) != 2 {
			w.t.Fatalf("a page gets looks too early: %v", other.looks)
		}
		w.now = w.now.Add(5 * time.Hour)
		w.ok(w.Prove(ctx))
		want(Place{hub, true}, Place{own, true})

		// The order can change, and the proofs stay. One look without a link ends nothing, and three do.
		w.ok(save(own, hub))
		want(Place{own, true}, Place{hub, true})
		delete(other.pages, own)
		for range proofTries {
			want(Place{own, true}, Place{hub, true})
			w.now = w.now.Add(8 * 24 * time.Hour)
			w.ok(w.Prove(ctx))
		}
		want(Place{own, false}, Place{hub, true})

		// With a new user name, the page has another address, and the old links count no more.
		next := "kim_math"
		w.ok(w.Edit(ctx, kim, Edit{Handle: &next}))
		for range proofTries {
			w.ok(w.Prove(ctx))
			w.now = w.now.Add(8 * 24 * time.Hour)
		}
		want(Place{own, false}, Place{hub, false})

		var b bytes.Buffer
		a := archive.New(&b)
		w.ok(w.Export(ctx, kim, a.Folder("account")))
		w.ok(a.Close("test"))
		z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		w.ok(err)
		data, err := fs.ReadFile(z, "account/account.json")
		w.ok(err)
		if !bytes.Contains(data, []byte(hub)) {
			w.t.Errorf("the file has %s", data)
		}
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		w.ok(w.d.Read(ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT count(*) FROM account_place")
			if n != 0 {
				w.t.Errorf("%d links stay after the account is gone", n)
			}
			return err
		}))
	})
}

func TestMastodon(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim := w.add("kim")
		for _, x := range []struct{ text, want string }{
			{"@kim@example.social", "@kim@example.social"},
			{" Kim_1@Example.Social ", "@Kim_1@example.social"},
			{"https://example.social/@kim", "@kim@example.social"},
			{"", ""},
		} {
			w.ok(w.Edit(ctx, kim, Edit{Mastodon: &x.text}))
			if name, err := w.Mastodon(ctx, kim); err != nil || name != x.want {
				w.t.Errorf("%q gives %q, %v", x.text, name, err)
			}
		}
		for _, bad := range []string{"@kim", "kim@localhost", "@kim@example.social\"><b>", "a b@example.social", "@kim@" + strings.Repeat("a", 200) + ".social"} {
			w.kind(errs.Invalid, w.Edit(ctx, kim, Edit{Mastodon: &bad}))
		}
	})
}
