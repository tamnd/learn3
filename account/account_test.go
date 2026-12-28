package account

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// world is a site with a clock that the test moves.
type world struct {
	*Service
	t   *testing.T
	d   *db.DB
	now time.Time
}

const secret = "a long secret of nobody"

var home = Device{Address: "192.0.2.1", Name: "Firefox on Linux"}

func each(t *testing.T, opt Options, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)}
		opt := opt
		opt.Math = formula{}
		opt.Now = func() time.Time { return w.now }
		opt.Erase = func(ctx context.Context, person id.ID) error {
			return d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, person) })
		}
		if opt.Pictures == nil {
			folder, err := blob.NewFolder(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { folder.Close() }) // Windows deletes no folder that is open
			ids, err := id.NewSource(1, opt.Now)
			if err != nil {
				t.Fatal(err)
			}
			if opt.Pictures, err = blob.NewPictures(d, blob.Options{Store: folder, IDs: ids}); err != nil {
				t.Fatal(err)
			}
		}
		s, err := New(d, opt)
		if err != nil {
			t.Fatal(err)
		}
		s.cost = 64 // the real cost has its own test
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "account", FS: files}, db.Set{Feature: "blob", FS: (*blob.Pictures)(nil).Migrations()})
}

type formula struct{}

func (formula) MathML(tex string, _ bool) (string, error) { return "<math>" + tex + "</math>", nil }

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(want errs.Kind, err error) {
	w.t.Helper()
	if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != want {
		w.t.Fatalf("the error is %v, want the kind %v", err, want)
	}
}

func (w *world) add(handle string) id.ID {
	w.t.Helper()
	p, err := w.Add(w.t.Context(), handle, "", secret, Member)
	w.ok(err)
	return p.ID
}

func (w *world) signIn(handle string) string {
	w.t.Helper()
	token, err := w.SignIn(w.t.Context(), handle, secret, home)
	w.ok(err)
	return token
}

func (w *world) kinds() (list []string) {
	w.t.Helper()
	w.ok(w.d.Read(w.t.Context(), func(tx *db.Tx) (err error) {
		list, err = tx.All[string]("SELECT kind FROM event ORDER BY seq")
		return err
	}))
	return list
}

func TestSignUpByInvite(t *testing.T) {
	each(t, Options{Invites: 2}, func(w *world) {
		ctx := w.t.Context()
		kim := w.add("kim")
		link, err := w.NewInvite(ctx, kim, 50)
		w.ok(err)
		if link.Uses != 1 {
			w.t.Fatalf("an invite of a member is for %d people", link.Uses)
		}
		r := SignUpReq{Handle: "@Minh_1", Name: "  Minh \u202e Tran ", Password: secret, Lang: "vi", Year: 2000}
		_, _, err = w.SignUp(ctx, r, home)
		w.kind(errs.Invalid, err)
		r.Invite = strings.ToUpper(link.Code)
		p, token, err := w.SignUp(ctx, r, home)
		w.ok(err)
		if p.Handle != "minh_1" || p.Name != "Minh Tran" {
			w.t.Fatalf("the person is %+v", p)
		}
		v, err := w.Open(ctx, token)
		w.ok(err)
		if v.User != p.ID || v.Lang != "vi" || v.Staff || v.Session == 0 {
			w.t.Fatalf("the viewer is %+v", v)
		}
		r.Handle = "other"
		_, _, err = w.SignUp(ctx, r, home)
		w.kind(errs.Invalid, err) // the invite is used
		_, err = w.NewInvite(ctx, kim, 1)
		w.ok(err)
		_, err = w.NewInvite(ctx, kim, 1)
		w.kind(errs.TooMany, err)
		w.now = w.now.Add(31 * 24 * time.Hour)
		link, err = w.NewInvite(ctx, kim, 1)
		w.ok(err)
		w.now = w.now.Add(15 * 24 * time.Hour)
		r.Invite = link.Code
		_, _, err = w.SignUp(ctx, r, home)
		w.kind(errs.Invalid, err) // the invite is too old
	})
}

