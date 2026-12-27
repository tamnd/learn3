package account

import (
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/account/keytest"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

const address = "https://learn.example"

func (w *world) newKey(person id.ID, name string) (Key, *keytest.Device) {
	w.t.Helper()
	options, err := w.AskNewKey(w.t.Context(), person, secret, home)
	w.ok(err)
	phone := keytest.New(w.t, address)
	k, err := w.AddKey(w.t.Context(), person, name, phone.Make(options), home)
	w.ok(err)
	return k, phone
}

func (w *world) askKey() []byte {
	w.t.Helper()
	options, err := w.AskKey(w.t.Context())
	w.ok(err)
	return options
}

func TestPasskey(t *testing.T) {
	each(t, Options{URL: address + "/", Site: "Learn"}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		_, err := w.AskNewKey(ctx, kim, "wrong", home)
		w.kind(errs.Invalid, err)

		k, phone := w.newKey(kim, "")
		if k.Name != home.Name {
			w.t.Fatalf("the name is %q", k.Name)
		}
		w.now = w.now.Add(time.Hour)
		answer := phone.SignIn(w.askKey())
		token, err := w.SignInKey(ctx, answer, home)
		w.ok(err)
		v, err := w.Open(ctx, token)
		w.ok(err)
		if v.User != kim {
			w.t.Fatalf("the viewer is %+v", v)
		}
		_, err = w.SignInKey(ctx, answer, home)
		w.kind(errs.Conflict, err) // an answer works one time

		list, err := w.Keys(ctx, kim)
		w.ok(err)
		if len(list) != 1 || !list[0].Seen.Equal(w.now) || !list[0].Made.Equal(k.Made) {
			w.t.Fatalf("the passkeys are %+v", list)
		}
		w.ok(w.EndKey(ctx, lan, k.ID)) // this is not a passkey of Lan, so nothing changes
		_, err = w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.ok(err)
		w.ok(w.EndKey(ctx, kim, k.ID))
		_, err = w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.kind(errs.SignIn, err)
		_, err = w.Open(ctx, token)
		w.ok(err) // the session stays
	})
}

func TestPasskeyRefuses(t *testing.T) {
	each(t, Options{URL: address}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		_, phone := w.newKey(kim, "Phone")

		ask := func(person id.ID) []byte {
			options, err := w.AskNewKey(ctx, person, secret, home)
			w.ok(err)
			return options
		}
		add := func(want errs.Kind, person id.ID, answer []byte) {
			w.t.Helper()
			_, err := w.AddKey(ctx, person, "Key", answer, home)
			w.kind(want, err)
		}
		signIn := func(want errs.Kind, answer []byte) {
			w.t.Helper()
			_, err := w.SignInKey(ctx, answer, home)
			w.kind(want, err)
		}

		// Another site shows the options of this one.
		evil := phone.Copy()
		evil.Origin = "https://learn.example.org"
		signIn(errs.SignIn, evil.SignIn(w.askKey()))
		add(errs.Invalid, lan, keytest.New(w.t, evil.Origin).Make(ask(lan)))
		// The device did not ask who is there.
		lazy := phone.Copy()
		lazy.Lazy = true
		signIn(errs.SignIn, lazy.SignIn(w.askKey()))
		// Lan sends the challenge of Kim, and a challenge for a new passkey is not one for a sign-in.
		add(errs.Conflict, lan, keytest.New(w.t, address).Make(ask(kim)))
		signIn(errs.Conflict, phone.SignIn(ask(kim)))
		// The same passkey a second time, and for another person.
		add(errs.Conflict, kim, phone.Copy().Make(ask(kim)))
		add(errs.Conflict, lan, phone.Copy().Make(ask(lan)))
		// No passkey at all.
		for _, answer := range []string{"", "{}", "null", `{"id":"a"}`} {
			add(errs.Invalid, kim, []byte(answer))
			signIn(errs.SignIn, []byte(answer))
		}
		// The challenge is too old.
		late, lateKey := w.askKey(), ask(kim)
		w.now = w.now.Add(challengeTime)
		signIn(errs.Conflict, phone.SignIn(late))
		add(errs.Conflict, kim, keytest.New(w.t, address).Make(lateKey))

		// A thief has a copy. The one of the two that is behind does not get in.
		thief := phone.Copy()
		thief.Uses = 0
		phone.Uses = 10
		_, err := w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.ok(err)
		signIn(errs.SignIn, thief.SignIn(w.askKey()))
		_, err = w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.ok(err)

		// Old challenges do not stay.
		w.now = w.now.Add(challengeTime)
		w.askKey()
		w.ok(w.d.Read(ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT count(*) FROM account_challenge")
			if n != 1 {
				w.t.Errorf("there are %d challenges", n)
			}
			return err
		}))
	})
}

func TestPasskeyAndAccount(t *testing.T) {
	each(t, Options{URL: address}, func(w *world) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		_, phone := w.newKey(kim, "Phone")
		w.ok(w.Close(ctx, kim, "spam"))
		_, err := w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.kind(errs.Denied, err)
		w.ok(w.Close(ctx, kim, ""))

		// A sign-in brings the account back, with a passkey too.
		_, err = w.Leave(ctx, kim, secret, home)
		w.ok(err)
		token, err := w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.ok(err)

		// The person changes the password and the passkey stays. After a new password by the host there is only that one way in.
		v, err := w.Open(ctx, token)
		w.ok(err)
		w.ok(w.SetPassword(ctx, kim, v.Session, secret, "another long secret", home))
		_, err = w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.ok(err)
		w.ok(w.ResetPassword(ctx, "kim", secret))
		_, err = w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.kind(errs.SignIn, err)

		_, phone = w.newKey(lan, "Phone")
		for range maxKeys - 1 {
			w.newKey(lan, "Key")
		}
		_, err = w.AskNewKey(ctx, lan, secret, home)
		w.kind(errs.TooMany, err)
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		_, err = w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.kind(errs.SignIn, err)
	})
}

func TestNoPasskeys(t *testing.T) {
	each(t, Options{}, func(w *world) {
		kim := w.add("kim")
		_, err := w.AskKey(w.t.Context())
		w.kind(errs.Off, err)
		_, err = w.AskNewKey(w.t.Context(), kim, secret, home)
		w.kind(errs.Off, err)
		if w.HasKeys() || w.URL() != "" {
			w.t.Fatal("a site without an address has passkeys")
		}
	})
}

func TestCheckURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://learn.example": address, "https://Learn.Example/": address, "http://localhost:4330": "http://localhost:4330", "http://192.0.2.1": "http://192.0.2.1",
		"": "", "learn.example": "", "https://": "", "https://:80": "", "ftp://learn.example": "", "https://learn.example/a": "", "https://kim@learn.example": "", "https://learn.example?a": "", "https://learn.example#a": "", "https://learn.example//": "",
	} {
		got, err := CheckURL(in)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("CheckURL(%q) = %q, %v", in, got, err)
		}
	}
	for in, want := range map[string]bool{address: true, "http://localhost:4330": true, "http://learn.example": false, "https://192.0.2.1": false, "https://[2001:db8::1]:8443": false} {
		if k, err := newKeys(in, "Learn"); err != nil || (k != nil) != want {
			t.Errorf("newKeys(%q) = %v, %v", in, strings.TrimSpace(in), err)
		}
	}
}
