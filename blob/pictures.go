package blob

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"io"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
)

//go:embed migrations/*.sql
var files embed.FS

// MaxPicture is the largest file of a picture that a person can send, in bytes.
const MaxPicture = 10 << 20

// maxWaiting is how many pictures of a person can wait for the text that they belong to. A new one takes the place of the oldest.
const maxWaiting = 20

// wait is how long a picture without a text stays, and a file without a picture.
const wait = 24 * time.Hour

// Options has what Pictures needs from the program.
type Options struct {
	Store Store

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Pictures is the feature that keeps the pictures of people.
//
// A person first adds a picture, and only they can see it. Then a feature takes it in the transaction that stores the text, and from there the feature answers who may see it. A picture that no feature takes goes away after a day.
type Pictures struct {
	db   *db.DB
	opt  Options
	work chan struct{} // two pictures at a time, because each one can need much memory
}

// NewPictures returns the feature.
func NewPictures(d *db.DB, opt Options) (*Pictures, error) {
	if opt.Store == nil || opt.IDs == nil {
		return nil, errors.New("blob: the options need a store and a source of ids")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Pictures{d, opt, make(chan struct{}, 2)}, nil
}

// Name returns "blob".
func (p *Pictures) Name() string { return "blob" }

// Migrations returns the table.
func (p *Pictures) Migrations() fs.FS { return files }

// Picture is what a page needs to know about a picture.
type Picture struct {
	ID     id.ID `json:"id"`
	Width  int   `json:"width"` // of the small one
	Height int   `json:"height"`
	Large  bool  `json:"large,omitzero"` // there is one with more pixels
}

type picture struct {
	ID        id.ID
	Owner     id.ID
	Small     string
	SmallKind string
	Large     string
	LargeKind string
	Width     int
	Height    int
	Used      bool
}

const columns = "id, owner, small, small_kind, large, large_kind, width, height, used"

func (p picture) show() Picture { return Picture{p.ID, p.Width, p.Height, p.Large != ""} }

// Add reads a picture and stores it. The oldest picture of the person that is in no text goes away when there are too many.
func (p *Pictures) Add(ctx context.Context, v access.Viewer, r io.Reader) (Picture, error) {
	return p.add(ctx, v, r, renew)
}

// AddSquare is Add for the picture of a person. It keeps the middle of the picture, as a square with at most 320 pixels on a side.
func (p *Pictures) AddSquare(ctx context.Context, v access.Viewer, r io.Reader) (Picture, error) {
	return p.add(ctx, v, r, square)
}

func (p *Pictures) add(ctx context.Context, v access.Viewer, r io.Reader, renew func([]byte) (small, large encoded, err error)) (Picture, error) {
	if !v.SignedIn() {
		return Picture{}, errs.New(errs.SignIn, "sign in to add a picture")
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxPicture+1))
	if err != nil {
		return Picture{}, err
	}
	if len(data) > MaxPicture {
		return Picture{}, errs.New(errs.TooLarge, "a picture has at most %d MB", MaxPicture>>20)
	}
	select {
	case p.work <- struct{}{}:
		defer func() { <-p.work }()
	case <-ctx.Done():
		return Picture{}, ctx.Err()
	}
	small, large, err := renew(data)
	if err != nil {
		return Picture{}, err
	}
	row := picture{ID: p.opt.IDs.Next(), Owner: v.User, SmallKind: small.kind, LargeKind: large.kind, Width: small.width, Height: small.height}
	if row.Small, err = p.put(ctx, small); err != nil {
		return Picture{}, err
	}
	if large.data != nil {
		if row.Large, err = p.put(ctx, large); err != nil {
			return Picture{}, err
		}
	}
	err = p.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO blob_picture ("+columns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0)",
			row.ID, row.Owner, row.Small, row.SmallKind, row.Large, row.LargeKind, row.Width, row.Height)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM blob_picture WHERE owner = ? AND used = 0
			AND id NOT IN (SELECT id FROM blob_picture WHERE owner = ? AND used = 0 ORDER BY id DESC LIMIT ?)`, v.User, v.User, maxWaiting)
		return err
	})
	return row.show(), err
}

func (p *Pictures) put(ctx context.Context, e encoded) (string, error) {
	i, err := p.opt.Store.Put(ctx, bytes.NewReader(e.data))
	return i.Name, err
}

// Get returns pictures by id, without those that do not exist. The caller knows who may see them.
func (p *Pictures) Get(ctx context.Context, ids []id.ID) (map[id.ID]Picture, error) {
	out := map[id.ID]Picture{}
	if len(ids) == 0 {
		return out, nil
	}
	err := p.db.Read(ctx, func(tx *db.Tx) error {
		for row, err := range tx.Rows[picture]("SELECT "+columns+" FROM blob_picture WHERE id {{in ids}}", db.List(ids)) {
			if err != nil {
				return err
			}
			out[row.ID] = row.show()
		}
		return nil
	})
	return out, err
}

var errGone = errs.New(errs.NotFound, "this picture does not exist, or you cannot see it")

// Waiting returns a picture that a person added and that is in no text yet.
func (p *Pictures) Waiting(ctx context.Context, v access.Viewer, x id.ID) (Picture, error) {
	row, err := p.row(ctx, x)
	if err == nil && (row.Used || !v.SignedIn() || row.Owner != v.User) {
		err = errGone
	}
	return row.show(), err
}

func (p *Pictures) row(ctx context.Context, x id.ID) (row picture, err error) {
	err = p.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[picture]("SELECT "+columns+" FROM blob_picture WHERE id = ?", x)
		if err == nil && len(list) == 0 {
			err = errGone
		}
		if err == nil {
			row = list[0]
		}
		return err
	})
	return row, err
}

// Take gives pictures of a person to a feature. It is part of the transaction that stores the text. It fails when a picture is of another person, is in another text, or has gone.
func (p *Pictures) Take(tx *db.Tx, owner id.ID, ids []id.ID) error {
	if len(ids) == 0 {
		return nil
	}
	n, err := tx.Exec("UPDATE blob_picture SET used = 1 WHERE id {{in ids}} AND owner = ? AND used = 0", db.List(ids), owner)
	if err == nil && n != int64(len(ids)) {
		err = errs.New(errs.Invalid, "a picture is not there any more. Add it again")
	}
	return err
}

// Drop deletes pictures that a feature took. The files go away in the next days.
func (p *Pictures) Drop(tx *db.Tx, ids []id.ID) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec("DELETE FROM blob_picture WHERE id {{in ids}}", db.List(ids))
	return err
}

// Content is an open picture. Close it at the end.
type Content struct {
	File
	Kind string // the media type
	Tag  string // it is another one when the content is another one
}

// Open opens a picture, the large one when there is one and the caller wants it. The caller knows who may see it.
func (p *Pictures) Open(ctx context.Context, x id.ID, large bool) (*Content, error) {
	row, err := p.row(ctx, x)
	if err != nil {
		return nil, err
	}
	name, kind := row.Small, row.SmallKind
	if large && row.Large != "" {
		name, kind = row.Large, row.LargeKind
	}
	f, err := p.opt.Store.Open(ctx, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errs.Wrap(errs.NotFound, err, "the file of this picture is not there")
	}
	if err != nil {
		return nil, err
	}
	return &Content{f, kind, name}, nil
}

// Jobs returns the work that deletes pictures without a text and files without a picture.
func (p *Pictures) Jobs() []job.Job {
	return []job.Job{{Name: "blob.clean", When: job.Daily(3, 40), Run: func(ctx context.Context) error {
		_, err := p.Clean(ctx)
		return err
	}}}
}

// Clean deletes the pictures that no feature took in a day, and the files that belong to no picture. It returns the number of files.
func (p *Pictures) Clean(ctx context.Context) (int, error) {
	before := p.opt.Now().Add(-wait)
	err := p.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM blob_picture WHERE used = 0 AND id < ?", id.At(before))
		return err
	})
	if err != nil {
		return 0, err
	}
	return p.opt.Store.Clean(ctx, before, func(names []string) (map[string]bool, error) {
		used := map[string]bool{}
		for part := range slices.Chunk(names, 500) {
			err := p.db.Read(ctx, func(tx *db.Tx) error {
				for name, err := range tx.Rows[string]("SELECT small FROM blob_picture WHERE small {{in texts}} UNION SELECT large FROM blob_picture WHERE large <> '' AND large {{in texts}}", db.List(part), db.List(part)) {
					if err != nil {
						return err
					}
					used[name] = true
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		return used, nil
	})
}

// Export writes the pictures of a person as files, each with its largest size. The name of a file is the id of the picture.
func (p *Pictures) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	var rows []picture
	err := p.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[picture]("SELECT "+columns+" FROM blob_picture WHERE owner = ? ORDER BY id", person)
		return err
	})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := p.export(ctx, row, f); err != nil {
			return err
		}
	}
	return nil
}

func (p *Pictures) export(ctx context.Context, row picture, f *archive.Folder) error {
	c, err := p.Open(ctx, row.ID, true)
	if errs.KindOf(err) == errs.NotFound {
		return nil // one lost file must not stop the export of all the others
	}
	if err != nil {
		return err
	}
	defer c.Close()
	w, err := f.Create(row.ID.String() + "." + strings.TrimPrefix(c.Kind, "image/"))
	if err != nil {
		return err
	}
	_, err = io.Copy(w, c)
	return err
}

// Erase deletes all pictures of a person. The files go away in the next days.
func (p *Pictures) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM blob_picture WHERE owner = ?", person)
	return err
}
