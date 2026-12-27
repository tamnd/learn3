package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Set has the migrations of one feature. The files are 0001_name.sql, 0002_name.sql and so on, in the root of FS or in its folder "migrations". A file 0003_name.postgres.sql is for one database only.
type Set struct {
	Feature string
	FS      fs.FS
}

type migration struct {
	version int
	name    string
	text    string
	hash    string
}

// Applied is a migration that ran.
type Applied struct {
	Feature string
	Version int
	Name    string
}

// Migrate runs the migrations that did not run yet, set by set, and returns them. Each file has its own transaction.
//
// A file that ran must not change later. Migrate returns an error when its hash is different.
func (d *DB) Migrate(ctx context.Context, sets ...Set) ([]Applied, error) {
	err := d.Write(ctx, func(tx *Tx) error {
		if err := d.dialect.LockMigrations(ctx, tx.tx); err != nil {
			return err
		}
		_, err := tx.Exec(d.dialect.Schema(`CREATE TABLE IF NOT EXISTS migration (
			feature TEXT NOT NULL,
			version {{int}} NOT NULL,
			name    TEXT NOT NULL,
			hash    TEXT NOT NULL,
			at      {{int}} NOT NULL,
			PRIMARY KEY (feature, version)
		) {{strict}}`))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("db: migrate: %w", err)
	}
	var done []Applied
	for _, s := range sets {
		list, err := load(s.FS, d.dialect.Name())
		if err != nil {
			return done, fmt.Errorf("db: migrations of %s: %w", s.Feature, err)
		}
		for _, m := range list {
			ran, err := d.migrateOne(ctx, s.Feature, m)
			if err != nil {
				return done, fmt.Errorf("db: migration %s/%s: %w", s.Feature, m.name, err)
			}
			if ran {
				done = append(done, Applied{s.Feature, m.version, m.name})
			}
		}
	}
	return done, nil
}

func (d *DB) migrateOne(ctx context.Context, feature string, m migration) (ran bool, err error) {
	err = d.Write(ctx, func(tx *Tx) error {
		ran = false
		if err := d.dialect.LockMigrations(ctx, tx.tx); err != nil {
			return err
		}
		old, err := tx.All[string]("SELECT hash FROM migration WHERE feature = ? AND version = ?", feature, m.version)
		if err != nil {
			return err
		}
		if len(old) > 0 {
			if old[0] != m.hash {
				return fmt.Errorf("the file changed after it ran")
			}
			return nil
		}
		if _, err := tx.tx.ExecContext(ctx, d.dialect.Schema(m.text)); err != nil {
			return d.dialect.Translate(err)
		}
		ran = true
		_, err = tx.Exec("INSERT INTO migration (feature, version, name, hash, at) VALUES (?, ?, ?, ?, ?)", feature, m.version, m.name, m.hash, time.Now())
		return err
	})
	return ran, err
}

// Pending returns the migrations that did not run yet.
func (d *DB) Pending(ctx context.Context, sets ...Set) ([]Applied, error) {
	type row struct {
		Feature string
		Version int
	}
	var out []Applied
	err := d.Read(ctx, func(tx *Tx) error {
		out = nil
		rows, err := tx.All[row]("SELECT feature, version FROM migration")
		if err != nil {
			return err
		}
		for _, s := range sets {
			list, err := load(s.FS, d.dialect.Name())
			if err != nil {
				return err
			}
			for _, m := range list {
				if !slices.Contains(rows, row{s.Feature, m.version}) {
					out = append(out, Applied{s.Feature, m.version, m.name})
				}
			}
		}
		return nil
	})
	return out, err
}

func load(fsys fs.FS, dialect string) ([]migration, error) {
	files, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		if files, err = fs.Glob(fsys, "migrations/*.sql"); err != nil {
			return nil, err
		}
	}
	var list []migration
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".sql")
		if ext := path.Ext(name); ext != "" {
			if ext != "."+dialect {
				continue
			}
			name = strings.TrimSuffix(name, ext)
		}
		num, _, _ := strings.Cut(name, "_")
		v, err := strconv.Atoi(num)
		if err != nil || v < 1 {
			return nil, fmt.Errorf("the file %s does not start with a number", f)
		}
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		h := sha256.Sum256(b)
		list = append(list, migration{v, name, string(b), hex.EncodeToString(h[:8])})
	}
	slices.SortFunc(list, func(a, b migration) int { return a.version - b.version })
	for i, m := range list {
		if m.version != i+1 {
			return nil, fmt.Errorf("the file %s should have the number %04d", m.name, i+1)
		}
	}
	return list, nil
}