func TestAFailedSignUpKeepsTheInvite(t *testing.T) {
	each(t, Options{}, func(w *world) {
		kim := w.add("kim")
		link, err := w.NewInvite(w.t.Context(), kim, 1)
		w.ok(err)
		r := SignUpReq{Handle: "kim", Password: secret, Year: 1990, Invite: link.Code}
		_, _, err = w.SignUp(w.t.Context(), r, home)
		w.kind(errs.Conflict, err)
		r.Handle = "lan"
		_, _, err = w.SignUp(w.t.Context(), r, home)
		w.ok(err)
	})
}

func TestSignUpRefuses(t *testing.T) {
	each(t, Options{SignUp: Open}, func(w *world) {
		good := SignUpReq{Handle: "lan", Password: secret, Year: 1990}
		for name, change := range map[string]func(r *SignUpReq){
			"short name":         func(r *SignUpReq) { r.Handle = "la" },
			"letters":            func(r *SignUpReq) { r.Handle = "l\u0430n" },
			"reserved":           func(r *SignUpReq) { r.Handle = "Admin" },
			"reserved subject":   func(r *SignUpReq) { r.Handle = "math" },
			"short password":     func(r *SignUpReq) { r.Password = "2short" },
			"known password":     func(r *SignUpReq) { r.Password = "Basketball" },
			"one letter":         func(r *SignUpReq) { r.Password = "zzzzzzzzzzzzzzzz" },
			"name as password":   func(r *SignUpReq) { r.Handle, r.Password = "lan_nguyen", "Lan_Nguyen" },
			"no year":            func(r *SignUpReq) { r.Year = 0 },
			"year to come":       func(r *SignUpReq) { r.Year = 2030 },
			"long name":          func(r *SignUpReq) { r.Name = strings.Repeat("x", 61) },
			"very long password": func(r *SignUpReq) { r.Password = strings.Repeat("ab", 101) },
		} {
			r := good
			change(&r)
			_, _, err := w.SignUp(w.t.Context(), r, home)
			if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != errs.Invalid || e.Field == "" {
				w.t.Errorf("%s: the error is %v", name, err)
			}
		}
		young := good
		young.Year = 2011
		_, _, err := w.SignUp(w.t.Context(), young, home)
		w.kind(errs.Denied, err)
		young.Year = 2010
		_, _, err = w.SignUp(w.t.Context(), young, home)
		w.ok(err)
	})
}

func TestTheListOfPasswordsIsInOrder(t *testing.T) {
	if l := commonList(); len(l) < 2000 || !slices.IsSorted(l) {
		t.Fatalf("%d passwords, or they are not in order", len(l))
	}
}

func TestThePasswordIsStoredWell(t *testing.T) {
	s, err := New(nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.hash(t.Context(), secret)
	if err != nil || !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatal(h, err)
	}
	if h2, _ := s.hash(t.Context(), secret); h2 == h {
		t.Fatal("two hashes have the same salt")
	}
	for password, want := range map[string]bool{secret: true, secret + " ": false, "": false} {
		if ok, err := s.matches(t.Context(), h, password); err != nil || ok != want {
			t.Fatalf("%q: %v %v", password, ok, err)
		}
	}
	if ok, err := s.matches(t.Context(), noPassword, secret); err != nil || ok {
		t.Fatal(ok, err)
	}
}

func TestSignInLimits(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		w.add("kim")
		far := Device{Address: "198.51.100.7"}
		for range 5 {
			_, err := w.SignIn(ctx, "kim", "wrong", far)
			w.kind(errs.SignIn, err)
		}
		_, err := w.SignIn(ctx, "kim", secret, far)
		w.kind(errs.TooMany, err)
		w.signIn("@Kim ") // the owner, from another address
		w.now = w.now.Add(guardFirst)
		_, err = w.SignIn(ctx, "kim", "wrong", far)
		w.kind(errs.SignIn, err)
		w.now = w.now.Add(guardFirst)
		_, err = w.SignIn(ctx, "kim", secret, far)
		w.kind(errs.TooMany, err) // the wait is twice as long now
		w.now = w.now.Add(guardFirst)
		_, err = w.SignIn(ctx, "kim", secret, far)
		w.ok(err)

		_, a := w.SignIn(ctx, "nobody_here", secret, home)
		_, b := w.SignIn(ctx, "kim", "wrong", home)
		if a.Error() != b.Error() {
			w.t.Fatalf("the answers %q and %q say who has an account", a, b)
		}
	})
}

