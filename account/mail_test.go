package account

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/mail/mailtest"
)

// withMail gives each database its own box.
func withMail(t *testing.T, fn func(w *world, box *mailtest.Box)) {
	each(t, Options{URL: address, Site: "Learn"}, func(w *world) {
		box := new(mailtest.Box)
		w.opt.Mail = box
		fn(w, box)
	})
}

func (w *world) code(box *mailtest.Box, to string) string {
	w.t.Helper()
	code, ok := strings.CutPrefix(box.Link(w.t, to), address+LinkPath)
	if !ok || len(code) < 20 {
		w.t.Fatalf("the code is %q", code)
	}
	return code
}

func (w *world) setMail(box *mailtest.Box, person id.ID, to string) {
	w.t.Helper()
	w.ok(w.SetAddress(w.t.Context(), person, to, secret, "en", home))
	w.ok(w.Confirm(w.t.Context(), w.code(box, to), "en"))
	box.Take()
}

func TestLinkByMail(t *testing.T) {
	withMail(t, func(w *world, box *mailtest.Box) {
		ctx := w.t.Context()
		kim := w.add("kim")
		w.kind(errs.Invalid, w.SetAddress(ctx, kim, "kim", secret, "en", home))
		w.kind(errs.Invalid, w.SetAddress(ctx, kim, "kim@example.org", "wrong", "en", home))
		w.ok(w.SetAddress(ctx, kim, " Kim@Example.org", secret, "vi-VN,vi;q=0.9", home))
		if got, err := w.Address(ctx, kim); got != "" || err != nil {
			w.t.Fatalf("the account has %q before the person confirmed it, %v", got, err)
		}
		// Nobody can sign in with an address that is not confirmed.
		letters := box.Take()
		if len(letters) != 1 || letters[0].To != "kim@example.org" || !strings.HasPrefix(letters[0].Subject, "Xác nhận") || strings.Contains(letters[0].Subject, "\n") {
			w.t.Fatalf("the letters are %+v", letters)
		}
		w.ok(w.AskLink(ctx, "kim@example.org", "en"))
		if l := box.Take(); len(l) != 0 {
			w.t.Fatalf("the site sent %+v", l)
		}
		_, code, _ := strings.Cut(letters[0].Text, address+LinkPath)
		code, _, _ = strings.Cut(code, "\n")
		l, err := w.Link(ctx, code)
		w.ok(err)
		if l != (Link{"kim", "kim@example.org"}) {
			w.t.Fatalf("the link is %+v", l)
		}
		_, err = w.SignInLink(ctx, code, "", home) // this link is not for the sign-in
		w.kind(errs.Conflict, err)
		w.ok(w.Confirm(ctx, code, "en"))
		w.kind(errs.Conflict, w.Confirm(ctx, code, "en"))
		w.kind(errs.Invalid, w.SetAddress(ctx, kim, "KIM@example.org", secret, "en", home))

		w.ok(w.AskLink(ctx, "KIM@example.org", "en"))
		code = w.code(box, "kim@example.org")
		for range 3 { // a mail server looks at the page of the link
			l, err = w.Link(ctx, code)
			w.ok(err)
		}
		if l != (Link{Handle: "kim"}) {
			w.t.Fatalf("the link is %+v", l)
		}
		w.kind(errs.Conflict, w.Confirm(ctx, code, "en"))
		token, err := w.SignInLink(ctx, code, "", home)
		w.ok(err)
		if v, err := w.Open(ctx, token); err != nil || v.User != kim {
			w.t.Fatal(v, err)
		}
		_, err = w.SignInLink(ctx, code, "", home)
		w.kind(errs.Conflict, err)
		_, err = w.Link(ctx, code)
		w.kind(errs.Conflict, err)

		// The database has no code and no address in the table of the links.
		w.ok(w.AskLink(ctx, "kim@example.org", "en"))
		code = w.code(box, "kim@example.org")
		w.ok(w.d.Read(ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT COUNT(*) FROM account_link WHERE hash = ? OR mailbox = ?", []byte(code), []byte("kim@example.org"))
			if n != 0 {
				w.t.Error("a copy of the database has a code or an address")
			}
			return err
		}))
		w.now = w.now.Add(linkTime)
		_, err = w.SignInLink(ctx, code, "", home)
		w.kind(errs.Conflict, err)
	})
}

// Nobody can learn from the site which address has an account.
func TestUnknownAddress(t *testing.T) {
	withMail(t, func(w *world, box *mailtest.Box) {
		ctx := w.t.Context()
		w.setMail(box, w.add("kim"), "kim@example.org")
		w.now = w.now.Add(2 * linkMemory)
		for _, to := range []string{"kim@example.org", "nobody@example.org"} {
			for range maxLetters {
				w.ok(w.AskLink(ctx, to, "en"))
			}
			w.kind(errs.TooMany, w.AskLink(ctx, to, "en"))
			for _, l := range box.Take() {
				if l.To != "kim@example.org" {
					w.t.Fatalf("a letter went to %s", l.To)
				}
			}
			w.now = w.now.Add(linkMemory)
			w.ok(w.AskLink(ctx, to, "en"))
			box.Take()
		}
	})
}

