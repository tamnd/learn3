package want

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// people has Kim, Lan and Minh with the ids 1 to 3.
type people struct{ muted []id.ID }

var handles = []string{"", "kim", "lan", "minh"}

func (*people) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, x := range ids {
		out[x] = access.Person{ID: x, Handle: handles[x]}
	}
	return out, nil
}

func (*people) Handles(_ context.Context, names []string) (map[string]id.ID, error) {
	out := map[string]id.ID{}
	for _, h := range names {
		if i := slices.Index(handles, h); i > 0 {
			out[h] = id.ID(i)
		}
	}
	return out, nil
}

func (p *people) Hidden(_ context.Context, me id.ID) ([]id.ID, error) {
	if me == kim.User {
		return p.muted, nil
	}
	return nil, nil
}

func (*people) Blocks(context.Context, id.ID, id.ID) (bool, error) { return false, nil }

// A friend sends a thing. It stays out of the list until the person adds it, and nobody can send it a second time.
func TestOffers(t *testing.T) {
	each(t, func(w *world) {
		minh, strangers, known := access.Viewer{User: 3}, false, &people{}
		w.fails(w.Send(w.ctx, lan, lines, kim.User), errs.NotFound)
		w.opt.People, w.opt.Friends = known, func(context.Context, id.ID, id.ID) (bool, error) { return !strangers, nil }

		// offered compares what Kim sees: the keys of the things, each with the people who sent it.
		offered := func(want string) {
			t.Helper()
			list, err := w.Offers(w.ctx, kim)
			w.ok(err)
			var got []string
			for _, o := range list {
				s := o.Object.Key
				for _, p := range o.From {
					s += " " + p.Handle
				}
				got = append(got, s)
			}
			if s := strings.Join(got, ", "); s != want {
				t.Errorf("the offers are %q, want %q", s, want)
			}
		}
		send := func(from access.Viewer, thing ref.Ref) {
			t.Helper()
			w.now = w.now.Add(time.Minute)
			w.ok(w.SendTo(w.ctx, from, thing, " @Kim"))
		}

		send(lan, lines)
		send(lan, planes)
		send(minh, lines)
		send(lan, lines)
		offered("math/L1 minh lan, math/L2 lan")
		w.has(kim)

		// To take it is to put it on the list, and no is an answer too. The sender sees no difference.
		w.add(kim, Draft{Object: lines})
		offered("math/L2 lan")
		w.ok(w.Refuse(w.ctx, kim, planes))
		offered("")
		send(lan, planes)
		offered("")
		for _, x := range []ref.Ref{lines, planes} {
			if to, err := w.Sent(w.ctx, lan, x); err != nil || !slices.Equal(to, []id.ID{kim.User}) {
				t.Errorf("Lan sent %v to %v, %v", x, to, err)
			}
		}

		// A thing keeps its offer when it gets a new name, and it goes when the person read it.
		send(lan, old)
		w.renamed = true
		offered("math/determinant lan")
		w.ok(w.hear(w.ctx, event.Event{Kind: "progress.read", Author: kim.User, Object: det, At: w.now.Add(-time.Hour)}))
		offered("math/determinant lan")
		w.ok(w.hear(w.ctx, event.Event{Kind: "progress.read", Author: kim.User, Object: det, At: w.now}))
		offered("")

		// A muted person is not seen and hears nothing about it.
		known.muted = []id.ID{minh.User}
		send(minh, two)
		offered("")
		known.muted = nil
		offered("math/L1/01/02 minh")

		strangers = true
		w.fails(w.Send(w.ctx, lan, two, kim.User), errs.Invalid)
		strangers = false
		w.fails(w.Send(w.ctx, lan, two, lan.User), errs.Invalid)
		w.fails(w.Send(w.ctx, lan, post, kim.User), errs.Invalid)
		w.fails(w.SendTo(w.ctx, lan, two, "nobody"), errs.Invalid)
		w.fails(w.Send(w.ctx, access.Viewer{}, two, kim.User), errs.SignIn)
		_, err := w.Offers(w.ctx, access.Viewer{})
		w.fails(err, errs.SignIn)

		// Both people have it in their archive, and it goes with each of them.
		for person, other := range map[id.ID]string{kim.User: `"who": "minh"`, minh.User: `"who": "kim"`} {
			var b bytes.Buffer
			a := archive.New(&b)
			w.ok(w.Export(w.ctx, person, a.Folder("want")))
			w.ok(a.Close("test"))
			z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
			w.ok(err)
			f, err := z.Open("want/want.json")
			w.ok(err)
			text, err := io.ReadAll(f)
			w.ok(err)
			if !strings.Contains(string(text), other) {
				t.Errorf("the archive has no %s: %s", other, text)
			}
		}
		w.ok(w.hear(w.ctx, event.Event{Kind: "account.erased", Author: minh.User}))
		offered("")
	})
}

// One person cannot fill the page of another one.
func TestManyOffers(t *testing.T) {
	each(t, func(w *world) {
		w.opt.People, w.opt.Friends = &people{}, func(context.Context, id.ID, id.ID) (bool, error) { return true, nil }
		w.opt.Cards = func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			out := map[ref.Ref]ref.Card{}
			for _, x := range refs {
				out[x] = ref.Card{Ref: x, URL: "/x"}
			}
			return out, nil
		}
		book := func(n int) ref.Ref { return ref.Ref{Kind: ref.Volume, Key: "math/L" + strings.Repeat("1", n+1)} }
		for n := range maxSent {
			w.ok(w.Send(w.ctx, lan, book(n), kim.User))
		}
		w.fails(w.Send(w.ctx, lan, book(maxSent), kim.User), errs.Conflict)
		w.ok(w.Send(w.ctx, lan, book(maxSent), 3))
		w.now = w.now.Add(sentIn)
		w.ok(w.Send(w.ctx, lan, book(maxSent), kim.User))
	})
}
