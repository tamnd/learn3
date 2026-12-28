package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
)

const packUsage = `learn3 pack works with packs. A pack is one file with the content of a subject.

Usage:
  learn3 pack check <file>      look for mistakes in a pack, or in a folder with the files of a pack
  learn3 pack add <file>        install a pack, so that people read it from now on
  learn3 pack add <address>     get a pack from https://... and install it, with its hash in --sha256
  learn3 pack back <subject>    return to the edition before, as in learn3 pack back math
  learn3 pack list              show the installed editions

The server can run at the same time. Use learn3 pack <command> --help for the settings.
`

// packs does one of the commands of packUsage.
func packs(ctx context.Context, args []string, env func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 1 && slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Fprint(stdout, packUsage)
		return nil
	}
	do := ""
	if len(args) > 0 {
		do, args = args[0], args[1:]
	}
	names, args := splitNames(args)
	want := 1
	if do == "list" {
		want = 0
	}
	help := slices.ContainsFunc(args, func(a string) bool { return a == "--help" || a == "-help" || a == "-h" })
	if !slices.Contains([]string{"check", "add", "back", "list"}, do) || !help && len(names) != want {
		fmt.Fprint(stderr, packUsage)
		return errUsage
	}
	name := strings.Join(names, "")
	if do == "check" {
		return checkPack(ctx, name, args, stdout, stderr)
	}

	var yes bool
	var hash string
	s, err := settingsFrom("pack "+do, args, env, stderr, func(fs *flag.FlagSet) {
		if do != "list" {
			fs.BoolVar(&yes, "yes", false, "do not ask when names are gone")
		}
		if do == "add" {
			fs.StringVar(&hash, "sha256", "", "the `hash` of the file. An address needs it, and for a file you can leave it out")
		}
	})
	if err != nil {
		return err
	}
	remote := strings.HasPrefix(name, "https://") || strings.HasPrefix(name, "http://")
	if hash = strings.ToLower(hash); hash != "" && !sha256Form.MatchString(hash) || remote && hash == "" {
		fmt.Fprintln(stderr, "learn3 pack add: give the SHA-256 of the pack with --sha256, which has 64 characters")
		return errUsage
	}
	site, err := open(ctx, s, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer site.Close()
	if err := ready(ctx, site, "library"); err != nil {
		return err
	}
	if site.Library == nil {
		return errors.New("this site has no library. Add library to the setting features")
	}
	accept := func(c library.Change) bool { return acceptChange(c, yes, stdin, stdout, stderr) }

	switch do {
	case "list":
		return listPacks(ctx, site.Library, stdout)
	case "back":
		c, err := site.Library.Back(ctx, name, accept)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "People read %s %s again\n", c.Subject, c.To)
		return nil
	}
	if remote {
		file, err := download(ctx, name, s.data)
		if err != nil {
			return err
		}
		defer os.Remove(file) //nolint:errcheck // it is a copy, and a rest of it does no damage
		name = file
	}
	if hash != "" {
		if got, err := fileHash(name); err != nil || got != hash {
			return cmp.Or(err, fmt.Errorf("the pack has the hash %s and not %s", got, hash))
		}
	}
	p, err := pack.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = p.Close() }()
	return addPack(ctx, site.Library, p, accept, stdout, stderr)
}

// splitNames takes the names out of the arguments, so a name can be before or after the settings. A setting without "=" has its value in the next argument, but the ones here that are only on or off have none.
func splitNames(args []string) (names, settings []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			names = append(names, a)
			continue
		}
		settings = append(settings, a)
		alone := slices.Contains([]string{"yes", "quiet", "help", "h"}, strings.TrimLeft(a, "-"))
		if !alone && !strings.Contains(a, "=") && i+1 < len(args) {
			i++
			settings = append(settings, args[i])
		}
	}
	return names, settings
}

var sha256Form = regexp.MustCompile(`^[0-9a-f]{64}$`)

func addPack(ctx context.Context, lib *library.Service, p *pack.Pack, accept func(library.Change) bool, stdout, stderr io.Writer) error {
	start, tenth := time.Now(), 0
	fmt.Fprintf(stderr, "Checking %s %s\n", p.Info.Subject, p.Info.Edition)
	a, err := lib.Add(ctx, p, library.AddOptions{Accept: accept, Progress: func(done, all int) {
		if now := done * 10 / max(all, 1); now > tenth {
			tenth = now
			fmt.Fprintf(stderr, "%d0 percent of the files are in the database\n", now)
		}
	}})
	if bad, ok := errors.AsType[*library.BadPack](err); ok {
		for _, x := range bad.Problems {
			fmt.Fprintln(stdout, x)
		}
		return fmt.Errorf("nothing was installed, because the pack has %s", count(len(bad.Problems), "error"))
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "People read %s %s now: %s, %d of them new, in %s\n", a.Subject, a.To, count(a.Files, "file"), a.Files-a.Same, time.Since(start).Round(time.Second/10))
	if len(a.Warnings) > 0 {
		fmt.Fprintf(stdout, "The pack has %s, and learn3 pack check shows them\n", count(len(a.Warnings), "warning"))
	}
	return nil
}

