package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/tamnd/learn3/review/reviewterm"
)

const reviewUsage = `learn3 review shows your cards in the terminal.

Usage:
  learn3 review --site https://learn.example.org

Make an API token with study:read and study:write in the settings of your account, and put it in LEARN3_TOKEN or in the file of --token-file. The address of the site can be in LEARN3_SITE.

Settings:
`

// cards shows the cards of a person, from the API of a site.
func cards(ctx context.Context, args []string, env func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("learn3 review", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, reviewUsage)
		fs.PrintDefaults()
	}
	site := fs.String("site", env("LEARN3_SITE"), "the `address` of the site, as https://learn.example.org")
	tokenFile := fs.String("token-file", "", "a `file` with the API token. Without it, the token is in LEARN3_TOKEN")
	more := fs.Bool("more", false, "go on after the minutes of the day are over")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return errUsage
	}
	c, err := connect("learn3 review", *site, *tokenFile, env, stderr)
	if err != nil {
		return err
	}
	return refused(reviewterm.Run(ctx, c, stdin, stdout, reviewterm.Options{Width: width(stdout), More: *more}))
}

// width returns the length of the lines for a terminal. Long lines are hard to read, so it is at most 80.
func width(out io.Writer) int {
	if f, ok := out.(*os.File); ok {
		if n, _, err := term.GetSize(int(f.Fd())); err == nil && n > 0 {
			return min(n, 80)
		}
	}
	return 80
}
