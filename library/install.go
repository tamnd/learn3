package library

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library/pack"
)

// A transaction of an installation is small, because the server writes to the same database at this time.
const (
	batchRows  = 500
	batchBytes = 1 << 20
)

// AddOptions has the questions and the messages of Add. All of them can be nil.
type AddOptions struct {
	// Accept sees what changes for the readers before anything is written. When it returns false, Add stops with ErrStopped.
	Accept func(Change) bool

	// Progress is called now and then with the number of files that are done and the number of all files.
	Progress func(done, all int)
}

// Added is the result of Add.
type Added struct {
	Change
	Warnings []pack.Problem
	Files    int // the number of files of the edition
	Same     int // how many of them the edition before has too
}

// ErrStopped is the error of Add when Accept says no.
var ErrStopped = errs.New(errs.Conflict, "nothing was installed")

// BadPack is the error of Add for a pack with mistakes.
type BadPack struct{ Problems []pack.Problem }

func (e *BadPack) Error() string {
	return fmt.Sprintf("the pack has %d errors, and the first one is %s", len(e.Problems), e.Problems[0])
}

// Add checks a pack, writes it next to the edition that people read, and changes to it in one step. The edition before stays for Back, and older ones go away. An installation that stops in the middle changes nothing for the readers.
func (s *Service) Add(ctx context.Context, p *pack.Pack, opt AddOptions) (Added, error) {
	var out Added
	if len(s.opt.Subjects) > 0 && !slices.Contains(s.opt.Subjects, p.Info.Subject) {
		return out, fmt.Errorf("library: this site has no pages for the subject %s", p.Info.Subject)
	}
	problems, err := p.CheckTexts(ctx)
	if err != nil {
		return out, err
	}
	bad := &BadPack{}
	for _, x := range problems {
		if x.Warning {
			out.Warnings = append(out.Warnings, x)
		} else {
			bad.Problems = append(bad.Problems, x)
		}
	}
	if len(bad.Problems) > 0 {
		return out, bad
	}
	next := target{subject: p.Info.Subject, edition: p.Info.Edition, names: namesOfPack(p), moved: movesOf(p.Moved)}
	if out.Change, err = s.plan(ctx, &next); err != nil {
		return out, err
	}
	if opt.Accept != nil && !opt.Accept(out.Change) {
		return out, ErrStopped
	}
	if next.id, err = s.begin(ctx, p.Info); err != nil {
		return out, err
	}
	err = s.writeItems(ctx, p, next.id)
	if err == nil {
		out.Files, out.Same, err = s.writeFiles(ctx, p, next, opt.Progress)
	}
	if err == nil {
		err = s.change(ctx, next)
	}
	// The rows that nobody needs go away also when the person stops the command. When this does not work, the next Add does it.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer stop()
	if err != nil {
		return out, errors.Join(err, s.remove(ctx, next.id))
	}
	return out, s.clean(ctx, next.subject)
}

// Back returns to the edition before. A second Back returns to the newer one again. Accept is as in AddOptions.
func (s *Service) Back(ctx context.Context, subject string, accept func(Change) bool) (Change, error) {
	next := target{subject: subject, back: true}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		row, err := tx.One[editionRow]("SELECT "+editionColumns+" FROM library_edition WHERE subject = ? AND state = ? ORDER BY id DESC LIMIT 1", subject, before)
		if errs.KindOf(err) == errs.NotFound {
			return errs.New(errs.NotFound, "there is no edition before this one")
		}
		if err != nil {
			return err
		}
		e, err := load(tx, row)
		if err != nil {
			return err
		}
		next.id, next.edition = row.ID, row.Edition
		next.names, err = namesOfEdition(tx, e)
		return err
	})
	if err != nil {
		return Change{}, err
	}
	c, err := s.plan(ctx, &next)
	if err != nil {
		return c, err
	}
	if accept != nil && !accept(c) {
		return c, ErrStopped
	}
	return c, s.change(ctx, next)
}

// target is the edition that people read next.
type target struct {
	id      id.ID
	subject string
	edition string
	names   names
	moved   moves // the new names of the pack, and of all packs before after plan
	back    bool

	// From is the edition that people read now. It is nil for the first one.
	from      *Edition
	fromNames names
}

