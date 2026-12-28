package note

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

const (
	// MaxUpload is the largest number of bytes of the files that a person sends at once.
	MaxUpload = 32 << 20
	// MaxFiles is the largest number of notes in them.
	MaxFiles = 5000

	maxUnpacked = 64 << 20 // bytes of text in zip files
	maxFront    = 10_000   // characters
	maxNames    = 50       // of one note

	importPace  = 20  // an import is as much work as this number of saves
	importBatch = 100 // notes in one transaction
)

// versionsFile has the old versions of all notes in an export.
const versionsFile = "versions.json"

type oldVersion struct {
	Note id.ID `json:"note"`
	Version
}

// Upload collects the files of an import. The zero value is ready.
type Upload struct {
	files    []File
	versions map[id.ID][]Version
	other    int
	size     int64
}

// Add reads a Markdown file, or a zip file with all Markdown files in it. Other files are only counted, and hidden folders, as ".obsidian", are not.
func (u *Upload) Add(name string, r io.ReaderAt, size int64) error {
	var start [4]byte
	if n, _ := r.ReadAt(start[:], 0); n == 4 && string(start[:]) == "PK\x03\x04" {
		z, err := zip.NewReader(r, size)
		if err != nil {
			return errs.Wrap(errs.Invalid, err, "this zip file is broken")
		}
		return u.unpack(z)
	}
	return u.read(name, io.NewSectionReader(r, 0, size))
}

