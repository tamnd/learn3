package note

import (
	"context"
	"io"
	"strconv"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/ref"
)

// binTime is how long a deleted note stays in the bin.
const binTime = 30 * 24 * time.Hour

// Delete puts a note in the bin.
func (s *Service) Delete(ctx context.Context, v access.Viewer, note id.ID) error {
	n, err := s.one(ctx, v, note)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		k, err := tx.Exec("UPDATE note_note SET deleted = ? WHERE id = ? AND deleted = 0", s.now(), note)
		if err != nil || k == 0 {
			return err
		}
		return s.event(tx, "note.deleted", n, nil)
	})
}

// Restore takes a note out of the bin. When another note has its name now, its new name has a number.
func (s *Service) Restore(ctx context.Context, v access.Viewer, note id.ID) (Note, error) {
	n, err := s.one(ctx, v, note)
	if err != nil {
		return Note{}, err
	}
	if n.Deleted.IsZero() {
		return n.note(), nil
	}
	w, err := s.read(n.Body)
	if err != nil {
		return Note{}, err
	}
	n.Deleted = time.Time{}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := s.claim(tx, &n); err != nil {
			return err
		}
		k, err := tx.Exec("UPDATE note_note SET deleted = 0, slug = ?, kind = ? WHERE id = ? AND deleted > 0", n.Slug, string(n.Kind), note)
		if err != nil {
			return err
		}
		if k == 0 {
			return errGone
		}
		return s.event(tx, "note.edited", n, w.doc)
	})
	if err != nil {
		return Note{}, err
	}
	return n.note(), nil
}

// Empty deletes everything in the bin of the viewer now.
func (s *Service) Empty(ctx context.Context, v access.Viewer) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to see your notes")
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		return purge(tx, "SELECT id FROM note_note WHERE author = ? AND deleted > 0", v.User)
	})
}

// Jobs has the work that empties the bins.
func (s *Service) Jobs() []job.Job {
	return []job.Job{{Name: "note.bin", When: job.Daily(3, 50), Run: func(ctx context.Context) error {
		return s.db.Write(ctx, func(tx *db.Tx) error {
			return purge(tx, "SELECT id FROM note_note WHERE deleted > 0 AND deleted < ?", s.now().Add(-binTime))
		})
	}}}
}

// purge deletes the notes that a query finds, with everything about them.
func purge(tx *db.Tx, query string, arg any) error {
	list, err := tx.All[id.ID](query, arg)
	if err != nil || len(list) == 0 {
		return err
	}
	for _, note := range list {
		if err := access.DeleteLinksOf(tx, ref.Of(ref.Note, note)); err != nil {
			return err
		}
	}
	for _, q := range []string{"DELETE FROM note_version WHERE note", "DELETE FROM note_link WHERE note", "DELETE FROM note_name WHERE note", "DELETE FROM note_note WHERE id"} {
		if _, err := tx.Exec(q+" {{in ids}}", db.List(list)); err != nil {
			return err
		}
	}
	return nil
}

// Export writes each note as a Markdown file, as File has it, and all old versions in one JSON file. The notes in the bin are in their own folder. Import reads the same files.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	versions, used, names := []oldVersion{}, map[string]bool{}, map[id.ID][]string{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		type name struct {
			Note id.ID
			Name string
		}
		for n, err := range tx.Rows[name]("SELECT note, name FROM note_name WHERE author = ? ORDER BY name", person) {
			if err != nil {
				return err
			}
			names[n.Note] = append(names[n.Note], n.Name)
		}
		for n, err := range tx.Rows[row]("SELECT "+columns+" FROM note_note t WHERE t.author = ? ORDER BY t.id", person) {
			if err != nil {
				return err
			}
			base := n.Slug
			if !n.Deleted.IsZero() {
				base = "bin/" + base
			}
			name := base + ".md"
			for i := 2; used[name]; i++ {
				name = base + "-" + strconv.Itoa(i) + ".md"
			}
			used[name] = true
			if err := f.Text(name, s.file(n, name, names[n.ID]).String()); err != nil {
				return err
			}
		}
		type stored struct {
			Note id.ID
			version
		}
		for o, err := range tx.Rows[stored]("SELECT o.note, o.n, o.title, o.body, o.at FROM note_version o JOIN note_note t ON t.id = o.note WHERE t.author = ? ORDER BY o.note, o.n", person) {
			if err != nil {
				return err
			}
			versions = append(versions, oldVersion{o.Note, o.public()})
		}
		return nil
	})
	if err != nil {
		return err
	}
	return f.JSON(versionsFile, versions)
}

// Zip writes the zip file with the notes of the viewer. It is the folder of the notes in the export of all data.
func (s *Service) Zip(ctx context.Context, v access.Viewer, w io.Writer) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to see your notes")
	}
	if err := s.opt.Pace.Person(v.User, importPace); err != nil {
		return err
	}
	a := archive.New(w)
	if err := s.Export(ctx, v.User, a.Folder("note")); err != nil {
		return err
	}
	return a.Close("learn3")
}

// file returns the file of a note.
func (s *Service) file(n row, path string, names []string) File {
	d, _ := doc.Parse(n.Body, s.profile)
	f := File{Path: path, Title: n.Title, ID: n.ID, Created: n.at(), Saved: n.Saved.Time(), Deleted: n.Deleted, Pinned: n.Pinned, Margin: n.Kind == Margin, Tags: d.Tags(), Place: n.place(), Front: n.Front, Text: n.Body}
	for _, name := range names {
		if name != n.Slug {
			f.Aliases = append(f.Aliases, name)
		}
	}
	return f
}

// Erase deletes the notes of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	return purge(tx, "SELECT id FROM note_note WHERE author = ?", person)
}