// plan compares the target with what people read now.
func (s *Service) plan(ctx context.Context, next *target) (c Change, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		all, err := storedMoves(tx, next.subject)
		if err != nil {
			return err
		}
		for n, to := range next.moved {
			all[n] = to
		}
		next.from, err = s.now(tx, next.subject)
		if errs.KindOf(err) == errs.NotFound {
			next.from = nil
			c = Change{New: len(next.names)}
			return nil
		}
		if err != nil {
			return err
		}
		if next.fromNames, err = namesOfEdition(tx, next.from); err != nil {
			return err
		}
		c = compare(next.fromNames, next.names, all, next.from.source())
		c.From = next.from.Info.Edition
		return nil
	})
	c.Subject, c.To = next.subject, next.edition
	return c, err
}

type movedRow struct {
	Kind    NameKind
	Name    string
	NewName string
}

func storedMoves(tx *db.Tx, subject string) (moves, error) {
	out := moves{}
	for r, err := range tx.Rows[movedRow]("SELECT kind, name, new_name FROM library_moved WHERE subject = ?", subject) {
		if err != nil {
			return nil, err
		}
		out[name{r.Kind, r.Name}] = r.NewName
	}
	return out, nil
}

// begin makes the row of a new edition. It removes what an installation left that stopped in the middle.
func (s *Service) begin(ctx context.Context, info pack.Info) (id.ID, error) {
	var old []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		old, err = tx.All[id.ID]("SELECT id FROM library_edition WHERE subject = ? AND state = ?", info.Subject, unfinished)
		return err
	})
	for _, i := range old {
		if err == nil {
			err = s.remove(ctx, i)
		}
	}
	if err != nil {
		return 0, err
	}
	i := s.opt.IDs.Next()
	return i, s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO library_edition ("+editionColumns+") VALUES (?, ?, ?, ?, ?)", i, info.Subject, info.Edition, unfinished, s.opt.Now())
		return err
	})
}