func (u *Upload) unpack(z *zip.Reader) error {
	// The export of all data of a person has the notes in one folder, and files of other features beside it.
	prefix := ""
	if slices.ContainsFunc(z.File, func(f *zip.File) bool { return f.Name == "note/"+versionsFile }) {
		prefix = "note/"
	}
	for _, f := range z.File {
		name, ok := strings.CutPrefix(strings.ReplaceAll(f.Name, `\`, "/"), prefix)
		if !ok || strings.HasSuffix(name, "/") || hidden(name) {
			continue
		}
		r, err := f.Open()
		if err == nil {
			err = u.read(name, r)
			err = cmp.Or(err, r.Close())
		}
		if errs.KindOf(err) == errs.Internal && err != nil {
			err = errs.Wrap(errs.Invalid, err, "this zip file is broken")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func hidden(name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." || part == "__MACOSX" {
			return true
		}
	}
	return false
}

func (u *Upload) read(name string, r io.Reader) error {
	ending := strings.ToLower(path.Ext(name))
	markdown := ending == ".md" || ending == ".markdown"
	if !markdown && name != versionsFile {
		u.other++
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(r, maxUnpacked-u.size+1))
	if err != nil {
		return err
	}
	if u.size += int64(len(b)); u.size > maxUnpacked {
		return errs.New(errs.TooLarge, "these files have more than %d MB of text. Send them in parts", maxUnpacked>>20)
	}
	if markdown {
		if len(u.files) == MaxFiles {
			return errs.New(errs.TooLarge, "these are more than %d files. Send them in parts", MaxFiles)
		}
		u.files = append(u.files, ReadFile(name, string(b)))
		return nil
	}
	var list []oldVersion
	if broken := json.Unmarshal(b, &list); broken != nil {
		list = nil // another program has a file with this name too
		u.other++
	}
	u.versions = map[id.ID][]Version{}
	for _, o := range list {
		u.versions[o.Note] = append(u.versions[o.Note], o.Version)
	}
	return nil
}

// Imported says what an import did.
type Imported struct {
	Added   int       `json:"added"`
	There   int       `json:"there"` // notes that were there with the same text
	Other   int       `json:"other"` // files that are not notes
	Skipped []Skipped `json:"skipped"`
}

// Skipped is a file that did not become a note.
type Skipped struct {
	Path    string `json:"path"`
	Problem string `json:"problem"`
	Err     error  `json:"-"`
}

// Import makes a note from each file. It never changes a note that is there: a file with the same title and text as a note is skipped, so a second import is safe, and one with another text becomes a new note.
//
// When it stops in the middle, the notes until then are there. The next import goes on from them.
func (s *Service) Import(ctx context.Context, v access.Viewer, u *Upload) (Imported, error) {
	out := Imported{Other: u.other, Skipped: []Skipped{}}
	if !v.SignedIn() {
		return out, errs.New(errs.SignIn, "sign in to write a note")
	}
	if len(u.files) == 0 {
		return out, errs.Field("files", "there is no Markdown file in this")
	}
	if err := s.opt.Pace.Person(v.User, importPace); err != nil {
		return out, err
	}
	there, err := s.marks(ctx, v.User)
	if err != nil {
		return out, err
	}
	var batch []arrival
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := s.db.Write(ctx, func(tx *db.Tx) error {
			for _, a := range batch {
				if err := s.add(tx, a); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			out.Added += len(batch)
		}
		batch = batch[:0]
		return err
	}
	for _, f := range u.files {
		a, err := s.arrive(v.User, f, u.versions[f.ID])
		if err != nil {
			out.Skipped = append(out.Skipped, Skipped{Path: f.Path, Problem: err.Error(), Err: err})
			continue
		}
		// Two notes can be equal, as two empty ones with one title. So each note that is there counts for one file.
		if m := a.mark(); there[m] > 0 {
			there[m]--
			out.There++
			continue
		}
		if batch = append(batch, a); len(batch) == importBatch {
			if err := flush(); err != nil {
				return out, err
			}
		}
	}
	err = flush()
	return out, err
}

// print is short for the title, the text and the place of a note.
type print [sha256.Size]byte

func (n row) mark() print {
	h := sha256.New()
	for _, part := range []string{n.Title, n.Body, n.About.String(), n.Place, strconv.FormatBool(!n.Deleted.IsZero())} {
		_, _ = io.WriteString(h, strconv.Itoa(len(part))+":"+part)
	}
	return print(h.Sum(nil))
}

func (s *Service) marks(ctx context.Context, person id.ID) (map[print]int, error) {
	out := map[print]int{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for n, err := range tx.Rows[row]("SELECT title, body, about, place, deleted FROM note_note WHERE author = ?", person) {
			if err != nil {
				return err
			}
			out[n.mark()]++
		}
		return nil
	})
	return out, err
}

// arrival is a note from a file.
type arrival struct {
	row
	doc      *doc.Doc
	saved    time.Time
	want     string   // the name of the file
	names    []string // other names
	versions []Version
}

func (s *Service) arrive(person id.ID, f File, versions []Version) (a arrival, err error) {
	if utf8.RuneCountInString(f.Front) > maxFront {
		return a, errs.Field("text", "the lines at the top of a file have at most %d characters", maxFront)
	}
	text := f.Text
	if len(f.Tags) > 0 {
		if text = strings.TrimRight(text, " \n"); text != "" {
			text += "\n\n"
		}
		text += "#" + strings.Join(f.Tags, " #")
	}
	w, err := s.read(text)
	if err != nil {
		return a, err
	}
	a.row = row{Author: person, Kind: Page, Body: w.body, HTML: w.html, HTMLVersion: doc.Version, Version: 1, Pinned: f.Pinned, Deleted: f.Deleted, Front: f.Front, Made: f.Created}
	a.doc = w.doc
	if f.Place != nil {
		if err := f.Place.check(); err != nil {
			return a, err
		}
		if err := a.put(*f.Place); err != nil {
			return a, err
		}
		if f.Margin {
			a.Kind = Margin
		}
	}
	a.Start = s.first(a.row, w)
	name := strings.TrimSpace(f.Name())
	for _, t := range []string{cmp.Or(f.Title, name), name, ""} {
		if utf8.RuneCountInString(t) > MaxTitle {
			t = cut(t, MaxTitle-1)
		}
		if a.Title, err = title(t, w); err == nil {
			break
		}
	}
	if err != nil {
		return a, err
	}
	a.saved = f.Saved
	if a.saved.IsZero() {
		a.saved = f.Created
	}
	a.want = doc.Slug(name)
	names := f.Aliases
	if f.Deleted.IsZero() {
		names = append([]string{name}, names...)
	}
	for _, n := range names {
		if n = doc.Slug(n); n != "" && !slices.Contains(a.names, n) && len(a.names) < maxNames {
			a.names = append(a.names, n)
		}
	}
	a.versions = usable(versions)
	if k := len(a.versions); k > 0 {
		a.Version = a.versions[k-1].N + 1
	}
	return a, nil
}

// usable returns the versions that Save could have made, the oldest first.
func usable(list []Version) []Version {
	byN := map[int]Version{}
	for _, o := range list {
		if o.N > 0 && o.N < 1<<31 && !o.At.IsZero() && utf8.RuneCountInString(o.Text) <= MaxText && utf8.RuneCountInString(o.Title) <= MaxTitle && !strings.ContainsRune(o.Text+o.Title, 0) {
			byN[o.N] = o
		}
	}
	out := slices.Collect(maps.Values(byN))
	slices.SortFunc(out, func(a, b Version) int { return cmp.Compare(a.N, b.N) })
	return out
}

// add stores a note from a file.
func (s *Service) add(tx *db.Tx, a arrival) error {
	n := a.row
	n.ID = s.opt.IDs.Next()
	var err error
	if n.Saved, err = spot(tx, n, a.saved); err != nil {
		return err
	}
	if err := s.claimAs(tx, &n, a.want); err != nil {
		return err
	}
	if err := s.insert(tx, n, a.doc); err != nil {
		return err
	}
	for _, name := range a.names {
		// A name that leads to another note stays there.
		if _, err := tx.Exec("INSERT INTO note_name (author, name, note) VALUES (?, ?, ?) ON CONFLICT (author, name) DO NOTHING", n.Author, name, n.ID); err != nil {
			return err
		}
	}
	for _, o := range a.versions {
		if _, err := tx.Exec("INSERT INTO note_version (note, n, title, body, at) VALUES (?, ?, ?, ?, ?)", n.ID, o.N, o.Title, o.Text, o.At); err != nil {
			return err
		}
	}
	return nil
}

// spot returns the place of a note in the list of its author, which goes by the time of the last save. No two notes have the same one.
func spot(tx *db.Tx, n row, saved time.Time) (id.ID, error) {
	const step = 1 << 22 // the ids of one millisecond
	from := max(id.At(saved), 1)
	if saved.IsZero() || from > n.ID {
		return n.ID, nil // the file does not say it, or it is not true
	}
	last, err := tx.One[id.ID]("SELECT COALESCE(MAX(saved), 0) FROM note_note WHERE author = ? AND saved >= ? AND saved < ?", n.Author, from, from+step)
	if err != nil || last == 0 {
		return from, err
	}
	return last + 1, nil
}
