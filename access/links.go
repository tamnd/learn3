package access

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Migrations has the table of links.
var Migrations = db.Set{Feature: "access", FS: files}

// Link gives everybody who has its token the right to read one thing.
type Link struct {
	Hash   string
	Object ref.Ref
	Author id.ID
	Made   time.Time
	Ends   time.Time // zero for no end
}

// NewLink makes a link and returns it with its token. Only the hash of the token is stored, so the token cannot be shown again. The caller checks that the author may share the object.
func NewLink(tx *db.Tx, author id.ID, object ref.Ref, ends time.Time) (l Link, token string, err error) {
	token = rand.Text()
	l = Link{Hash: hash(token), Object: object, Author: author, Made: time.Now().UTC().Truncate(time.Millisecond), Ends: ends}
	_, err = tx.Exec("INSERT INTO access_link (hash, object, author, made, ends) VALUES (?, ?, ?, ?, ?)", l.Hash, l.Object, l.Author, l.Made, l.Ends)
	return l, token, err
}

// OpenLink returns the object of a token. A token that ended is not found.
func OpenLink(tx *db.Tx, token string) (ref.Ref, error) {
	l, err := tx.One[Link]("SELECT * FROM access_link WHERE hash = ? AND (ends = 0 OR ends > ?)", hash(token), time.Now())
	if err != nil {
		return ref.Ref{}, err
	}
	return l.Object, nil
}

// Links returns the links of an object, the newest first.
func Links(tx *db.Tx, object ref.Ref) ([]Link, error) {
	return tx.All[Link]("SELECT * FROM access_link WHERE object = ? ORDER BY made DESC, hash", object)
}

// DeleteLink takes a link away. Only its author can do this.
func DeleteLink(tx *db.Tx, author id.ID, hash string) error {
	n, err := tx.Exec("DELETE FROM access_link WHERE hash = ? AND author = ?", hash, author)
	if err == nil && n == 0 {
		return errs.New(errs.NotFound, "this link does not exist")
	}
	return err
}

// DeleteLinksOf removes all links to an object. Call it when the object is deleted.
func DeleteLinksOf(tx *db.Tx, object ref.Ref) error {
	_, err := tx.Exec("DELETE FROM access_link WHERE object = ?", object)
	return err
}

// EraseLinks removes all links that a person made.
func EraseLinks(tx *db.Tx, author id.ID) error {
	_, err := tx.Exec("DELETE FROM access_link WHERE author = ?", author)
	return err
}

func hash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
