// Command learn3 is the server.
//
//	learn3 migrate --data /var/lib/learn3
//	learn3 user add kim --role owner --data /var/lib/learn3
//	learn3 serve --data /var/lib/learn3 --listen 127.0.0.1:4330
//
// A setting comes from the flag, or from the environment, as LEARN3_LISTEN for --listen, or from the default.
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
)

// version is set by the release build.
var version = ""

const usage = `learn3 is a platform for people who learn.

Usage:
  learn3 serve      run the server
  learn3 migrate    bring the database to the state that this version needs
  learn3 user       add a person, or change the password or the role of a person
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
	switch args[0] {
	case "serve", "migrate":
		s, err := settingsFrom(args[0], args[1:], env, stderr)
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		if err != nil {
			return err
		}
		if args[0] == "migrate" {
			return migrate(ctx, s, stdout)
		}
		return serve(ctx, s, stderr)
	case "user":
		err := user(ctx, args[1:], env, stdin, stdout, stderr)
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	case "version", "--version":
		fmt.Fprintln(stdout, "learn3", versionText())
		return nil
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
		return nil
	}
	fmt.Fprintf(stderr, "learn3: there is no command %q\n\n%s", args[0], usage)
	return errUsage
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
