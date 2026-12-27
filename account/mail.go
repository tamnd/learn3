package account

import (
	"context"
	"crypto/rand"
	"embed"
	"strings"
	"text/template"
	"time"

	"golang.org/x/text/language"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/mail"
)

//go:embed letters/*.txt
var letterFiles embed.FS

// The first language is for a reader with none of them.
var (
	letterLangs = []language.Tag{language.English, language.Vietnamese}
	letterMatch = language.NewMatcher(letterLangs)
	letters     = map[language.Tag]*template.Template{}
)

func init() {
	for _, l := range letterLangs {
		letters[l] = template.Must(template.ParseFS(letterFiles, "letters/"+l.String()+".txt"))
	}
}

const (
	linkTime   = 15 * time.Minute
	linkMemory = time.Hour // how long an old link counts for the limits
	maxLetters = 3         // links to one address in this time
	maxAsks    = 5         // new addresses of one person in this time
)

// LinkPath is the start of the address of a link in a letter. The code is after it.
const LinkPath = "/mail/"

// Link is what a person can do with the code of a letter.
type Link struct {
	Handle  string `json:"handle"`
	Address string `json:"address,omitzero"` // the mail address that the link confirms. It is empty when the link is for the sign-in
}

// HasMail says whether people can have a mail address here.
func (s *Service) HasMail() bool { return s.opt.Mail != nil && s.opt.URL != "" }

var (
	noMail  = errs.New(errs.Off, "this site sends no mail")
	oldLink = errs.New(errs.Conflict, "this link was used already, or it is too old. Ask for a new one")
)

// letter sends one of the letters. The language is that of the person, or that of the browser when the person did not choose one.
func (s *Service) letter(ctx context.Context, name, to string, u user, code, lang string) error {
	if u.Lang != "" {
		lang = u.Lang
	}
	_, i := language.MatchStrings(letterMatch, lang)
	var b strings.Builder
	err := letters[letterLangs[i]].ExecuteTemplate(&b, name, struct {
		Site, Handle, Link string
		Minutes            int
	}{s.opt.Site, u.Handle, s.opt.URL + LinkPath + code, int(linkTime / time.Minute)})
	if err != nil {
		return err
	}
	subject, text, _ := strings.Cut(b.String(), "\n")
	return s.opt.Mail.Send(ctx, mail.Message{To: to, Subject: subject, Text: text})
}

// newLink stores a link for an address and returns its code. The database has only a hash of the code, so a copy of the database signs nobody in.
func (s *Service) newLink(tx *db.Tx, person id.ID, to, confirm string) (code string, err error) {
	now := s.now()
	if _, err := tx.Exec("DELETE FROM account_link WHERE ends < ?", now.Add(-linkMemory)); err != nil {
		return "", err
	}
	n, err := tx.One[int]("SELECT COUNT(*) FROM account_link WHERE mailbox = ? AND ends > ?", tokenHash(to), now.Add(linkTime-linkMemory))
	if err != nil {
		return "", err
	}
	if n >= maxLetters {
		return "", errs.Later(linkMemory, "the site sent %d letters to this address. Look for them in the folder for spam, or try again in an hour", maxLetters)
	}
	code = strings.ToLower(rand.Text())
	_, err = tx.Exec("INSERT INTO account_link (hash, person, mailbox, address, ends) VALUES (?, ?, ?, ?, ?)", tokenHash(code), person, tokenHash(to), confirm, now.Add(linkTime))
	return code, err
}

// AskLink sends a link for the sign-in to a mail address. It gives the same answer when no account has the address, and it does the same work in the database, so nobody can find out who has an account. The text lang is a language or the header Accept-Language.
func (s *Service) AskLink(ctx context.Context, address, lang string) error {
	if !s.HasMail() {
		return noMail
	}
	to, ok := mail.Clean(address)
	if !ok {
		return errs.Field("address", "this is not a mail address, as kim@example.org")
	}
	var u user
	var code string
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		list, err := tx.All[user]("SELECT "+userColumns+" FROM account_user WHERE id = (SELECT person FROM account_mail WHERE address = ?)", to)
		if err != nil {
			return err
		}
		u = user{}
		if len(list) > 0 {
			u = list[0]
		}
		code, err = s.newLink(tx, u.ID, to, "")
		return err
	})
	if err != nil || u.ID == 0 {
		return err
	}
	return s.letter(ctx, "signin", to, u, code, lang)
}

type linkRow struct {
	Person  id.ID
	Address string
}

// Link returns what a link does, and does not use it up. Some mail servers open each link of a letter, so a page must ask the person before it does something.
func (s *Service) Link(ctx context.Context, code string) (l Link, err error) {
	_, l, err = s.link(ctx, code)
	return l, err
}

func (s *Service) link(ctx context.Context, code string) (u user, l Link, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[linkRow]("SELECT person, address FROM account_link WHERE hash = ? AND person > 0 AND ends > ?", tokenHash(code), s.now())
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return oldLink
		}
		if u, err = tx.One[user]("SELECT "+userColumns+" FROM account_user WHERE id = ?", list[0].Person); err != nil {
			return err
		}
		l = Link{Handle: u.Handle, Address: list[0].Address}
		return nil
	})
	return u, l, err
}

