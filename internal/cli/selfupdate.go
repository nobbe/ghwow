package cli

import (
	"context"
	"fmt"

	"ghwow/internal/selfupdate"
)

// cmdSelfUpdate looks for a newer ghwow and says where to get it. It installs nothing (yet).
func (a *App) cmdSelfUpdate(ctx context.Context, args []string) error {
	fs := a.newFlags("self-update")
	check := fs.Bool("check", false, "only look and tell")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if !*check || len(words) > 0 {
		return usagef("self-update only has --check so far: it tells whether a newer ghwow is out")
	}
	info, err := selfupdate.Check(ctx, a.Source, a.Version)
	if err != nil {
		return err
	}
	switch {
	case info.Newer:
		fmt.Fprintf(a.Out, "ghwow %s is out (this is %s): %s\n", info.Latest, info.Current, info.URL)
	case a.Version == "" || a.Version == "dev":
		fmt.Fprintf(a.Out, "this is a development build (%s); the newest release is %s: %s\n", or(a.Version, "dev"), info.Latest, info.URL)
	default:
		fmt.Fprintf(a.Out, "ghwow %s is the newest release\n", info.Current)
	}
	return nil
}
