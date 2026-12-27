package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/tamnd/learn3/account"
)

const userUsage = `learn3 user changes accounts from the computer of the server.

Usage:
  learn3 user add <handle>         add a person, and ask for a password
  learn3 user password <handle>    give a person a new password, and end all sessions, tokens and passkeys
  learn3 user role <handle>        give a person the role of --role
  learn3 user close <handle>       stop an account for the reason of --reason
  learn3 user open <handle>        open an account again

A password comes from the keyboard, or from the first line of the input when the input is not a keyboard.
`

// user does one of the commands of userUsage.
func user(ctx context.Context, args []string, env func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 1 && slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Fprint(stdout, userUsage)
		return nil
	}
	if len(args) < 2 || strings.HasPrefix(args[1], "-") || !slices.Contains([]string{"add", "password", "role", "close", "open"}, args[0]) {
		fmt.Fprint(stderr, userUsage)
		return errUsage
	}
	do, handle := args[0], strings.TrimPrefix(args[1], "@")
	var name, reason string
	var role account.Role
	s, err := settingsFrom("user "+do, args[2:], env, stderr, func(fs *flag.FlagSet) {
		switch do {
		case "add":
			fs.StringVar(&name, "name", handle, "the `name` that others see")
			fs.TextVar(&role, "role", account.Member, "the `role`: member, moderator or owner")
		case "role":
			fs.TextVar(&role, "role", account.Member, "the `role`: member, moderator or owner")
		case "close":
			fs.StringVar(&reason, "reason", "", "the `reason`, which the person sees")
		}
	})
	if err != nil {
		return err
	}
	if do == "close" && reason == "" {
		fmt.Fprintln(stderr, "learn3 user close: give the person a reason with --reason")
		return errUsage
	}
	site, err := open(ctx, s, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer site.Close()
	if err := site.App.Ready(ctx); err != nil {
		return fmt.Errorf("%w. Run learn3 migrate with the same settings", err)
	}
	accounts := site.Accounts
	switch do {
	case "add":
		password, err := askPassword(stdin, stderr)
		if err != nil {
			return err
		}
		if _, err := accounts.Add(ctx, handle, name, password, role); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "@%s has an account and the role %s\n", handle, role)
		return nil
	case "password":
		password, err := askPassword(stdin, stderr)
		if err != nil {
			return err
		}
		if err := accounts.ResetPassword(ctx, handle, password); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "@%s has a new password\n", handle)
		return nil
	}
	person, err := accounts.FindAny(ctx, handle)
	if err != nil {
		return err
	}
	switch do {
	case "role":
		if err := accounts.SetRole(ctx, person, role); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "@%s has the role %s\n", handle, role)
	case "close":
		if err := accounts.Close(ctx, person, reason); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "The account of @%s is closed\n", handle)
	case "open":
		if err := accounts.Close(ctx, person, ""); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "The account of @%s is open\n", handle)
	}
	return nil
}

// askPassword reads a password. A keyboard shows nothing of it, and a person types it two times.
func askPassword(stdin io.Reader, stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		var both [2]string
		for i, text := range []string{"Password: ", "The same password again: "} {
			fmt.Fprint(stderr, text)
			b, err := term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(stderr)
			if err != nil {
				return "", err
			}
			both[i] = string(b)
		}
		if both[0] != both[1] {
			return "", errors.New("the two passwords are different")
		}
		return both[0], nil
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