// useLink deletes a link and returns its person, so that it works one time. A link for the sign-in does not confirm an address, and the other way round.
func (s *Service) useLink(tx *db.Tx, code string, confirm bool) (u user, address string, err error) {
	which := "address = ''"
	if confirm {
		which = "address <> ''"
	}
	list, err := tx.All[linkRow]("DELETE FROM account_link WHERE hash = ? AND person > 0 AND ends > ? AND "+which+" RETURNING person, address", tokenHash(code), s.now())
	if err != nil {
		return u, "", err
	}
	if len(list) == 0 {
		return u, "", oldLink
	}
	u, err = tx.One[user]("SELECT "+userColumns+" FROM account_user WHERE id = ?", list[0].Person)
	return u, list[0].Address, err
}

// SignInLink is SignIn with the code of a letter. With a new password, it also changes the password and ends all other sessions, the tokens and the passkeys, because somebody else may have made them.
func (s *Service) SignInLink(ctx context.Context, code, password string, dev Device) (token string, err error) {
	if !s.HasMail() {
		return "", noMail
	}
	hash := ""
	if password != "" {
		u, l, err := s.link(ctx, code)
		if err != nil {
			return "", err
		}
		if l.Address != "" {
			return "", oldLink
		}
		if hash, err = s.newHash(ctx, u, password); err != nil {
			return "", err
		}
	}
	var u user
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if u, _, err = s.useLink(tx, code, false); err != nil {
			return err
		}
		if hash != "" {
			if err := newPassword(tx, u.ID, hash, 0); err != nil {
				return err
			}
		}
		token, err = s.start(tx, u, dev)
		return err
	})
	if err != nil {
		return "", err
	}
	if hash != "" {
		s.guard.right(u.Handle, dev.Address)
	}
	return token, nil
}

// addressOf returns an empty string when the person has no mail address.
func addressOf(tx *db.Tx, person id.ID) (string, error) {
	list, err := tx.All[string]("SELECT address FROM account_mail WHERE person = ?", person)
	if err != nil || len(list) == 0 {
		return "", err
	}
	return list[0], nil
}

// forgetAddress also ends the links of the person, because they went to the old address.
func forgetAddress(tx *db.Tx, person id.ID) error {
	if _, err := tx.Exec("DELETE FROM account_mail WHERE person = ?", person); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM account_link WHERE person = ?", person)
	return err
}

// Address returns the mail address of a person, or an empty string. Only the person may see it.
func (s *Service) Address(ctx context.Context, person id.ID) (address string, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		address, err = addressOf(tx, person)
		return err
	})
	return address, err
}

// SetAddress sends a link to a new mail address. The account has the address after Confirm. It asks for the password, because the address is a way in.
func (s *Service) SetAddress(ctx context.Context, person id.ID, address, password, lang string, dev Device) error {
	if !s.HasMail() {
		return noMail
	}
	to, ok := mail.Clean(address)
	if !ok {
		return errs.Field("address", "this is not a mail address, as kim@example.org")
	}
	u, err := s.check(ctx, person, password, dev)
	if err != nil {
		return err
	}
	var code string
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		now, err := addressOf(tx, person)
		if err != nil {
			return err
		}
		if now == to {
			return errs.Field("address", "your account has this address already")
		}
		n, err := tx.One[int]("SELECT COUNT(*) FROM account_link WHERE person = ? AND address <> '' AND ends > ?", person, s.now().Add(linkTime-linkMemory))
		if err != nil {
			return err
		}
		if n >= maxAsks {
			return errs.Later(linkMemory, "you tried %d addresses. Try again in an hour", maxAsks)
		}
		code, err = s.newLink(tx, person, to, to)
		return err
	})
	if err != nil {
		return err
	}
	return s.letter(ctx, "confirm", to, u, code, lang)
}

// Confirm gives a person the address of a link. Only somebody who reads the mail of an address learns that another account has it.
func (s *Service) Confirm(ctx context.Context, code, lang string) error {
	if !s.HasMail() {
		return noMail
	}
	var u user
	var old string
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		var address string
		var err error
		if u, address, err = s.useLink(tx, code, true); err != nil {
			return err
		}
		taken, err := tx.All[id.ID]("SELECT person FROM account_mail WHERE address = ? AND person <> ?", address, u.ID)
		if err != nil {
			return err
		}
		if len(taken) > 0 {
			return errs.New(errs.Conflict, "another account has this address")
		}
		if old, err = addressOf(tx, u.ID); err != nil {
			return err
		}
		if err := forgetAddress(tx, u.ID); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO account_mail (person, address, made) VALUES (?, ?, ?)", u.ID, address, s.now())
		return err
	})
	if err != nil || old == "" {
		return err
	}
	return s.letter(ctx, "gone", old, u, "", lang)
}

// RemoveAddress takes the mail address away from an account.
func (s *Service) RemoveAddress(ctx context.Context, person id.ID, password, lang string, dev Device) error {
	u, err := s.check(ctx, person, password, dev)
	if err != nil {
		return err
	}
	var old string
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if old, err = addressOf(tx, person); err != nil {
			return err
		}
		return forgetAddress(tx, person)
	})
	if err != nil || old == "" || !s.HasMail() {
		return err
	}
	return s.letter(ctx, "gone", old, u, "", lang)
}
