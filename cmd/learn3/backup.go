package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db/sqlite"
	"github.com/tamnd/learn3/job"
)

// A backup is a zip file with the database, the settings without secrets, and the names of the pictures. The pictures are next to it in the folder "files", under the hash of their content. All backups share that folder, so a picture is there only once.
const (
	partAbout    = "backup.json"
	partDatabase = "learn3.db"
	partSettings = settingsFile

	backupFormat = 1
	workFolder   = "new-" // the start of the name of a folder for files that are not complete
)

// about is the file backup.json.
type about struct {
	Format   int       `json:"format"`
	At       time.Time `json:"at"`
	Version  string    `json:"version"`  // of learn3
	Database string    `json:"database"` // sqlite, or postgres when the database is not in the backup
	Pictures []string  `json:"pictures"`
	Damaged  []string  `json:"damaged,omitempty"` // pictures of the site that are not in the backup, because their content has changed on the disk
}

// backup is the command that writes a backup now.
func backup(ctx context.Context, args []string, env func(string) string, stdout, stderr io.Writer) error {
	var check bool
	s, err := settingsFrom("backup", args, env, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&check, "verify", false, "read the new backup again and check the database and each picture")
	})
	if err != nil {
		return err
	}
	if s.backups == "" {
		fmt.Fprintln(stderr, "learn3 backup: say where the backup goes with --backups")
		return errUsage
	}
	if !exists(s.data) {
		return fmt.Errorf("there is no data folder %s", s.data)
	}
	files, err := blob.NewFolder(s.in(pictures))
	if err != nil {
		return err
	}
	defer files.Close()
	name, a, err := s.writeBackup(ctx, files)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s has %s and %s\n", name, a.what(), count(len(a.Pictures), "picture"))
	if a.Database != "sqlite" {
		fmt.Fprintln(stdout, "Use pg_dump for the database")
	}
	if len(a.Damaged) > 0 {
		fmt.Fprintf(stderr, "The backup leaves out %s with damage, the first is %s\n", count(len(a.Damaged), "picture"), a.Damaged[0])
	}
	if check {
		if err := verify(ctx, name); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The backup is complete")
	}
	return nil
}

func (a about) what() string {
	if a.Database == "sqlite" {
		return "the database"
	}
	return "no database"
}

// nightly is the feature that writes a backup each night.
type nightly struct {
	s     settings
	files *blob.Folder
	log   *slog.Logger
}

func (nightly) Name() string { return "backup" }

func (n nightly) Jobs() []job.Job {
	if n.s.backups == "" {
		return nil
	}
	return []job.Job{{Name: "backup.night", When: job.Daily(2, 40), Limit: 6 * time.Hour, Run: func(ctx context.Context) error {
		name, a, err := n.s.writeBackup(ctx, n.files)
		if err != nil {
			return err
		}
		n.log.Info("backup is ready", "file", name, "pictures", len(a.Pictures), "damaged", len(a.Damaged))
		return cleanBackups(ctx, n.s.in(n.s.backups), time.Now())
	}}}
}

// writeBackup makes one backup and returns its file. The server can run at the same time.
func (s settings) writeBackup(ctx context.Context, from *blob.Folder) (name string, a about, err error) {
	dir := s.in(s.backups)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", a, err
	}
	addr, database := s.address()
	if err := room(dir, database); err != nil {
		return "", a, err
	}
	work, err := os.MkdirTemp(dir, workFolder)
	if err != nil {
		return "", a, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()

	// The database is first. A picture that comes after it is only one more file, and a picture that a person deletes stays on the disk for a day.
	a = about{Format: backupFormat, At: time.Now().UTC().Truncate(time.Second), Version: versionText(), Database: "postgres"}
	copied := ""
	if database != "" {
		a.Database, copied = "sqlite", filepath.Join(work, partDatabase)
		if err := sqlite.Backup(ctx, addr, copied); err != nil {
			return "", a, err
		}
		if err := sqlite.Check(ctx, copied); err != nil {
			return "", a, err
		}
	}
	if a.Pictures, a.Damaged, err = copyPictures(ctx, dir, from); err != nil {
		return "", a, err
	}

	temp := filepath.Join(work, "backup.zip")
	if err := s.zip(temp, copied, a); err != nil {
		return "", a, err
	}
	name = filepath.Join(dir, backupName(a.At))
	if exists(name) {
		return "", a, fmt.Errorf("the backup %s is there already", name)
	}
	return name, a, os.Rename(temp, name)
}

