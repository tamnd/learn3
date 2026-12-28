package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
)

// reindex is the command that empties the index of the search. The job of the server makes it again, so the server can run at the same time.
func reindex(ctx context.Context, args []string, env func(string) string, stdout, stderr io.Writer) error {
	s, err := settingsFrom("reindex", args, env, stderr)
	if err != nil {
		return err
	}
	site, err := open(ctx, s, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer site.Close()
	if err := ready(ctx, site, "search"); err != nil {
		return err
	}
	if site.Search == nil {
		return errors.New("this site has no search. Add search to the setting features")
	}
	if err := site.Search.Reset(ctx); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "The index is empty. The server makes it again, and it starts in one minute or less. Until the end, the search finds only a part of the texts.")
	return nil
}