func TestForgottenPassword(t *testing.T) {
	withMail(t, func(w *world, box *mailtest.Box) {
		ctx := w.t.Context()
		kim := w.add("kim")
		w.setMail(box, kim, "kim@example.org")
		thief := w.signIn("kim")
		_, phone := w.newKey(kim, "Phone")
		_, api, err := w.NewToken(ctx, kim, "backup", []string{"people:read"}, 30)
		w.ok(err)

		w.ok(w.AskLink(ctx, "kim@example.org", "en"))
		code := w.code(box, "kim@example.org")
		_, err = w.SignInLink(ctx, code, "short", home)
		w.kind(errs.Invalid, err) // and the link still works
		token, err := w.SignInLink(ctx, code, "another long secret", home)
		w.ok(err)
		_, err = w.Open(ctx, token)
		w.ok(err)
		_, err = w.Open(ctx, thief)
		w.kind(errs.SignIn, err)
		_, err = w.OpenToken(ctx, api)
		w.kind(errs.SignIn, err)
		_, err = w.SignInKey(ctx, phone.SignIn(w.askKey()), home)
		w.kind(errs.SignIn, err)
		_, err = w.SignIn(ctx, "kim", secret, home)
		w.kind(errs.SignIn, err)
		_, err = w.SignIn(ctx, "kim", "another long secret", home)
		w.ok(err)
		if got, err := w.Address(ctx, kim); got != "kim@example.org" || err != nil {
			w.t.Errorf("the address is %q, %v", got, err)
		}
	})
}

func TestChangeAddress(t *testing.T) {
	withMail(t, func(w *world, box *mailtest.Box) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		w.setMail(box, kim, "kim@example.org")

		// Lan does not learn that the address has an account, but only the owner of the mailbox does.
		w.ok(w.SetAddress(ctx, lan, "kim@example.org", secret, "en", home))
		w.kind(errs.Conflict, w.Confirm(ctx, w.code(box, "kim@example.org"), "en"))

		// The old address gets a letter, and a link that went there does not work any more.
		w.ok(w.AskLink(ctx, "kim@example.org", "en"))
		old := w.code(box, "kim@example.org")
		w.ok(w.SetAddress(ctx, kim, "kim@example.com", secret, "en", home))
		w.ok(w.Confirm(ctx, w.code(box, "kim@example.com"), "en"))
		if l := box.Take(); len(l) != 1 || l[0].To != "kim@example.org" || !strings.Contains(l[0].Subject, "has changed") {
			w.t.Fatalf("the letters are %+v", l)
		}
		_, err := w.SignInLink(ctx, old, "", home)
		w.kind(errs.Conflict, err)

		w.kind(errs.Invalid, w.RemoveAddress(ctx, kim, "wrong", "en", home))
		w.ok(w.RemoveAddress(ctx, kim, secret, "en", home))
		if l := box.Take(); len(l) != 1 || l[0].To != "kim@example.com" {
			w.t.Fatalf("the letters are %+v", l)
		}
		w.ok(w.RemoveAddress(ctx, kim, secret, "en", home))
		w.ok(w.AskLink(ctx, "kim@example.com", "en"))
		if l := box.Take(); len(l) != 0 {
			w.t.Fatalf("the letters are %+v", l)
		}

		// One person cannot make the site write to many others.
		w.now = w.now.Add(2 * linkMemory)
		for i := range maxAsks {
			w.ok(w.SetAddress(ctx, lan, "a"+string(rune('a'+i))+"@example.org", secret, "en", home))
		}
		w.kind(errs.TooMany, w.SetAddress(ctx, lan, "b@example.org", secret, "en", home))
	})
}

func TestMailAndTheHost(t *testing.T) {
	withMail(t, func(w *world, box *mailtest.Box) {
		ctx := w.t.Context()
		kim, lan := w.add("kim"), w.add("lan")
		w.setMail(box, kim, "kim@example.org")
		w.setMail(box, lan, "lan@example.org")

		// A person who left comes back with a link.
		_, err := w.Leave(ctx, kim, secret, home)
		w.ok(err)
		w.ok(w.AskLink(ctx, "kim@example.org", "en"))
		_, err = w.SignInLink(ctx, w.code(box, "kim@example.org"), "", home)
		w.ok(err)
		w.signIn("kim")

		// The new password of the host is for a person who lost the account, so the address may be that of a thief.
		w.ok(w.ResetPassword(ctx, "kim", "another long secret"))
		if got, err := w.Address(ctx, kim); got != "" || err != nil {
			w.t.Errorf("the address is %q, %v", got, err)
		}

		// Nothing stays after the end of an account, and another person can use the address.
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.setMail(box, w.add("minh"), "lan@example.org")
		w.ok(w.d.Read(ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM account_mail WHERE person = ?) + (SELECT COUNT(*) FROM account_link WHERE person = ?)", lan, lan)
			if n != 0 {
				w.t.Errorf("%d rows of Lan stay", n)
			}
			return err
		}))
	})
}

func TestClosedAccountAndMail(t *testing.T) {
	withMail(t, func(w *world, box *mailtest.Box) {
		ctx := w.t.Context()
		lan := w.add("lan")
		w.setMail(box, lan, "lan@example.org")
		w.ok(w.AskLink(ctx, "lan@example.org", "en"))
		code := w.code(box, "lan@example.org")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Shut(tx, lan, "Spam") }))
		_, err := w.SignInLink(ctx, code, "", home)
		w.kind(errs.Denied, err)
	})
}

func TestNoMail(t *testing.T) {
	each(t, Options{URL: address}, func(w *world) {
		kim := w.add("kim")
		if w.HasMail() {
			w.t.Error("a site without a mail server has mail")
		}
		w.kind(errs.Off, w.AskLink(w.t.Context(), "kim@example.org", "en"))
		w.kind(errs.Off, w.SetAddress(w.t.Context(), kim, "kim@example.org", secret, "en", home))
	})
}
