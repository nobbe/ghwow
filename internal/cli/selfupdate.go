package cli

import (
	"context"
	"errors"
	"fmt"
	"runtime"

	"ghwow/internal/selfupdate"
)

// cmdSelfUpdate looks for a newer ghwow and, unless --check, installs it over this one.
func (a *App) cmdSelfUpdate(ctx context.Context, args []string) error {
	fs := a.newFlags("self-update")
	check := fs.Bool("check", false, "only look and tell")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) > 0 {
		return usagef("self-update takes no names, only --check")
	}
	if *check {
		return a.selfCheck(ctx)
	}
	if !selfupdate.IsRelease(a.Version) || a.SelfPath == "" {
		return errors.New("this is not a release build, so it is not upgraded (see `ghwow self-update --check`)")
	}
	info, err := selfupdate.Upgrade(ctx, a.Source, a.Version, runtime.GOOS, runtime.GOARCH, a.SelfPath)
	if errors.Is(err, selfupdate.ErrUpToDate) {
		fmt.Fprintf(a.Out, "ghwow %s is the newest release\n", info.Current)
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "ghwow upgraded from %s to %s: %s\nstart ghwow again to use it (the checksum of the download was checked)\n", info.Current, info.Latest, a.SelfPath)
	return nil
}

func (a *App) selfCheck(ctx context.Context) error {
	info, err := selfupdate.Check(ctx, a.Source, a.Version)
	if err != nil {
		return err
	}
	switch {
	case info.Newer:
		fmt.Fprintf(a.Out, "ghwow %s is out (this is %s): %s\nupgrade with: ghwow self-update\n", info.Latest, info.Current, info.URL)
	case !selfupdate.IsRelease(a.Version):
		fmt.Fprintf(a.Out, "this is a development build (%s); the newest release is %s: %s\n", or(a.Version, "dev"), info.Latest, info.URL)
	default:
		fmt.Fprintf(a.Out, "ghwow %s is the newest release\n", info.Current)
	}
	return nil
}