func TestSessions(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim := w.add("kim")
		first, second := w.signIn("kim"), w.signIn("kim")
		me, err := w.Open(ctx, first)
		w.ok(err)
		list, err := w.Sessions(ctx, kim, me.Session)
		w.ok(err)
		if len(list) != 2 || list[1].Here != true || list[0].Here || list[0].Device != home.Name {
			w.t.Fatalf("the sessions are %+v", list)
		}
		w.kind(errs.Invalid, w.SetPassword(ctx, kim, me.Session, "wrong", "another long secret", home))
		w.ok(w.SetPassword(ctx, kim, me.Session, secret, "another long secret", home))
		_, err = w.Open(ctx, second)
		w.kind(errs.SignIn, err)
		_, err = w.SignIn(ctx, "kim", secret, home)
		w.kind(errs.SignIn, err)

		w.now = w.now.Add(59 * 24 * time.Hour)
		_, err = w.Open(ctx, first)
		w.ok(err)
		w.now = w.now.Add(59 * 24 * time.Hour) // the use before made it longer
		_, err = w.Open(ctx, first)
		w.ok(err)
		w.now = w.now.Add(61 * 24 * time.Hour)
		_, err = w.Open(ctx, first)
		w.kind(errs.SignIn, err)

		w.ok(w.ResetPassword(ctx, "kim", secret))
		token := w.signIn("kim")
		w.ok(w.SignOut(ctx, token))
		_, err = w.Open(ctx, token)
		w.kind(errs.SignIn, err)
		for range maxSessions + 3 {
			w.ok(w.d.Write(ctx, func(tx *db.Tx) error {
				w.now = w.now.Add(time.Second)
				token, err = w.newSession(tx, kim, home)
				return err
			}))
		}
		list, err = w.Sessions(ctx, kim, 0)
		w.ok(err)
		if len(list) != maxSessions {
			w.t.Fatalf("there are %d sessions", len(list))
		}
		_, err = w.Open(ctx, token)
		w.ok(err)
	})
}

func TestFollow(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		now, err := w.Follow(ctx, kim, lan)
		w.ok(err)
		if !now {
			w.t.Fatal("the follow waits")
		}
		_, err = w.Follow(ctx, kim, lan) // twice is the same as once
		w.ok(err)
		v, err := w.Open(ctx, w.signIn("kim"))
		w.ok(err)
		if !v.CanRead(lan, access.In(lan)) || v.CanRead(lan, access.Audience{}) {
			w.t.Fatal("a follower reads the texts for followers, and nothing private")
		}

		yes := true
		w.ok(w.Edit(ctx, kim, Edit{Approves: &yes}))
		now, err = w.Follow(ctx, lan, kim)
		w.ok(err)
		v, err = w.Open(ctx, w.signIn("lan"))
		w.ok(err)
		if now || v.Member(kim) {
			w.t.Fatal("the follow must wait for kim")
		}
		people, _, err := w.List(ctx, kim, Waiting, 0)
		w.ok(err)
		if len(people) != 1 || people[0].ID != lan {
			w.t.Fatalf("waiting are %+v", people)
		}
		w.kind(errs.NotFound, w.Accept(ctx, lan, kim))
		w.ok(w.Accept(ctx, kim, lan))
		c, err := w.Counts(ctx, kim)
		w.ok(err)
		if c != (Counts{Following: 1, Followers: 1}) {
			w.t.Fatalf("the numbers are %+v", c)
		}
		w.ok(w.RemoveFollower(ctx, kim, lan))
		if list, err := w.Following(ctx, lan); err != nil || len(list) != 0 {
			w.t.Fatal(list, err)
		}
		_, err = w.Follow(ctx, kim, kim)
		w.kind(errs.Invalid, err)
		_, err = w.Follow(ctx, kim, 42)
		w.kind(errs.NotFound, err)
		want := []string{"account.created", "account.created", "account.followed", "account.follow_asked", "account.follow_accepted"}
		if got := w.kinds(); !slices.Equal(got, want) {
			w.t.Fatalf("the events are %v", got)
		}
	})
}

