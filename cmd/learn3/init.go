package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/tamnd/learn3/account"
)

// initSite writes the settings file, makes the tables, and gives the first owner an account.
func initSite(ctx context.Context, args []string, env func(string) string, stdin io.Reader, stdout, stderr io.Writer) (err error) {
	var owner string
	s, err := settingsFrom("init", args, env, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&owner, "owner", "", "the user `name` of the first owner, who gets an account")
	})
	if err != nil {
		return err
	}
	if s.found {
		return fmt.Errorf("the file %s is there already, and init does not change it", s.file)
	}
	owner = strings.TrimPrefix(owner, "@")
	password := ""
	if owner != "" {
		if password, err = askPassword(stdin, stderr); err != nil {
			return err
		}
	}
	if dir := filepath.Dir(s.file); dir != "." && !filepath.IsAbs(s.data) {
		// The file has paths from its own folder, and the flag has a path from this one.
		if s.data, err = filepath.Abs(s.data); err != nil {
			return err
		}
	}
	if err := s.flags.Set("data", s.data); err != nil {
		return err
	}

	f, err := os.OpenFile(s.file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(s.file) // so the person can correct the command and run it again
		}
	}()
	if err := errors.Join(s.write(f, true), f.Close()); err != nil {
		return err
	}
	site, err := open(ctx, s, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer site.Close()
	list, err := site.App.Migrate(ctx)
	if err != nil {
		return err
	}
	if owner != "" {
		if _, err := site.Accounts.Add(ctx, owner, owner, password, account.Owner); err != nil {
			return err
		}
	}

	config := ""
	if s.file != settingsFile {
		config = " --config " + s.file
	}
	fmt.Fprintf(stdout, "The settings are in %s, and the data is in %s\n%s ran\n", s.file, s.data, count(len(list), "migration"))
	if owner != "" {
		fmt.Fprintf(stdout, "@%s has an account and the role owner\n", owner)
	} else {
		fmt.Fprintf(stdout, "Add the first owner with: learn3 user add <handle> --role owner%s\n", config)
	}
	fmt.Fprintf(stdout, "Start the server with: learn3 serve%s\n", config)
	return nil
}