// shownNames is how many names a question shows.
const shownNames = 50

// acceptChange says what an edition changes, and asks when names are gone or when the edition is an older one.
func acceptChange(c library.Change, yes bool, stdin io.Reader, stdout, stderr io.Writer) bool {
	if c.From == "" {
		return true
	}
	fmt.Fprintf(stdout, "%s %s comes in the place of %s: %s, %s, %s\n", c.Subject, c.To, c.From,
		count(c.New, "new name"), count(len(c.Moved), "changed name"), count(len(c.Gone), "name")+" gone")
	for _, g := range c.Gone[:min(len(c.Gone), shownNames)] {
		fmt.Fprintf(stdout, "  %s %s  %s\n", g.Kind, g.Name, g.Title)
	}
	if n := len(c.Gone) - shownNames; n > 0 {
		fmt.Fprintf(stdout, "  and %d more\n", n)
	}
	older := compareEditions(c.To, c.From) < 0
	if yes || len(c.Gone) == 0 && !older {
		return true
	}
	if len(c.Gone) > 0 {
		fmt.Fprintln(stderr, "A post that points to one of these names keeps the title, and there is no page for it. The file redirects.json of a pack can give a new name to an old one.")
	}
	if older {
		fmt.Fprintf(stderr, "The edition %s is older than %s.\n", c.To, c.From)
	}
	fmt.Fprint(stderr, "Go on? [y/N] ")
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	return slices.Contains([]string{"y", "yes"}, strings.ToLower(strings.TrimSpace(line)))
}

// compareEditions compares two editions as 2026.12.27, number by number.
func compareEditions(a, b string) int {
	numbers := func(s string) (list []int) {
		for part := range strings.SplitSeq(s, ".") {
			n, _ := strconv.Atoi(part)
			list = append(list, n)
		}
		return list
	}
	return slices.Compare(numbers(a), numbers(b))
}

func listPacks(ctx context.Context, lib *library.Service, stdout io.Writer) error {
	list, err := lib.Editions(ctx)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(stdout, "There is no pack. Install one with learn3 pack add")
	}
	for _, e := range list {
		state := "for the way back"
		if e.Current {
			state = "people read this one"
		}
		fmt.Fprintf(stdout, "%s %s  %s, %s, %s, %s  %s\n", e.Subject, e.Edition, e.Added.Local().Format("2006-01-02 15:04"),
			count(e.Counts.Volumes, "volume"), count(e.Counts.Sections, "section"), count(e.Counts.Items, "item"), state)
	}
	return nil
}

// download gets a pack into a new file in a folder.
func download(ctx context.Context, address, folder string) (name string, err error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	answer, err := http.DefaultClient.Do(r)
	if err != nil {
		return "", err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answers %s", address, answer.Status)
	}
	f, err := os.CreateTemp(folder, "pack-")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, answer.Body)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", errors.Join(err, os.Remove(f.Name()))
	}
	return f.Name(), nil
}

func fileHash(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func checkPack(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("learn3 pack check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	quiet := flags.Bool("quiet", false, "do not show the warnings")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if flags.NArg() > 0 {
		fmt.Fprint(stderr, packUsage)
		return errUsage
	}

	p, err := pack.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = p.Close() }()
	problems, err := p.Check(ctx)
	if err != nil {
		return err
	}
	bad, warnings := 0, 0
	for _, x := range problems {
		if x.Warning {
			warnings++
		} else {
			bad++
		}
		if !x.Warning || !*quiet {
			fmt.Fprintln(stdout, x)
		}
	}
	n := p.Info.Counts
	fmt.Fprintf(stdout, "%s %s: %d volumes, %d sections, %d items, %d concepts, %d figures, %d errors, %d warnings\n",
		p.Info.Subject, p.Info.Edition, n.Volumes, n.Sections, n.Items, n.Concepts, n.Figures, bad, warnings)
	if bad > 0 {
		return fmt.Errorf("the pack has %d errors", bad)
	}
	return nil
}