// room returns an error when the disk has no place for two more copies of the database, one as it is and one in the zip file.
func room(dir, database string) error {
	if database == "" {
		return nil
	}
	i, err := os.Stat(database)
	if err != nil {
		return err
	}
	need := 2*uint64(i.Size()) + 64<<20
	if free, _, ok := disk(dir); ok && free < need {
		return fmt.Errorf("the disk of %s has %d MB free, and a backup needs %d MB", dir, free>>20, need>>20)
	}
	return nil
}

// copyPictures brings the new pictures into the folder of the backups. It returns the names of all pictures of the site, and the names of those that are damaged.
func copyPictures(ctx context.Context, dir string, from *blob.Folder) (good, damaged []string, err error) {
	to, err := blob.NewFolder(filepath.Join(dir, pictures))
	if err != nil {
		return nil, nil, err
	}
	defer to.Close()
	list, err := backupsIn(dir)
	if err != nil {
		return nil, nil, err
	}
	// The clean-up can delete a picture that no backup has. Such a picture is copied again, because then it has a new time and stays.
	safe, err := namesIn(dir, list)
	if err != nil {
		return nil, nil, err
	}
	names, err := from.Names(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		if safe[name] {
			if f, err := to.Open(ctx, name); err == nil {
				f.Close()
				good = append(good, name)
				continue
			}
		}
		same, err := copyPicture(ctx, name, from, to)
		switch {
		case errors.Is(err, fs.ErrNotExist): // the server deleted it after we read the names
		case err != nil:
			return nil, nil, err
		case same:
			good = append(good, name)
		default:
			damaged = append(damaged, name)
		}
	}
	return good, damaged, nil
}

// copyPicture says whether the content is still the one of the name.
func copyPicture(ctx context.Context, name string, from, to *blob.Folder) (same bool, err error) {
	f, err := from.Open(ctx, name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	info, err := to.Put(ctx, f)
	return info.Name == name, err
}

func (s settings) zip(name, database string, a about) (err error) {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	z := zip.NewWriter(f)
	part := func(name string, write func(io.Writer) error) {
		if err != nil {
			return
		}
		var w io.Writer
		if w, err = z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: a.At}); err == nil {
			err = write(w)
		}
	}
	part(partAbout, func(w io.Writer) error { return json.MarshalWrite(w, a) })
	part(partSettings, func(w io.Writer) error { return s.write(w, false) })
	if database != "" {
		part(partDatabase, func(w io.Writer) error {
			r, err := os.Open(database)
			if err != nil {
				return err
			}
			defer r.Close()
			_, err = io.Copy(w, r)
			return err
		})
	}
	if err != nil {
		return err
	}
	return errors.Join(z.Close(), f.Sync())
}

// readAbout opens a backup. The caller closes it.
func readAbout(name string) (z *zip.ReadCloser, a about, err error) {
	if z, err = zip.OpenReader(name); err != nil {
		return nil, a, fmt.Errorf("the backup %s: %w", name, err)
	}
	defer func() {
		if err != nil {
			z.Close()
			z, err = nil, fmt.Errorf("the backup %s: %w", name, err)
		}
	}()
	f, err := z.Open(partAbout)
	if err != nil {
		return z, a, err
	}
	defer f.Close()
	if err := json.UnmarshalRead(f, &a); err != nil {
		return z, a, err
	}
	if a.Format != backupFormat {
		return z, a, fmt.Errorf("it has the format %d, and this version of learn3 reads the format %d", a.Format, backupFormat)
	}
	return z, a, nil
}

