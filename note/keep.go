package note

import (
	"context"
	"encoding/json/v2"
	"strconv"
	"strings"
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

// Export writes each note as a Markdown file with its title and its times at the top, and all old versions in one JSON file. The notes in the bin are in their own folder.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	type old struct {
		Note id.ID `json:"note"`
		Version
	}
	versions, used := []old{}, map[string]bool{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for n, err := range tx.Rows[row]("SELECT "+columns+" FROM note_note t WHERE t.author = ? ORDER BY t.id", person) {
			if err != nil {
				return err
			}
			name := n.Slug
			if !n.Deleted.IsZero() {
				name = "bin/" + name
			}
			if used[name] {
				name += "-" + n.ID.String()
			}
			used[name] = true
			if err := f.Text(name+".md", s.file(n)); err != nil {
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
			versions = append(versions, old{o.Note, o.public()})
		}
		return nil
	})
	if err != nil {
		return err
	}
	return f.JSON("versions.json", versions)
}

// file writes a note as a Markdown file with a front matter in YAML.
func (s *Service) file(n row) string {
	var b strings.Builder
	line := func(key, value string) { b.WriteString(key + ": " + value + "\n") }
	quote := func(s string) string {
		// A string in JSON is a string in YAML too.
		q, _ := json.Marshal(s)
		return string(q)
	}
	b.WriteString("---\n")
	line("title", quote(n.Title))
	line("id", quote(n.ID.String()))
	line("created", n.ID.Time().UTC().Format(time.RFC3339))
	line("saved", n.Saved.Time().UTC().Format(time.RFC3339))
	if n.Pinned {
		line("pinned", strconv.FormatBool(n.Pinned))
	}
	d, _ := doc.Parse(n.Body, s.profile)
	if tags := d.Tags(); len(tags) > 0 {
		for i, t := range tags {
			tags[i] = quote(t)
		}
		line("tags", "["+strings.Join(tags, ", ")+"]")
	}
	if p := n.place(); p != nil {
		line("about", quote(p.Ref.String()))
		for _, part := range [][2]string{{"quote", p.Quote}, {"before", p.Before}, {"after", p.After}, {"lang", p.Lang}} {
			if part[1] != "" {
				line(part[0], quote(part[1]))
			}
		}
	}
	b.WriteString("---\n\n" + n.Body)
	if !strings.HasSuffix(n.Body, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

// Erase deletes the notes of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	return purge(tx, "SELECT id FROM note_note WHERE author = ?", person)
}