// A letter has the rights of the person who gets it.
func TestViewerOf(t *testing.T) {
	each(t, Options{Spaces: func(_ context.Context, person id.ID) ([]id.ID, error) { return []id.ID{person + 1000}, nil }}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		_, err := w.Follow(ctx, kim, lan)
		w.ok(err)
		w.ok(w.SetRole(ctx, kim, Moderator))
		signed, err := w.Open(ctx, w.signIn("kim"))
		w.ok(err)
		got, err := w.ViewerOf(ctx, kim)
		w.ok(err)
		if got.User != kim || !got.Staff || got.Session != 0 || !slices.Contains(got.Spaces, lan) || !slices.Equal(got.Spaces, signed.Spaces) {
			w.t.Fatalf("the viewer is %+v, and after a sign-in it is %+v", got, signed)
		}
		_, err = w.Leave(ctx, kim, secret, home)
		w.ok(err)
		_, err = w.ViewerOf(ctx, kim)
		w.kind(errs.NotFound, err)
		_, err = w.ViewerOf(ctx, 5)
		w.kind(errs.NotFound, err)
	})
}

func TestBlock(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		for _, p := range [][2]id.ID{{kim, lan}, {lan, kim}} {
			_, err := w.Follow(ctx, p[0], p[1])
			w.ok(err)
		}
		w.ok(w.Mute(ctx, kim, lan))
		if list, err := w.Hidden(ctx, lan); err != nil || len(list) != 0 {
			w.t.Fatal("a muted person can see it", list, err)
		}
		if yes, err := w.Blocks(ctx, kim, lan); err != nil || yes {
			w.t.Fatal("a mute is not a block", err)
		}
		w.ok(w.Block(ctx, kim, lan))
		w.ok(w.Mute(ctx, kim, lan)) // it stays a block
		for a, b := range map[id.ID]id.ID{kim: lan, lan: kim} {
			if yes, err := w.Blocks(ctx, a, b); err != nil || !yes {
				w.t.Fatal(yes, err)
			}
			if list, err := w.Hidden(ctx, a); err != nil || !slices.Equal(list, []id.ID{b}) {
				w.t.Fatal(list, err)
			}
			if list, err := w.Following(ctx, a); err != nil || len(list) != 0 {
				w.t.Fatal(list, err)
			}
			_, err := w.Follow(ctx, a, b)
			if err == nil {
				w.t.Fatal("a follow over a block")
			}
		}
		_, err := w.Profile(ctx, lan, "kim")
		w.kind(errs.NotFound, err)
		p, err := w.Profile(ctx, kim, "lan")
		w.ok(err)
		if !p.Blocked || p.Follows {
			w.t.Fatalf("the profile is %+v", p)
		}
		w.ok(w.Block(ctx, lan, kim))
		if yes, err := w.Blocks(ctx, kim, lan); err != nil || !yes {
			w.t.Fatal("two people who block each other:", yes, err)
		}
		w.ok(w.Unblock(ctx, lan, kim))
		w.ok(w.Unblock(ctx, kim, lan))
		_, err = w.Profile(ctx, lan, "kim")
		w.ok(err)
	})
}

