// Package notesync keeps a folder of Markdown files and the notes of a person on a learn3 site equal.
//
// The folder can have any form, and each file in it is a note. A program for Markdown can write them, or git can keep them. The hidden folder ".learn3" has what the last sync saw, so the next one knows which side changed. It belongs to one computer, and git ignores it.
//
// No text is lost:
//   - When both sides changed, the changes are joined line by line. When both changed the same lines, the text of the site comes in a second file beside the first, and the note waits until a person deletes the second file.
//   - A change is stronger than a deletion.
//   - A file whose note was deleted goes to ".learn3/bin", and a note whose file was deleted goes to the bin of the site.
package notesync

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tamnd/learn3/client"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/note"
)

// Action is what a sync did with one file.
type Action string

// The actions.
const (
	Added    Action = "added"    // a new file became a note
	Sent     Action = "sent"     // the changes of a file went to the site
	Got      Action = "got"      // a note, or the changes of one, came into the folder
	Binned   Action = "binned"   // the file is gone, so the note is in the bin of the site
	Removed  Action = "removed"  // the note is gone, so the file is in .learn3/bin
	Conflict Action = "conflict" // both sides changed the same lines. Why has the name of the second file
	Waiting  Action = "waiting"  // the second file of a conflict is still there
	Skipped  Action = "skipped"  // the site or the disk refused the file. Why says the reason
)

// Step is one action.
type Step struct {
	Do   Action
	Path string
	Why  string
}

// Options has the choices of a sync.
type Options struct {
	// Yes allows a sync that deletes more than half of the notes on one side.
	Yes bool

	// Report hears about each step.
	Report func(Step)
}

// ErrMany is the error of a sync that would delete more than half of the notes on one side. It did nothing.
var ErrMany = errors.New("more than half of the notes would be deleted")

const (
	home      = ".learn3"
	stateFile = home + "/state.json"
	maxFile   = 1 << 20

	// One upload has at most this many files and bytes.
	sendFiles = 500
	sendBytes = 16 << 20
)

type state struct {
	Site  string   `json:"site"`
	Notes []*entry `json:"notes"`
}

// entry is a note as the last sync left it.
type entry struct {
	ID      id.ID  `json:"id"`
	Path    string `json:"path"`
	Hash    string `json:"hash"` // of the file. An empty one means that the file must go to the site
	Version int    `json:"version"`
	Title   string `json:"title"`
	Pinned  bool   `json:"pinned,omitzero"`
	Front   string `json:"front,omitzero"` // the hash of the lines of other programs
	Copy    string `json:"copy,omitzero"`  // the second file of a conflict

	file    *file
	now     *note.Note // on the site. It is nil when the note is not there any more
	waiting bool
	gone    bool // forget it
}

// file is a Markdown file in the folder.
type file struct {
	note.File
	hash  string
	title string // the title in the file, or the name of the file
	bad   string // why it cannot be read
	known bool   // it belongs to an entry
}

func (e *entry) changed() bool { return e.file.hash != e.Hash || e.file.title != e.Title }

type run struct {
	c       *client.Client
	root    *os.Root
	report  func(Step)
	state   state
	files   map[string]*file
	remote  map[id.ID]*note.Note
	entries map[id.ID]*entry
}

// Sync makes the folder and the site equal. When it stops with an error, everything until then is done, and the next sync goes on from there.
func Sync(ctx context.Context, c *client.Client, folder *os.Root, opt Options) (err error) {
	r := &run{c: c, root: folder, report: opt.Report, files: map[string]*file{}, remote: map[id.ID]*note.Note{}, entries: map[id.ID]*entry{}}
	if r.report == nil {
		r.report = func(Step) {}
	}
	if err := r.load(); err != nil {
		return err
	}
	if err := r.walk(); err != nil {
		return err
	}
	if err := r.list(ctx); err != nil {
		return err
	}
	r.match()
	if err := r.look(ctx); err != nil {
		return err
	}
	if !opt.Yes {
		if err := r.count(); err != nil {
			return err
		}
	}
	defer func() { err = errors.Join(err, r.save()) }()
	for _, e := range slices.Clone(r.state.Notes) {
		if err := r.soft(e.Path, r.one(ctx, e)); err != nil {
			return err
		}
	}
	if err := r.up(ctx); err != nil {
		return err
	}
	return r.down(ctx)
}

// Site returns the address of the site that a folder belongs to. It is empty before the first sync.
func Site(folder *os.Root) (string, error) {
	s, err := read(folder)
	return s.Site, err
}

