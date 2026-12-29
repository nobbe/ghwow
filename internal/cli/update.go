package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ghwow/internal/client"
	"ghwow/internal/install"
)

func (a *App) cmdUpdate(ctx context.Context, args []string) error {
	var c common
	var force, overwrite bool
	fs := a.newFlags("update")
	c.register(fs)
	fs.BoolVar(&force, "force", false, "reinstall even if up to date")
	fs.BoolVar(&overwrite, "overwrite", false, "replace folders that are in AddOns already without being ghwow's (put there by hand)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	views, err := chooseViews(root, a.selector(c), c.all)
	if err != nil {
		return err
	}
	changed, failed := 0, 0
	for _, v := range views {
		if v.Err != nil {
			fmt.Fprintln(a.Err, v.Err)
			failed++
			continue
		}
		n, f, err := a.updateView(ctx, v, words, len(views) > 1, install.Options{Force: force, Overwrite: overwrite})
		if err != nil {
			return err
		}
		changed, failed = changed+n, failed+f
	}
	fmt.Fprintf(a.Out, "%d updated\n", changed)
	if failed > 0 {
		return fmt.Errorf("%d addon(s) failed", failed)
	}
	return nil
}

// updateView installs what is new in one client. It returns how many addons were changed and how
// many failed; a failure of one addon does not stop the others.
func (a *App) updateView(ctx context.Context, v client.View, names []string, several bool, opt install.Options) (changed, failed int, err error) {
	addons, err := selectAddons(v.Ref.Prefix, names)
	if err != nil {
		return 0, 0, err
	}
	sess, err := a.openSession(v.Ref)
	if err != nil {
		return 0, 0, err
	}
	inst := install.New(a.Source)
	t := install.Target{AddonsDir: v.AddonsDir, Interface: v.Interface, Flavor: v.Flavor, Overwrite: opt.Overwrite}
	lab := label(v.Ref.Prefix.Name, v.Ref.Client.Name, several)
	for _, ad := range addons {
		res, err := inst.Install(ctx, sess, ad, t, opt.Force)
		var ie *install.IncompatibleError
		switch {
		case errors.As(err, &ie):
			fmt.Fprintf(a.Out, "  %s%s: not for this client\n", lab, ad.Repo)
		case err != nil:
			fmt.Fprintf(a.Err, "  %s%s: %v\n", lab, ad.Repo, err)
			failed++
		default:
			a.printResult(lab, res)
			if res.Outcome == install.Updated {
				changed++
			}
		}
	}
	return changed, failed, nil
}

// printResult says what an install did.
func (a *App) printResult(lab string, r install.Result) {
	switch r.Outcome {
	case install.UpToDate:
		fmt.Fprintf(a.Out, "  %s%s: up to date (%s)\n", lab, r.Repo, install.Short(r.From))
	case install.NotForClient:
		fmt.Fprintf(a.Out, "  %s%s: not for this client (%s)\n", lab, r.Repo, install.Short(r.To))
	default:
		extra := ""
		if len(r.Skipped) > 0 {
			extra = fmt.Sprintf("; skipped %d for other clients", len(r.Skipped))
		}
		fmt.Fprintf(a.Out, "  %s%s: %s -> %s  (%s%s)\n", lab, r.Repo, install.Short(r.From), install.Short(r.To), joinNames(r.Folders), extra)
		if len(r.Libs.Fetched) > 0 {
			fmt.Fprintf(a.Out, "      libraries from its .pkgmeta: %s\n", strings.Join(r.Libs.Fetched, ", "))
		}
		if len(r.Libs.Missing) > 0 {
			fmt.Fprintf(a.Out, "      libraries it asks for that ghwow could not fetch (the addon may not work): %s\n", strings.Join(r.Libs.Missing, ", "))
		}
	}
}
