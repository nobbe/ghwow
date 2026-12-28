package cli

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/install"
)

// selectAddons are the addons of the prefix named on the command line, or all of them.
func selectAddons(p *config.Prefix, names []string) ([]config.Addon, error) {
	if len(names) == 0 {
		return p.Addons, nil
	}
	var out []config.Addon
	for _, n := range names {
		i, err := p.FindAddon(n)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Addons[i])
	}
	return out, nil
}

type checked struct {
	addon  config.Addon
	status install.Status
	err    error
}

func (a *App) cmdCheck(ctx context.Context, args []string) error {
	var c common
	var showAll bool
	fs := a.newFlags("check")
	c.register(fs)
	fs.BoolVar(&showAll, "up-to-date", false, "also list addons that are up to date")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	views, err := readViews(root, a.selector(c))
	if err != nil {
		return err
	}
	failed := 0
	for _, v := range views {
		if v.Err != nil {
			fmt.Fprintln(a.Out, v.Err)
			continue
		}
		if len(views) > 1 {
			fmt.Fprintf(a.Out, "%sinterface %d\n", label(v.Ref.Prefix.Name, v.Ref.Client.Name, true), v.Interface)
		}
		n, err := a.checkView(ctx, v, words, showAll)
		if err != nil {
			return err
		}
		failed += n
	}
	if failed > 0 {
		return fmt.Errorf("%d addon(s) could not be checked", failed)
	}
	return nil
}

// checkView prints what is new for one client and returns how many addons could not be checked.
func (a *App) checkView(ctx context.Context, v client.View, names []string, showAll bool) (int, error) {
	addons, err := selectAddons(v.Ref.Prefix, names)
	if err != nil {
		return 0, err
	}
	sess, err := a.openSession(v.Ref)
	if err != nil {
		return 0, err
	}
	inst := install.New(a.Source)
	results := make([]checked, len(addons))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, ad := range addons {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			st, err := inst.Check(ctx, sess, ad)
			results[i] = checked{ad, st, err}
		}()
	}
	wg.Wait()
	updates, errs := 0, 0
	for _, r := range results {
		switch {
		case r.err != nil:
			errs++
			first, _, _ := strings.Cut(r.err.Error(), "\n")
			fmt.Fprintf(a.Out, "  %s: ERROR %s\n", r.addon.Repo, first)
		case r.status.UpToDate():
			if showAll {
				fmt.Fprintf(a.Out, "  %s: up to date (%s)\n", r.addon.Repo, install.Short(r.status.Installed))
			}
		default:
			updates++
			a.printUpdate(ctx, r)
		}
	}
	switch {
	case updates > 0:
		fmt.Fprintf(a.Out, "%d update(s) available - run: ghwow update\n", updates)
	case errs == 0:
		fmt.Fprintf(a.Out, "all %d addon(s) up to date\n", len(addons))
	}
	return errs, nil
}

// printUpdate shows one addon that has a newer version, with the last commits when it follows a branch.
func (a *App) printUpdate(ctx context.Context, r checked) {
	fmt.Fprintf(a.Out, "  %s: %s -> %s\n", r.addon.Repo, install.Short(r.status.Installed), install.Short(r.status.Latest))
	if r.addon.Mode != "main" || r.status.Installed == "" {
		return
	}
	commits, err := a.Source.Compare(ctx, r.addon.Repo, r.status.Installed, r.status.Latest)
	if err != nil {
		return // the list of changes is a courtesy
	}
	if len(commits) > 10 {
		commits = commits[len(commits)-10:]
	}
	for _, c := range commits {
		msg := c.Message
		if len(msg) > 90 {
			msg = msg[:90]
		}
		fmt.Fprintf(a.Out, "      %.7s %s\n", c.SHA, msg)
	}
}