func read(folder *os.Root) (s state, err error) {
	b, err := folder.ReadFile(stateFile)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("the file %s is broken. Delete it, and the next sync compares all notes again: %w", stateFile, err)
	}
	return s, nil
}

func (r *run) load() (err error) {
	if r.state, err = read(r.root); err != nil {
		return err
	}
	if s := r.state.Site; s != "" && s != r.c.Site() {
		return fmt.Errorf("this folder belongs to %s and not to %s", s, r.c.Site())
	}
	r.state.Site = r.c.Site()
	for _, e := range r.state.Notes {
		r.entries[e.ID] = e
	}
	for _, folder := range []string{home + "/text", home + "/bin"} {
		if err := r.root.MkdirAll(folder, 0o755); err != nil {
			return err
		}
	}
	return r.root.WriteFile(home+"/.gitignore", []byte("*\n"), 0o644)
}

func (r *run) save() error {
	r.state.Notes = slices.DeleteFunc(r.state.Notes, func(e *entry) bool { return e.gone })
	b, err := json.Marshal(r.state)
	if err != nil {
		return err
	}
	return r.put(stateFile, b)
}

// put writes a file so that nobody sees a half of it.
func (r *run) put(name string, data []byte) error {
	const half = home + "/half"
	if err := r.root.WriteFile(half, data, 0o644); err != nil {
		return err
	}
	return r.root.Rename(half, name)
}

// walk reads the files of the folder.
func (r *run) walk() error {
	return fs.WalkDir(r.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err // a folder that cannot be read must not look like an empty one
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !note.Markdown(name) {
			return nil
		}
		r.files[name] = r.open(name)
		return nil
	})
}

func (r *run) open(name string) *file {
	bad := func(why string) *file { return &file{File: note.File{Path: name}, bad: why} }
	info, err := r.root.Stat(name)
	if err != nil {
		return bad(err.Error())
	}
	if info.Size() > maxFile {
		return bad(fmt.Sprintf("a file has at most %d MB", maxFile>>20))
	}
	b, err := r.root.ReadFile(name)
	if err != nil {
		return bad(err.Error())
	}
	return parse(name, b)
}

func parse(name string, b []byte) *file {
	f := &file{File: note.ReadFile(name, string(b)), hash: hash(b)}
	f.title = cmp.Or(f.Title, f.Name())
	return f
}

func hash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (r *run) list(ctx context.Context) error {
	type part struct {
		Items []*note.Note `json:"items"`
		Next  string       `json:"next"`
	}
	for before := ""; ; {
		p, err := r.c.Do[part](ctx, "GET /api/v1/notes"+before, nil)
		if err != nil {
			return err
		}
		for _, n := range p.Items {
			r.remote[n.ID] = n
		}
		if p.Next == "" {
			return nil
		}
		before = "?before=" + p.Next
	}
}

func (r *run) get(ctx context.Context, i id.ID) (*note.Note, error) {
	return r.c.Do[*note.Note](ctx, "GET /api/v1/notes/"+i.String(), nil)
}

// match finds the file of each entry: at the same path, or with the same id, or with the same content when a person moved it.
func (r *run) match() {
	for _, e := range r.state.Notes {
		if e.Copy == "" {
			continue
		}
		if f := r.files[e.Copy]; f != nil {
			f.known, e.waiting = true, true
		} else {
			// The person deleted the second file, so the first one has the text that they want.
			e.Copy, e.Hash = "", ""
		}
	}
	take := func(e *entry, f *file) {
		if e.file == nil && f != nil && !f.known {
			e.file, f.known = f, true
		}
	}
	for _, e := range r.state.Notes {
		if f := r.files[e.Path]; f != nil && (f.ID == e.ID || r.entries[f.ID] == nil) {
			take(e, f)
		}
	}
	names := r.names()
	ids, hashes := map[id.ID]*file{}, map[string]*file{}
	for _, name := range names {
		if f := r.files[name]; !f.known && f.bad == "" {
			ids[f.ID], hashes[f.hash] = f, f
		}
	}
	for _, e := range r.state.Notes {
		take(e, ids[e.ID])
	}
	for _, e := range r.state.Notes {
		take(e, r.files[e.Path])
	}
	for _, e := range r.state.Notes {
		take(e, hashes[e.Hash])
	}
}

