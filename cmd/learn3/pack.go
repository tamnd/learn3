package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/tamnd/learn3/library/pack"
)

const packUsage = `learn3 pack works with packs. A pack is one file with the content of a subject.

Usage:
  learn3 pack check <file>    look for mistakes in a pack, or in a folder with the files of a pack

Flags of check:
  --quiet    do not show the warnings
`

// packs does one of the commands of packUsage.
func packs(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("learn3 pack check", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	quiet := flags.Bool("quiet", false, "")
	do := ""
	if len(args) > 0 {
		do, args = args[0], args[1:]
	}
	if do == "help" || do == "--help" || do == "-h" {
		fmt.Fprint(stdout, packUsage)
		return nil
	}
	err := flags.Parse(args)
	name := flags.Arg(0)
	if err == nil && flags.NArg() > 1 {
		// The flags can also be after the name of the file.
		err = flags.Parse(flags.Args()[1:])
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, packUsage)
		return nil
	}
	if err != nil || do != "check" || name == "" || flags.NArg() > 0 && flags.Arg(0) != name {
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