func TestProfileAndNames(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		bio, handle, bad := "I study **groups** and $x^2$. <script>", "kim_math", "xx"
		w.ok(w.Edit(ctx, kim, Edit{Bio: &bio, Handle: &handle}))
		w.kind(errs.Invalid, w.Edit(ctx, kim, Edit{Handle: &bad}))
		p, err := w.Profile(ctx, 0, "Kim") // the old name still works
		w.ok(err)
		if p.Handle != handle || !strings.Contains(p.HTML, "<strong>groups</strong>") || !strings.Contains(p.HTML, "<math") || strings.Contains(p.HTML, "<script") {
			w.t.Fatalf("the profile is %+v", p)
		}
		old := "kim"
		w.kind(errs.Conflict, w.Edit(ctx, lan, Edit{Handle: &old}))
		w.ok(w.Edit(ctx, kim, Edit{Handle: &old})) // the owner takes it back
		cards, err := w.Resolve(ctx, access.Viewer{}, []ref.Ref{{Kind: ref.User, Key: "@kim_math"}, ref.Of(ref.User, lan), {Kind: ref.User, Key: "@nobody"}})
		w.ok(err)
		if len(cards) != 2 || cards[ref.Ref{Kind: ref.User, Key: "@kim_math"}].URL != "/@kim" || cards[ref.Of(ref.User, lan)].Title != "@lan" {
			w.t.Fatalf("the cards are %+v", cards)
		}
		third, fourth := "kim_three", "kim_four"
		w.ok(w.Edit(ctx, kim, Edit{Handle: &third}))
		w.ok(w.Edit(ctx, kim, Edit{Handle: &fourth}))
		w.kind(errs.TooMany, w.Edit(ctx, kim, Edit{Handle: &old}))
		w.now = w.now.Add(366 * 24 * time.Hour)
		w.ok(w.Edit(ctx, lan, Edit{Handle: &third}))
	})
}

func TestLeaveAndComeBack(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		_, err := w.Follow(ctx, lan, kim)
		w.ok(err)
		token := w.signIn("kim")
		_, err = w.Leave(ctx, kim, "wrong", home)
		w.kind(errs.Invalid, err)
		until, err := w.Leave(ctx, kim, secret, home)
		w.ok(err)
		_, err = w.Open(ctx, token)
		w.kind(errs.SignIn, err)
		_, err = w.Profile(ctx, lan, "kim")
		w.kind(errs.NotFound, err)
		w.now = until.Add(-time.Hour)
		w.ok(w.clean(ctx))
		w.signIn("kim")
		_, err = w.Profile(ctx, lan, "kim")
		w.ok(err)

		until, err = w.Leave(ctx, kim, secret, home)
		w.ok(err)
		w.now = until
		_, err = w.SignIn(ctx, "kim", secret, home)
		w.kind(errs.SignIn, err)
		w.ok(w.clean(ctx))
		if people, err := w.People(ctx, []id.ID{kim, lan}); err != nil || len(people) != 1 {
			w.t.Fatal(people, err)
		}
		if list, err := w.Following(ctx, lan); err != nil || len(list) != 0 {
			w.t.Fatal(list, err)
		}
		_, err = w.Add(ctx, "kim", "", secret, Member)
		w.kind(errs.Conflict, err) // nobody takes the place of kim for a year
		w.now = w.now.Add(366 * 24 * time.Hour)
		w.ok(w.clean(ctx))
		w.add("kim")
	})
}

func TestCloseAccount(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim := w.add("kim")
		token := w.signIn("kim")
		w.ok(w.Close(ctx, kim, "you sent spam"))
		_, err := w.Open(ctx, token)
		w.kind(errs.SignIn, err)
		_, err = w.SignIn(ctx, "kim", secret, home)
		w.kind(errs.Denied, err)

		// The person can prove who they are and ask for another look. A moderator still finds the person.
		_, err = w.Closed(ctx, "kim", "wrong wrong wrong", home)
		w.kind(errs.SignIn, err)
		who, err := w.Closed(ctx, "@Kim", secret, home)
		w.ok(err)
		if who != kim {
			t.Errorf("the closed account is of %d, want %d", who, kim)
		}
		if people, err := w.People(ctx, []id.ID{kim}); err != nil || len(people) != 0 {
			t.Errorf("a closed account is still a person: %v, %v", people, err)
		}
		if people, err := w.Anybody(ctx, []id.ID{kim}); err != nil || people[kim].Handle != "kim" {
			t.Errorf("the moderators see %v, %v", people, err)
		}

		w.ok(w.Close(ctx, kim, ""))
		w.signIn("kim")
		_, err = w.Closed(ctx, "kim", secret, home)
		w.kind(errs.Conflict, err)
	})
}