func (r *run) names() []string {
	names := make([]string, 0, len(r.files))
	for name := range r.files {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// look finds each entry on the site. A note that somebody saves during the list can be missing in it, so a missing one is asked for by itself.
func (r *run) look(ctx context.Context) error {
	for _, e := range r.state.Notes {
		if e.now = r.remote[e.ID]; e.now != nil {
			continue
		}
		n, err := r.get(ctx, e.ID)
		if errs.KindOf(err) == errs.NotFound {
			continue
		}
		if err != nil {
			return err
		}
		e.now = n
	}
	return nil
}

func (e *entry) binned() bool { return e.now == nil || !e.now.Deleted.IsZero() }

// count stops a sync with the wrong token, with an empty folder in the place of the right one, or with a site that lost its notes.
func (r *run) count() error {
	here, there := 0, 0
	for _, e := range r.state.Notes {
		switch {
		case e.waiting:
		case e.file == nil && !e.binned() && e.now.Version == e.Version:
			here++
		case e.file != nil && e.binned() && !e.changed():
			there++
		}
	}
	all := len(r.state.Notes)
	if here > 1 && here*2 > all {
		return fmt.Errorf("%w: %d of %d notes have no file in the folder any more", ErrMany, here, all)
	}
	if there > 1 && there*2 > all {
		return fmt.Errorf("%w: %d of %d notes are not on the site any more", ErrMany, there, all)
	}
	return nil
}

// soft reports an error that belongs to one note, and returns the others, which stop the sync.
func (r *run) soft(name string, err error) error {
	e, ok := errors.AsType[*errs.Error](err)
	if ok && slices.Contains([]errs.Kind{errs.Invalid, errs.TooLarge, errs.NotFound, errs.Conflict}, e.Kind) {
		r.report(Step{Skipped, name, e.Msg})
		return nil
	}
	return err
}

// one brings one note into step.
func (r *run) one(ctx context.Context, e *entry) error {
	f := e.file
	switch {
	case e.waiting:
		r.report(Step{Waiting, e.Path, e.Copy})
		return nil
	case f == nil && e.binned():
		return r.forget(e)
	case f == nil && e.now.Version == e.Version:
		_, err := r.c.Do[struct{}](ctx, "DELETE /api/v1/notes/"+e.ID.String(), nil)
		if err != nil && errs.KindOf(err) != errs.NotFound {
			return err
		}
		r.report(Step{Binned, e.Path, ""})
		return r.forget(e)
	case f != nil && f.bad != "":
		r.report(Step{Skipped, f.Path, f.bad})
		return nil
	case f != nil && e.binned() && !e.changed():
		if err := r.root.Rename(f.Path, r.free(home+"/bin/"+path.Base(f.Path))); err != nil {
			return err
		}
		r.report(Step{Removed, f.Path, ""})
		return r.forget(e)
	case f != nil && e.now == nil:
		// The site has forgotten the note, and the file has something new. So it is a new note.
		f.known = false
		return r.forget(e)
	case f != nil && e.binned():
		if _, err := r.c.Do[note.Note](ctx, "POST /api/v1/notes/"+e.ID.String()+"/restore", nil); err != nil {
			return err
		}
		return r.send(ctx, e)
	case f != nil && e.changed():
		return r.send(ctx, e)
	case f != nil && e.now.Version == e.Version && e.now.Pinned == e.Pinned:
		e.Path = f.Path
		return nil
	}
	n, err := r.get(ctx, e.ID)
	if err != nil {
		return err
	}
	return r.write(e, n, Got)
}

func (r *run) forget(e *entry) error {
	e.gone = true
	delete(r.entries, e.ID)
	delete(r.remote, e.ID)
	err := r.root.Remove(e.text())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// text is the name of the file with the text that both sides had at the last sync.
func (e *entry) text() string { return home + "/text/" + e.ID.String() }

// send brings the changes of a file to the site.
func (r *run) send(ctx context.Context, e *entry) error {
	f, text := e.file, e.file.Body()
	s := note.Save{Version: e.Version, Text: &text}
	if f.title != e.Title {
		s.Title = &f.title
	}
	if f.Pinned != e.Pinned {
		s.Pinned = &f.Pinned
	}
	if hash([]byte(f.Front)) != e.Front {
		s.Front = &f.Front
	}
	route := "PATCH /api/v1/notes/" + e.ID.String()
	n, err := r.c.Do[*note.Note](ctx, route, s)
	joined := false
	if errs.KindOf(err) == errs.Conflict {
		// The site does not keep all old versions, but the text of the last sync is here.
		now, lost := r.get(ctx, e.ID)
		if lost != nil {
			return lost
		}
		if !now.Deleted.IsZero() {
			return err
		}
		both, ok := "", false
		if base, broken := r.root.ReadFile(e.text()); broken == nil {
			both, ok = note.Merge(string(base), now.Text, text)
		}
		if !ok {
			return r.clash(e, now)
		}
		s.Version, s.Text, joined = now.Version, &both, true
		n, err = r.c.Do[*note.Note](ctx, route, s)
	}
	if err != nil {
		return err
	}
	if joined || n.Merged || n.Pinned != f.Pinned || e.now.Version != e.Version || n.Version > e.Version+1 {
		return r.write(e, n, Sent)
	}
	r.report(Step{Sent, f.Path, ""})
	return r.keep(e, n, f)
}

// clash writes the text of the site beside the file.
func (r *run) clash(e *entry, n *note.Note) error {
	f := e.file
	second := page(n, nil)
	second.ID = 0
	name := r.free(strings.TrimSuffix(f.Path, path.Ext(f.Path)) + " (server).md")
	if err := r.put(name, []byte(second.String())); err != nil {
		return err
	}
	if err := r.keep(e, n, f); err != nil {
		return err
	}
	e.Copy, e.Hash = name, ""
	r.report(Step{Conflict, f.Path, name})
	return nil
}

// page makes the file of a note. The other names in the old file stay, and its old title is one of them, so the links of other programs still work.
func page(n *note.Note, old *file) note.File {
	f := note.File{Title: n.Title, ID: n.ID, Created: n.At, Pinned: n.Pinned, Margin: n.Kind == note.Margin, Place: n.Place, Front: n.Front, Text: n.Text}
	if old != nil {
		f.Aliases = old.Aliases
		if old.title != n.Title && !slices.Contains(f.Aliases, old.title) {
			f.Aliases = append(slices.Clone(f.Aliases), old.title)
		}
	}
	return f
}

// write brings a note into the folder, at the place of its file or at a new one.
func (r *run) write(e *entry, n *note.Note, did Action) error {
	name := e.Path
	if f := e.file; f != nil {
		name = f.Path
		if !r.same(f) {
			// The entry stays as it is, so the next sync joins this change too.
			r.report(Step{Skipped, name, "the file changed during the sync. The next sync takes it"})
			return nil
		}
	} else {
		name = r.free(cmp.Or(name, FileName(n.Title, n.Name)+".md"))
		if err := r.root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
	}
	data := []byte(page(n, e.file).String())
	if err := r.put(name, data); err != nil {
		return err
	}
	r.report(Step{did, name, ""})
	return r.keep(e, n, parse(name, data))
}

// same says that a file is still as it was at the start of the sync.
func (r *run) same(f *file) bool {
	b, err := r.root.ReadFile(f.Path)
	return err == nil && hash(b) == f.hash
}

// keep remembers that a file and a note are equal.
func (r *run) keep(e *entry, n *note.Note, f *file) error {
	if r.entries[n.ID] == nil {
		e.ID = n.ID
		r.entries[n.ID] = e
		r.state.Notes = append(r.state.Notes, e)
	}
	e.Path, e.Hash, e.Title, e.Front = f.Path, f.hash, f.title, hash([]byte(f.Front))
	e.Version, e.Pinned = n.Version, n.Pinned
	return r.root.WriteFile(e.text(), []byte(n.Text), 0o644)
}

// free returns a name that no file has. It asks the disk, because one disk has two files "Rank" and "rank" and another one has not.
func (r *run) free(name string) string {
	ending := path.Ext(name)
	base := strings.TrimSuffix(name, ending)
	for i := 2; ; i++ {
		if _, err := r.root.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			return name
		}
		name = base + " " + strconv.Itoa(i) + ending
	}
}

// up sends the files that are not notes yet.
func (r *run) up(ctx context.Context) error {
	days := map[string]id.ID{}
	for _, n := range r.remote {
		if n.Kind == note.Log {
			days[n.Title] = n.ID
		}
	}
	var batch []*file
	size := 0
	for _, name := range r.names() {
		f := r.files[name]
		if f.known {
			continue
		}
		if f.bad != "" {
			r.report(Step{Skipped, name, f.bad})
			continue
		}
		// The folder can have a note already, from an export or from a sync that forgot its state. And there is one page for each day.
		found := id.ID(0)
		for _, i := range []id.ID{f.ID, days[f.title]} {
			if found == 0 && i != 0 && r.remote[i] != nil && r.entries[i] == nil {
				found = i
			}
		}
		if found != 0 {
			if err := r.soft(name, r.meet(ctx, f, found)); err != nil {
				return err
			}
			continue
		}
		info, err := r.root.Stat(name)
		if err != nil {
			return err
		}
		if len(batch) == sendFiles || len(batch) > 0 && size+int(info.Size()) > sendBytes {
			if err := r.add(ctx, batch); err != nil {
				return err
			}
			batch, size = nil, 0
		}
		batch, size = append(batch, f), size+int(info.Size())
	}
	return r.add(ctx, batch)
}

// meet joins a file and a note that no sync has seen together.
func (r *run) meet(ctx context.Context, f *file, i id.ID) error {
	n, err := r.get(ctx, i)
	if err != nil {
		return err
	}
	e := &entry{file: f}
	if n.Title == f.title && n.Text == f.Body() {
		return r.keep(e, n, f)
	}
	return r.clash(e, n)
}

// add makes notes from files. The import keeps everything that a file says: its times, its other names, its place and the lines of other programs.
func (r *run) add(ctx context.Context, batch []*file) error {
	if len(batch) == 0 {
		return nil
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	sent := map[string]*file{}
	for _, f := range batch {
		data, err := r.root.ReadFile(f.Path)
		if err != nil || hash(data) != f.hash {
			r.report(Step{Skipped, f.Path, "the file changed during the sync. The next sync takes it"})
			continue
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.Path, Method: zip.Deflate, Modified: time.Time{}})
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		sent[strings.ReplaceAll(f.Path, `\`, "/")] = f
	}
	if err := z.Close(); err != nil {
		return err
	}
	if len(sent) == 0 {
		return nil
	}
	out, err := r.c.Do[note.Imported](ctx, "POST /api/v1/notes/import", client.Bytes{Kind: "application/zip", Data: b.Bytes()})
	if err != nil {
		return err
	}
	for _, s := range out.Skipped {
		r.report(Step{Skipped, s.Path, s.Problem})
	}
	for _, a := range out.Notes {
		f := sent[a.Path]
		if f == nil {
			continue
		}
		if e := r.entries[a.ID]; e != nil {
			r.report(Step{Skipped, f.Path, "it has the same title and the same text as " + e.Path})
			continue
		}
		delete(r.remote, a.ID)
		if err := r.keep(&entry{}, &note.Note{ID: a.ID, Version: a.Version, Pinned: f.Pinned, Text: f.Body()}, f); err != nil {
			return err
		}
		r.report(Step{Added, f.Path, ""})
	}
	return nil
}

// down brings the notes that have no file yet.
func (r *run) down(ctx context.Context) error {
	var fresh []*note.Note
	for i, n := range r.remote {
		if r.entries[i] == nil {
			fresh = append(fresh, n)
		}
	}
	slices.SortFunc(fresh, func(a, b *note.Note) int { return cmp.Compare(a.ID, b.ID) })
	for _, n := range fresh {
		full, err := r.get(ctx, n.ID)
		if err == nil && !full.Deleted.IsZero() {
			continue
		}
		if err == nil {
			err = r.write(&entry{}, full, Got)
		}
		if err := r.soft(n.Title, err); err != nil {
			return err
		}
	}
	return nil
}

// FileName makes the name of a file from a title, without the ending. All common systems accept it. When nothing is left, it is the other name.
func FileName(title, other string) string {
	clean := strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || strings.ContainsRune(`/\:*?"<>|#^[]`, c) {
			return ' '
		}
		return c
	}, title)
	clean = strings.Join(strings.Fields(clean), " ")
	for len(clean) > 150 {
		_, size := utf8.DecodeLastRuneInString(clean)
		clean = clean[:len(clean)-size]
	}
	clean = strings.Trim(clean, ". ")
	if clean == "" {
		clean = other
	}
	device := strings.ToUpper(clean)
	if i := strings.IndexByte(device, '.'); i > 0 {
		device = device[:i]
	}
	switch {
	case slices.Contains([]string{"CON", "PRN", "AUX", "NUL"}, device),
		len(device) == 4 && (strings.HasPrefix(device, "COM") || strings.HasPrefix(device, "LPT")) && device[3] >= '0' && device[3] <= '9':
		return "_" + clean
	}
	return clean
}