func (s *Service) writeItems(ctx context.Context, p *pack.Pack, edition id.ID) error {
	formal := map[string][]pack.Lean{}
	for _, l := range p.Lean {
		formal[l.Label] = append(formal[l.Label], l)
	}
	place := 0
	for batch := range slices.Chunk(p.Items, batchRows) {
		err := s.db.Write(ctx, func(tx *db.Tx) error {
			for n, i := range batch {
				data, err := json.Marshal(Item{i, formal[i.Label]}, json.Deterministic(true))
				if err != nil {
					return err
				}
				if _, err := tx.Exec("INSERT INTO library_item (edition, label, section, place, data) VALUES (?, ?, ?, ?, ?)", edition, i.Label, i.Section, place+n, string(data)); err != nil {
					return err
				}
				for to, trains := range uses(p, i) {
					if _, err := tx.Exec("INSERT INTO library_use (edition, name, label, trains) VALUES (?, ?, ?, ?)", edition, to, i.Label, trains); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		place += len(batch)
	}
	return nil
}

// uses returns what an item names, and whether it is an exercise for it. An exercise that does not say what it trains is one for each concept that it names.
func uses(p *pack.Pack, i pack.Item) map[string]bool {
	guess := len(i.Concepts) == 0 && p.Info.Kinds[i.Kind].Is == pack.Exercise
	out := map[string]bool{}
	for _, to := range i.Uses {
		out[to] = guess && strings.HasPrefix(to, conceptPrefix)
	}
	for _, c := range i.Concepts {
		out[conceptPrefix+c] = true
	}
	return out
}

const conceptPrefix = "concept:"

// A source is one file of a pack that the edition keeps.
type source struct {
	name string
	text bool // the reader shows it, so it becomes HTML
	may  bool // it can be absent
}

func sources(p *pack.Pack) ([]source, error) {
	var list []source
	for _, t := range tables {
		list = append(list, source{name: t, may: true}) // the check has found that the necessary ones are there
	}
	for _, sec := range p.Sections {
		list = append(list, source{name: pack.SectionFile(p.Source(), sec.Path), text: true})
		for lang := range sec.State {
			list = append(list, source{name: pack.SectionFile(lang, sec.Path), text: true})
		}
	}
	for _, i := range p.Items {
		for _, kind := range i.Answers {
			for _, lang := range p.Info.Languages {
				list = append(list, source{name: pack.AnswerFile(lang, i.Label, kind), text: true, may: lang != p.Source()})
			}
		}
	}
	figures, err := p.Figures()
	for _, f := range figures {
		list = append(list, source{name: f})
	}
	return list, err
}

// stored is a file that is ready for the database. Data is nil when the database has it already.
type stored struct {
	name, hash string
	data       []byte
}

// figureHash is the hash of a figure, which is in its name. So the reader finds a figure without an edition.
func figureHash(name string) string { return name }

func (s *Service) prepare(p *pack.Pack, f source, known map[string]bool) (stored, error) {
	b, err := p.File(f.name)
	if f.may && errors.Is(err, fs.ErrNotExist) {
		return stored{}, nil
	}
	if err != nil {
		return stored{}, err
	}
	out := stored{name: f.name}
	switch {
	case strings.HasPrefix(f.name, "figures/"):
		out.hash = figureHash(f.name)
	default:
		h := sha256.New()
		if f.text {
			fmt.Fprintf(h, "%s %s\n", renderer, p.Info.Subject)
		}
		h.Write(b)
		out.hash = hex.EncodeToString(h.Sum(nil)[:16])
	}
	if known[out.hash] {
		return out, nil
	}
	if f.text {
		b = []byte(render(s.opt.Math, p.Info.Subject, string(b)))
	}
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	_, err = w.Write(b)
	err = errors.Join(err, w.Close())
	out.data = z.Bytes()
	return out, err
}

// writeFiles makes the files with all processors and writes them with one. A file that the edition before has too is not made again.
func (s *Service) writeFiles(ctx context.Context, p *pack.Pack, next target, progress func(done, all int)) (n, same int, err error) {
	list, err := sources(p)
	if err != nil {
		return 0, 0, err
	}
	known := map[string]bool{}
	if next.from != nil {
		err := s.db.Read(ctx, func(tx *db.Tx) error {
			for hash, err := range tx.Rows[string]("SELECT hash FROM library_file WHERE edition = ?", next.from.ID) {
				if err != nil {
					return err
				}
				known[hash] = true
			}
			return nil
		})
		if err != nil {
			return 0, 0, err
		}
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	work, ready := make(chan source), make(chan stored, 16)
	go func() {
		defer close(work)
		for _, f := range list {
			select {
			case work <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for f := range work {
				out, err := s.prepare(p, f, known)
				if err != nil {
					cancel(fmt.Errorf("%s: %w", f.name, err))
					return
				}
				select {
				case ready <- out:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	go func() { wg.Wait(); close(ready) }()

	done, size := 0, 0
	var batch []stored
	write := func() error {
		err := s.db.Write(ctx, func(tx *db.Tx) error {
			for _, f := range batch {
				if f.data != nil {
					if _, err := tx.Exec("INSERT INTO library_data (hash, data) VALUES (?, ?) ON CONFLICT (hash) DO NOTHING", f.hash, f.data); err != nil {
						return err
					}
				}
				if _, err := tx.Exec("INSERT INTO library_file (edition, name, hash) VALUES (?, ?, ?)", next.id, f.name, f.hash); err != nil {
					return err
				}
			}
			return nil
		})
		batch, size = batch[:0], 0
		if progress != nil && err == nil {
			progress(done, len(list))
		}
		return err
	}
	for f := range ready {
		done++
		if f.name == "" {
			continue
		}
		n++
		if f.data == nil {
			same++
		}
		batch, size = append(batch, f), size+len(f.data)
		if len(batch) >= batchRows || size >= batchBytes {
			if err := write(); err != nil {
				cancel(err)
				break
			}
		}
	}
	if err := context.Cause(ctx); err != nil {
		return 0, 0, err
	}
	return n, same, write()
}

// change makes the target the edition that people read.
func (s *Service) change(ctx context.Context, next target) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if next.back {
			next.moved = nil // the older edition has no news
		}
		now, err := tx.All[id.ID]("SELECT id FROM library_edition WHERE subject = ? AND state = ?", next.subject, current)
		if err != nil {
			return err
		}
		if len(now) > 0 != (next.from != nil) || len(now) > 0 && now[0] != next.from.ID {
			return errs.New(errs.Conflict, "another pack was installed at the same time, so try again")
		}
		// Another installation can remove a text that this one wanted to share.
		lost, err := tx.One[int]("SELECT COUNT(*) FROM library_file f WHERE f.edition = ? AND NOT EXISTS (SELECT 1 FROM library_data d WHERE d.hash = f.hash)", next.id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE library_edition SET state = ? WHERE subject = ? AND state = ?", before, next.subject, current); err != nil {
			return err
		}
		n, err := tx.Exec("UPDATE library_edition SET state = ? WHERE id = ?", current, next.id)
		if err != nil {
			return err
		}
		if n == 0 || lost > 0 {
			return errs.New(errs.Conflict, "another pack was installed at the same time, so try again")
		}
		for old, to := range next.moved {
			if _, err := tx.Exec("INSERT INTO library_moved (subject, kind, name, new_name) VALUES (?, ?, ?, ?) ON CONFLICT (subject, kind, name) DO UPDATE SET new_name = excluded.new_name", next.subject, string(old.kind), old.name, to); err != nil {
				return err
			}
		}
		return storeGone(tx, next)
	})
}

// storeGone keeps the titles of the names that are gone, and forgets the ones that are there again.
func storeGone(tx *db.Tx, next target) error {
	if next.from == nil {
		return nil
	}
	all, err := storedMoves(tx, next.subject)
	if err != nil {
		return err
	}
	there := func(n name) bool { _, ok := next.names[n]; return ok }
	for n, title := range next.fromNames {
		if _, ok := all.follow(n, there); ok {
			continue
		}
		b, err := json.Marshal(title, json.Deterministic(true))
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO library_gone (subject, kind, name, title, edition) VALUES (?, ?, ?, ?, ?) ON CONFLICT (subject, kind, name) DO UPDATE SET title = excluded.title, edition = excluded.edition",
			next.subject, string(n.kind), n.name, string(b), next.from.Info.Edition); err != nil {
			return err
		}
	}
	type row struct {
		Kind NameKind
		Name string
	}
	old, err := tx.All[row]("SELECT kind, name FROM library_gone WHERE subject = ?", next.subject)
	if err != nil {
		return err
	}
	for _, r := range old {
		if there(name{r.Kind, r.Name}) {
			if _, err := tx.Exec("DELETE FROM library_gone WHERE subject = ? AND kind = ? AND name = ?", next.subject, string(r.Kind), r.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// clean removes the editions that are older than the one before, and then the texts that no edition has.
func (s *Service) clean(ctx context.Context, subject string) error {
	var old []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		old, err = tx.All[id.ID]("SELECT id FROM library_edition WHERE subject = ? AND state = ? ORDER BY id DESC", subject, before)
		return err
	})
	if err != nil || len(old) < 2 {
		return err
	}
	for _, i := range old[1:] {
		if err := s.remove(ctx, i); err != nil {
			return err
		}
	}
	return nil
}

// remove deletes an edition that nobody reads, in small steps, and the texts that only this edition had.
func (s *Service) remove(ctx context.Context, edition id.ID) error {
	var hashes []string
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		// The answer to the last write can get lost, and then the edition is the current one and has to stay.
		state, err := tx.One[int]("SELECT state FROM library_edition WHERE id = ?", edition)
		if err != nil {
			return err
		}
		if state == current {
			return errs.New(errs.Conflict, "people read this edition")
		}
		hashes, err = tx.All[string]("SELECT DISTINCT hash FROM library_file WHERE edition = ?", edition)
		return err
	})
	if errs.KindOf(err) == errs.NotFound {
		return nil // somebody else removed it
	}
	if err != nil {
		return err
	}
	for table, key := range map[string]string{"library_file": "name", "library_item": "label", "library_use": "name"} {
		for {
			var n int64
			err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
				n, err = tx.Exec("DELETE FROM "+table+" WHERE edition = ? AND "+key+" IN (SELECT "+key+" FROM "+table+" WHERE edition = ? LIMIT ?)", edition, edition, 4*batchRows)
				return err
			})
			if err != nil {
				return err
			}
			if n == 0 {
				break
			}
		}
	}
	for some := range slices.Chunk(hashes, batchRows) {
		err := s.db.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("DELETE FROM library_data WHERE hash {{in texts}} AND NOT EXISTS (SELECT 1 FROM library_file f WHERE f.hash = library_data.hash)", db.List(some))
			return err
		})
		if err != nil {
			return err
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM library_edition WHERE id = ? AND state <> ?", edition, current)
		return err
	})
}