func TestCopyForModerators(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		w.ok(w.Edit(ctx, kim, Edit{Bio: new("Buy my pills")}))
		for _, key := range []string{kim.String(), "@kim"} {
			card, text, err := w.Copy(ctx, ref.Ref{Kind: ref.User, Key: key})
			w.ok(err)
			if card.Ref != ref.Of(ref.User, kim) || card.Author != kim || !strings.HasSuffix(text, "Buy my pills") {
				t.Errorf("the copy for %s is %+v %q", key, card, text)
			}
		}
		_, _, err := w.Copy(ctx, ref.Ref{Kind: ref.User, Key: "@nobody"})
		w.kind(errs.NotFound, err)
		_, _, err = w.Copy(ctx, ref.Of(ref.User, 12345))
		w.kind(errs.NotFound, err)

		if list, err := w.Staff(ctx); err != nil || len(list) != 0 {
			t.Errorf("the staff is %v, %v", list, err)
		}
		w.ok(w.SetRole(ctx, lan, Moderator))
		if list, err := w.Staff(ctx); err != nil || !slices.Equal(list, []id.ID{lan}) {
			t.Errorf("the staff is %v, %v", list, err)
		}
	})
}

func TestExport(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan, minh := w.add("kim"), w.add("lan"), w.add("minh")
		_, err := w.Follow(ctx, kim, lan)
		w.ok(err)
		w.ok(w.Block(ctx, kim, minh))
		w.signIn("kim")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("INSERT INTO account_mail (person, address, made) VALUES (?, 'kim@example.org', ?)", kim, w.now)
			return err
		}))
		var b bytes.Buffer
		a := archive.New(&b)
		w.ok(w.Export(ctx, kim, a.Folder("account")))
		w.ok(a.Close("test"))
		z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		w.ok(err)
		data, err := fs.ReadFile(z, "account/account.json")
		w.ok(err)
		text := string(data)
		if !strings.Contains(text, `"lan"`) || !strings.Contains(text, `"minh"`) || !strings.Contains(text, home.Name) || !strings.Contains(text, "kim@example.org") || strings.Contains(text, "argon") {
			w.t.Fatalf("the file has %s", text)
		}
	})
}

func TestStaff(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim := w.add("kim")
		w.ok(w.SetRole(ctx, kim, Moderator))
		v, err := w.Open(ctx, w.signIn("kim"))
		w.ok(err)
		if !v.Staff || !v.Editor {
			w.t.Fatalf("%+v", v)
		}
		lan := w.add("lan")
		w.ok(w.SetRole(ctx, lan, Editor))
		if v, err = w.Open(ctx, w.signIn("lan")); err != nil || v.Staff || !v.Editor {
			w.t.Fatalf("the editor is %+v, %v", v, err)
		}
		if list, err := w.Staff(ctx); err != nil || !slices.Equal(list, []id.ID{kim}) {
			w.t.Errorf("the staff is %v, %v", list, err)
		}
		if link, err := w.NewInvite(ctx, lan, 100); err != nil || link.Uses != 1 {
			w.t.Errorf("an editor made the invite %+v, %v", link, err)
		}
		link, err := w.NewInvite(ctx, kim, 100)
		w.ok(err)
		if link.Uses != 100 {
			w.t.Fatalf("%+v", link)
		}
		w.ok(w.EndInvite(ctx, kim, link.Code))
		if list, err := w.Invites(ctx, kim); err != nil || len(list) != 0 {
			w.t.Fatal(list, err)
		}
	})
}