// extract writes the database of a backup to a new file and checks it.
func extract(ctx context.Context, z *zip.ReadCloser, to string) error {
	r, err := z.Open(partDatabase)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if err = errors.Join(err, w.Sync(), w.Close()); err != nil {
		return err
	}
	return sqlite.Check(ctx, to)
}

// verify reads everything that a restore needs.
func verify(ctx context.Context, name string) (err error) {
	z, a, err := readAbout(name)
	if err != nil {
		return err
	}
	defer z.Close()
	dir := filepath.Dir(name)
	if a.Database == "sqlite" {
		work, err := os.MkdirTemp(dir, workFolder)
		if err != nil {
			return err
		}
		err = extract(ctx, z, filepath.Join(work, partDatabase))
		if err := errors.Join(err, os.RemoveAll(work)); err != nil {
			return err
		}
	}
	return readPictures(ctx, dir, a, func(r io.Reader) (string, error) {
		h := sha256.New()
		_, err := io.Copy(h, r)
		return hex.EncodeToString(h.Sum(nil)), err
	})
}

// readPictures gives each picture of a backup to a function, which returns the hash of the content. At the end it returns one error for all pictures that are not there or are damaged.
func readPictures(ctx context.Context, dir string, a about, use func(io.Reader) (string, error)) error {
	if len(a.Pictures) == 0 {
		return nil
	}
	from, err := blob.NewFolder(filepath.Join(dir, pictures))
	if err != nil {
		return err
	}
	defer from.Close()
	var bad []string
	for _, name := range a.Pictures {
		f, err := from.Open(ctx, name)
		if errors.Is(err, fs.ErrNotExist) {
			bad = append(bad, name)
			continue
		}
		if err != nil {
			return err
		}
		got, err := use(f)
		f.Close()
		if err != nil {
			return err
		}
		if got != name {
			bad = append(bad, name)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("%d of %s cannot come from the folder %s, because the file is damaged or not there. The first is %s", len(bad), count(len(a.Pictures), "picture"), filepath.Join(dir, pictures), bad[0])
	}
	return nil
}

const restoreUsage = `learn3 restore brings a backup into a data folder without a database.

Usage:
  learn3 restore <file> --data <folder>

The pictures come from the folder "files" next to the file. The people who deleted their accounts come from the file "erased.txt" next to it, and the server deletes them again when it starts.
`

// restore is the command that brings a backup into an empty data folder.
func restore(ctx context.Context, args []string, env func(string) string, stdout, stderr io.Writer) error {
	if len(args) > 0 && slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Fprint(stdout, restoreUsage)
		return nil
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fmt.Fprint(stderr, restoreUsage)
		return errUsage
	}
	name := args[0]
	s, err := settingsFrom("restore", args[1:], env, stderr)
	if err != nil {
		return err
	}
	z, a, err := readAbout(name)
	if err != nil {
		return err
	}
	defer z.Close()
	left, err := readErased(filepath.Join(filepath.Dir(name), erasedFile))
	if err != nil {
		return err
	}
	_, database := s.address()
	if a.Database == "sqlite" {
		if database == "" {
			return errors.New("the backup has an SQLite database, and --database is not one")
		}
		// An old log of SQLite next to the new database would damage it.
		for _, f := range []string{database, database + "-wal", database + "-shm"} {
			if exists(f) {
				return fmt.Errorf("there is a database already: %s. Restore into another folder, or move this one away", f)
			}
		}
	}
	if err := os.MkdirAll(s.data, 0o700); err != nil {
		return err
	}
	if err := s.addErased(left...); err != nil {
		return err
	}
	if a.Database == "sqlite" {
		temp := database + ".new"
		if err := extract(ctx, z, temp); err != nil {
			return errors.Join(err, os.Remove(temp))
		}
		if err := os.Rename(temp, database); err != nil {
			return err
		}
	}
	files, err := blob.NewFolder(s.in(pictures))
	if err != nil {
		return err
	}
	defer files.Close()
	missing := readPictures(ctx, filepath.Dir(name), a, func(r io.Reader) (string, error) {
		info, err := files.Put(ctx, r)
		return info.Name, err
	})
	if missing != nil {
		return fmt.Errorf("%s is back, but %w", a.what(), missing)
	}
	fmt.Fprintf(stdout, "%s has %s and %s from %s, of version %s\n", s.data, a.what(), count(len(a.Pictures), "picture"), a.At.Format("2006-01-02 15:04 UTC"), a.Version)
	if a.Database != "sqlite" {
		fmt.Fprintln(stdout, "Use pg_restore for the database")
	}
	if len(left) > 0 {
		fmt.Fprintf(stdout, "The server reads %s when it starts, and deletes again the accounts in it that the backup brings back\n", filepath.Join(s.data, erasedFile))
	}
	fmt.Fprintf(stdout, "The old settings are in the file %s of the backup. Run learn3 migrate before you start the server\n", partSettings)
	return nil
}

