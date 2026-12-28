package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ghwow/internal/watch"
)

// watchOptions are what a watching run passes on to the prelaunch and postexit it starts.
type watchOptions struct {
	every     time.Duration
	pre, post []string
}

func defaultWatch() watchOptions {
	t := []string{"--timeout", "60"}
	return watchOptions{every: 5 * time.Second, pre: t, post: t}
}

// cmdWatch watches in the foreground until it is stopped (Ctrl+C).
func (a *App) cmdWatch(ctx context.Context, args []string) error {
	var c common
	var timeout float64
	var releasesOnly bool
	every := 5 * time.Second
	fs := a.newFlags("watch")
	c.register(fs)
	fs.Float64Var(&timeout, "timeout", 60, "give each update or upload this many seconds")
	fs.BoolVar(&releasesOnly, "releases-only", false, "skip addons installed from a branch (main)")
	fs.DurationVar(&every, "interval", every, "how often to look for Battle.net and the game")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if every < time.Second {
		return usagef("--interval must be at least 1s")
	}
	o := watchOptions{every: every}
	o.post = []string{"--timeout", fmt.Sprint(timeout)}
	o.pre = o.post
	for _, f := range [][2]string{{"--prefix", c.prefix}, {"--client", c.client}} {
		if f[1] != "" {
			o.pre, o.post = append(o.pre, f[0], f[1]), append(o.post, f[0], f[1])
		}
	}
	if c.all {
		o.pre, o.post = append(o.pre, "--all"), append(o.post, "--all")
	}
	if releasesOnly {
		o.pre = append(o.pre, "--releases-only")
	}
	fmt.Fprintf(a.Out, "Watching for Battle.net and WoW (every %s). Press Ctrl+C to stop.\n", every)
	return a.watching(ctx, o, func(s string) { fmt.Fprintln(a.Out, s) })
}

// Watch watches, quietly, until ctx ends: it is what runs behind the window.
func (a *App) Watch(ctx context.Context) error { return a.watching(ctx, defaultWatch(), nil) }

func (a *App) watching(ctx context.Context, o watchOptions, say func(string)) error {
	if a.Procs == nil {
		return errors.New("watching is not supported on this system")
	}
	w := &watch.Watcher{
		Procs: a.Procs, Every: o.every, Say: say,
		Before: func(ctx context.Context) { _ = a.cmdPrelaunch(ctx, o.pre) },
		After:  func(ctx context.Context) { _ = a.cmdPostexit(ctx, o.post) },
	}
	return w.Run(ctx)
}
