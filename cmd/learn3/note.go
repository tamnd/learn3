package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/tamnd/learn3/client"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/note/notesync"
)

const noteUsage = `learn3 note works with your notes from your own computer.

Usage:
  learn3 note sync [folder]     make a folder of Markdown files and your notes on a site equal

The first sync needs the address of the site in --site. Make an API token with notes:read and notes:write in the settings of your account, and put it in LEARN3_TOKEN or in the file of --token-file.
`

// notes does one of the commands of noteUsage.
func notes(ctx context.Context, args []string, env func(string) string, stdout, stderr io.Writer) error {
	if len(args) == 1 && slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Fprint(stdout, noteUsage)
		return nil
	}
	if len(args) == 0 || args[0] != "sync" {
		fmt.Fprint(stderr, noteUsage)
		return errUsage
	}
	folders, args := splitNames(args[1:])
	if len(folders) > 1 {
		fmt.Fprint(stderr, noteUsage)
		return errUsage
	}
	fs := flag.NewFlagSet("learn3 note sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	site := fs.String("site", env("LEARN3_SITE"), "the `address` of the site, as https://learn.example.org. After the first sync the folder knows it")
	tokenFile := fs.String("token-file", "", "a `file` with the API token. Without it, the token is in LEARN3_TOKEN")
	yes := fs.Bool("yes", false, "go on when more than half of the notes would be deleted")
	quiet := fs.Bool("quiet", false, "show only what needs you")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	folder, err := os.OpenRoot(cmp.Or(strings.Join(folders, ""), "."))
	if err != nil {
		return err
	}
	defer folder.Close() //nolint:errcheck // nothing is written through it at the end
	if *site == "" {
		if *site, err = notesync.Site(folder); err != nil {
			return err
		}
	}
	c, err := connect("learn3 note sync", *site, *tokenFile, env, stderr)
	if err != nil {
		return err
	}
	did := map[notesync.Action]int{}
	err = notesync.Sync(ctx, c, folder, notesync.Options{Yes: *yes, Report: func(s notesync.Step) {
		did[s.Do]++
		switch s.Do {
		case notesync.Conflict:
			fmt.Fprintf(stdout, "conflict  %s\n          The text of the site is in %q. Put the text that you want in the first file, and delete the second one.\n", s.Path, s.Why)
		case notesync.Waiting:
			fmt.Fprintf(stdout, "waiting   %s\n          Delete %q when the first file has the text that you want.\n", s.Path, s.Why)
		case notesync.Skipped:
			fmt.Fprintf(stdout, "skipped   %s\n          %s.\n", s.Path, s.Why)
		default:
			if !*quiet {
				fmt.Fprintf(stdout, "%-9s %s\n", s.Do, s.Path)
			}
		}
	}})
	if errors.Is(err, notesync.ErrMany) {
		return fmt.Errorf("%w. If this is right, use --yes", err)
	}
	if err != nil {
		return refused(err)
	}
	if len(did) == 0 && !*quiet {
		fmt.Fprintln(stdout, "The folder and the site are equal already")
	}
	return nil
}

// connect returns a client for a site, with the token from LEARN3_TOKEN or from a file.
func connect(command, site, tokenFile string, env func(string) string, stderr io.Writer) (*client.Client, error) {
	if site == "" {
		fmt.Fprintln(stderr, command+": give the address of the site with --site")
		return nil, errUsage
	}
	token := env("LEARN3_TOKEN")
	if tokenFile != "" {
		b, err := os.ReadFile(tokenFile)
		if err != nil {
			return nil, err
		}
		token = string(b)
	}
	if token = strings.TrimSpace(token); token == "" {
		fmt.Fprintln(stderr, command+": put an API token in LEARN3_TOKEN, or give its file with --token-file")
		return nil, errUsage
	}
	return client.New(site, token)
}

// refused says what to do when a site does not take the token.
func refused(err error) error {
	if errs.KindOf(err) == errs.SignIn {
		return fmt.Errorf("the site does not know this token. Make a new one in the settings of your account: %w", err)
	}
	return err
}