func TestTokens(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		w.ok(w.SetRole(ctx, kim, Owner))
		_, err := w.Follow(ctx, kim, lan)
		w.ok(err)
		for _, scopes := range [][]string{nil, {"everything"}, {"notes:read notes:write"}} {
			_, _, err := w.NewToken(ctx, kim, "backup", scopes, 30)
			w.kind(errs.Invalid, err)
		}
		token, text, err := w.NewToken(ctx, kim, "backup", []string{"posts:read", "notes:read", "posts:read"}, 30)
		w.ok(err)
		if !strings.HasPrefix(text, TokenPrefix) || !slices.Equal(token.Scopes, []string{"notes:read", "posts:read"}) {
			w.t.Fatalf("%q %+v", text, token)
		}
		v, err := w.OpenToken(ctx, text)
		w.ok(err)
		if v.User != kim || v.Staff || v.Session != 0 || !v.Member(lan) || !v.Allows("notes:read") || v.Allows("notes:write") {
			w.t.Fatalf("the viewer is %+v", v)
		}
		_, err = w.Open(ctx, text)
		w.kind(errs.SignIn, err) // a token is not a session
		list, err := w.Tokens(ctx, kim)
		w.ok(err)
		if len(list) != 1 || !list[0].Seen.Equal(w.now) {
			w.t.Fatalf("%+v", list)
		}
		w.ok(w.EndToken(ctx, lan, token.ID)) // not hers, so nothing happens
		_, err = w.OpenToken(ctx, text)
		w.ok(err)
		w.now = w.now.AddDate(0, 0, 30)
		_, err = w.OpenToken(ctx, text)
		w.kind(errs.SignIn, err)
		_, text, err = w.NewToken(ctx, kim, "backup", []string{"notes:read"}, 30)
		w.ok(err)
		w.ok(w.ResetPassword(ctx, "kim", secret))
		_, err = w.OpenToken(ctx, text)
		w.kind(errs.SignIn, err)
	})
}

func TestPicture(t *testing.T) {
	each(t, Options{}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		drawing := func(width, height int) io.Reader {
			var b bytes.Buffer
			w.ok(png.Encode(&b, image.NewGray(image.Rect(0, 0, width, height))))
			return &b
		}
		// show returns the id of the picture that others see.
		show := func() id.ID {
			w.t.Helper()
			p, err := w.People(ctx, []id.ID{kim})
			w.ok(err)
			address, ok := strings.CutPrefix(p[kim].Picture, PicturePath)
			if !ok {
				return 0
			}
			x, err := id.Parse(address)
			w.ok(err)
			return x
		}
		open := func(v access.Viewer, x id.ID) error {
			c, err := w.Picture(ctx, v, x)
			if err != nil {
				return err
			}
			defer c.Close()
			img, _, err := image.Decode(c)
			w.ok(err)
			if size := img.Bounds().Size(); size.X != size.Y || size.X > 320 {
				w.t.Errorf("the picture has %v pixels", size)
			}
			return nil
		}

		if show() != 0 {
			w.t.Fatal("a new person has a picture")
		}
		v := access.Viewer{User: kim}
		w.kind(errs.SignIn, w.SetPicture(ctx, access.Viewer{}, drawing(10, 10)))
		err := w.SetPicture(ctx, v, strings.NewReader("no picture"))
		w.kind(errs.Invalid, err)
		if e, ok := errors.AsType[*errs.Error](err); !ok || e.Field != "picture" {
			w.t.Errorf("the error %v does not name the field", err)
		}
		w.ok(w.SetPicture(ctx, v, drawing(900, 400)))
		first := show()
		w.ok(open(access.Viewer{}, first))

		// A bad file changes nothing, and a new picture takes the place of the old one.
		w.kind(errs.Invalid, w.SetPicture(ctx, v, strings.NewReader("no picture")))
		w.ok(open(access.Viewer{}, first))
		w.ok(w.SetPicture(ctx, v, drawing(30, 50)))
		second := show()
		w.ok(open(access.Viewer{}, second))
		w.kind(errs.NotFound, open(access.Viewer{}, first))

		// A picture that waits for a text is not the picture of a person.
		waiting, err := w.opt.Pictures.Add(ctx, v, drawing(10, 10))
		w.ok(err)
		w.kind(errs.NotFound, open(v, waiting.ID))
		w.ok(w.RemovePicture(ctx, lan))

		w.ok(w.Close(ctx, kim, "spam"))
		w.kind(errs.NotFound, open(access.Viewer{User: lan}, second))
		w.ok(open(access.Viewer{User: lan, Staff: true}, second))

		w.ok(w.RemovePicture(ctx, kim))
		w.ok(w.RemovePicture(ctx, kim))
		w.kind(errs.NotFound, open(access.Viewer{User: lan, Staff: true}, second))
		if left, err := w.opt.Pictures.Get(ctx, []id.ID{first, second}); err != nil || len(left) != 0 {
			w.t.Errorf("old pictures are still there: %v, %v", left, err)
		}
	})
}
