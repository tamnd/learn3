package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
)

// erasedFile has the ids of the people who deleted their accounts. It is not in the database, because an old backup still has these people. The server reads it at each start and deletes them again.
const erasedFile = "erased.txt"

const erasedHead = "# The ids of deleted accounts. After you restore a backup, learn3 deletes them again. Keep this file with the backups.\n"

// gone is one line of the file.
type gone struct {
	Person id.ID
	At     time.Time
}

// erased returns the two places of the file. The one next to the backups goes to another computer with them. The one in the data folder stays when the setting backups changes, and learn3 restore writes it, because that command does not know the setting.
func (s settings) erased() []string {
	list := []string{filepath.Join(s.data, erasedFile)}
	if s.backups != "" {
		list = append(list, filepath.Join(s.in(s.backups), erasedFile))
	}
	return list
}

// addErased puts people into the file at both places.
func (s settings) addErased(more ...gone) error {
	for _, name := range s.erased() {
		if err := addErased(name, more...); err != nil {
			return err
		}
	}
	return nil
}

// readErased reads the file. No file is an empty list.
func readErased(name string) (list []gone, err error) {
	b, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	n := 0
	for line := range strings.Lines(string(b)) {
		n++
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		person, at, _ := strings.Cut(line, " ")
		var g gone
		if g.Person, err = id.Parse(person); err == nil {
			g.At, err = time.Parse(time.RFC3339, at)
		}
		if err != nil {
			return nil, fmt.Errorf("line %d of %s: %w", n, name, err)
		}
		list = append(list, g)
	}
	return list, nil
}

// addErased puts people into the file, each of them one time. It writes a new file and gives it the name of the old one, so a crash leaves one of the two.
func addErased(name string, more ...gone) error {
	list, err := readErased(name)
	if err != nil {
		return err
	}
	old := len(list)
	for _, g := range more {
		if !slices.ContainsFunc(list, func(x gone) bool { return x.Person == g.Person }) {
			list = append(list, g)
		}
	}
	if len(list) == old {
		return nil
	}
	var b strings.Builder
	b.WriteString(erasedHead)
	for _, g := range list {
		fmt.Fprintf(&b, "%s %s\n", g.Person, g.At.UTC().Format(time.RFC3339))
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	temp := name + ".new"
	f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.String())
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(temp, name)
}

// Subscribe writes each person who deleted the account into the file. A new reader begins with the oldest event, so the file has the people of the last 90 days after an update.
func (n nightly) Subscribe(b *event.Bus) {
	b.On("backup", []string{"account.erased"}, func(_ context.Context, e event.Event) error {
		return n.s.addErased(gone{e.Author, e.At})
	})
}

// eraseAgain deletes the people in the file who are in the database, because somebody restored an old backup. The server calls it before it takes requests.
func eraseAgain(ctx context.Context, s settings, site *site, log *slog.Logger) error {
	var list []gone
	for _, name := range s.erased() {
		some, err := readErased(name)
		if err != nil {
			return err
		}
		list = append(list, some...)
	}
	if err := s.addErased(list...); err != nil { // after this both places have all people
		return err
	}
	for some := range slices.Chunk(list, 1000) {
		ids := make([]id.ID, len(some))
		for i, g := range some {
			ids[i] = g.Person
		}
		back, err := site.Accounts.Anybody(ctx, ids)
		if err != nil {
			return err
		}
		for person := range back {
			if err := site.App.Erase(ctx, person); err != nil {
				return err
			}
			log.Info("deleted an account again, which a backup brought back", "person", person)
		}
	}
	return nil
}
