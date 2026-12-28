// Command learn3 is the server.
//
//	learn3 init --owner kim --data /var/lib/learn3
//	learn3 serve
//
// A setting comes from the flag, as --listen, or from the environment, as LEARN3_LISTEN, or from the file learn3.toml, or from the default.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	_ "time/tzdata" // the cards need the time zones of people, and a small image has no files with them
)

// version is set by the release build.
var version = ""

const usage = `learn3 is a platform for people who learn.

Usage:
  learn3 init       write the settings file, make the tables and add the first owner
  learn3 serve      run the server
  learn3 migrate    bring the database to the state that this version needs
  learn3 user       add a person, or change the password or the role of a person
  learn3 backup     write a backup of the database and the pictures
  learn3 restore    bring a backup into an empty data folder
  learn3 doctor     look for problems, and say how to correct them
  learn3 reindex    empty the index of the search, so that the server makes it again
  learn3 pack       install the content of a subject, or check a file with it
  learn3 note       keep a folder of Markdown files and your notes on a site equal
  learn3 review     go through your cards in the terminal
  learn3 version    show the version

Use learn3 <command> --help for the settings of a command.
`

// errUsage is an error in the command line. Its text is on the screen already.
var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	switch {
	case err == nil:
	case errors.Is(err, errUsage):
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "learn3:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, env func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return errUsage
	}
	var err error
	switch command, rest := args[0], args[1:]; command {
	case "init":
		err = initSite(ctx, rest, env, stdin, stdout, stderr)
	case "serve":
		err = serve(ctx, rest, env, stderr)
	case "migrate":
		err = migrate(ctx, rest, env, stdout, stderr)
	case "user":
		err = user(ctx, rest, env, stdin, stdout, stderr)
	case "backup":
		err = backup(ctx, rest, env, stdout, stderr)
	case "restore":
		err = restore(ctx, rest, env, stdout, stderr)
	case "doctor":
		err = doctor(ctx, rest, env, stdout, stderr)
	case "reindex":
		err = reindex(ctx, rest, env, stdout, stderr)
	case "pack":
		err = packs(ctx, rest, env, stdin, stdout, stderr)
	case "note":
		err = notes(ctx, rest, env, stdout, stderr)
	case "review":
		err = cards(ctx, rest, env, stdin, stdout, stderr)
	case "version", "--version":
		fmt.Fprintln(stdout, "learn3", versionText())
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
	default:
		fmt.Fprintf(stderr, "learn3: there is no command %q\n\n%s", command, usage)
		return errUsage
	}
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

// versionText returns the version of the release, or the one that "go install" wrote into the binary.
func versionText() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}