// backupsIn returns the names of the backups in a folder, with the newest first.
func backupsIn(dir string) (list []string, err error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	for _, f := range files {
		if _, ok := backupTime(f.Name()); ok && f.Type().IsRegular() {
			list = append(list, f.Name())
		}
	}
	slices.Sort(list)
	slices.Reverse(list)
	return list, err
}

// backupName returns the name of a backup, as learn3-20261227-024000.zip with the time in UTC.
func backupName(t time.Time) string { return "learn3-" + t.UTC().Format(nameTime) + ".zip" }

const nameTime = "20060102-150405"

func backupTime(name string) (time.Time, bool) {
	t, err := time.Parse(nameTime, strings.TrimSuffix(strings.TrimPrefix(name, "learn3-"), ".zip"))
	return t, err == nil && backupName(t) == name
}

// namesIn returns the pictures that some backups need.
func namesIn(dir string, list []string) (map[string]bool, error) {
	names := map[string]bool{}
	for _, name := range list {
		z, a, err := readAbout(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		z.Close()
		for _, p := range a.Pictures {
			names[p] = true
		}
	}
	return names, nil
}

// keep returns the backups to keep: all of the last two days, the newest of each of the last 7 days that have one, and the newest of each of the last 4 weeks that have one. The list has the newest first.
func keep(list []string, now time.Time) map[string]bool {
	out, days, weeks := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, name := range list {
		t, _ := backupTime(name)
		if now.Sub(t) < 48*time.Hour {
			out[name] = true
		}
		if day := t.Format(time.DateOnly); !days[day] && len(days) < 7 {
			days[day], out[name] = true, true
		}
		year, n := t.ISOWeek()
		if week := fmt.Sprint(year, n); !weeks[week] && len(weeks) < 4 {
			weeks[week], out[name] = true, true
		}
	}
	return out
}

// cleanBackups deletes the old backups, the pictures that only they had, and what a backup that stopped has left.
func cleanBackups(ctx context.Context, dir string, now time.Time) error {
	list, err := backupsIn(dir)
	if err != nil {
		return err
	}
	stay := keep(list, now)
	for _, name := range list {
		if !stay[name] {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	names, err := namesIn(dir, slices.DeleteFunc(list, func(name string) bool { return !stay[name] }))
	if err != nil {
		return err
	}
	files, err := blob.NewFolder(filepath.Join(dir, pictures))
	if err != nil {
		return err
	}
	defer files.Close()
	day := now.Add(-24 * time.Hour)
	if _, err := files.Clean(ctx, day, func([]string) (map[string]bool, error) { return names, nil }); err != nil {
		return err
	}
	rest, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range rest {
		if i, err := f.Info(); err == nil && f.IsDir() && strings.HasPrefix(f.Name(), workFolder) && i.ModTime().Before(day) {
			if err := os.RemoveAll(filepath.Join(dir, f.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
