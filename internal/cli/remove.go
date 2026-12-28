package cli

import (
	"context"
	"errors"
	"fmt"

	"ghwow/internal/config"
	"ghwow/internal/install"
)

func asIncompatible(err error, target **install.IncompatibleError) bool {
	return errors.As(err, target)
}

func (a *App) cmdRemove(_ context.Context, args []string) error {
	var c common
	fs := a.newFlags("remove")
	c.register(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usagef("remove takes the name of one addon")
	}
	if c.client != "" {
		return usagef("the addon list belongs to the whole prefix, so remove cannot be limited to one client; use --prefix NAME (and --all if it has several clients)")
	}
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	p, err := root.OnePrefix(a.selector(c))
	if err != nil {
		return usagef("%v", err)
	}
	i, err := p.FindAddon(words[0])
	if err != nil {
		return err
	}
	if len(p.Clients) > 1 && !c.all {
		return usagef("prefix %s has %d clients (%s) and removing takes the addon off the list they share and uninstalls it from all of them; pass --all to do that", p.Name, len(p.Clients), clientNames(p))
	}
	repo := p.Addons[i].Repo
	for _, cl := range p.Clients {
		ref := config.ClientRef{Prefix: p, Client: cl}
		sess, err := a.openSession(ref)
		if err != nil {
			return err
		}
		if err := sess.Remove(cl.AddonsDir, repo); err != nil {
			return fmt.Errorf("%s: %w", ref.Key(), err)
		}
	}
	p.RemoveAddon(i)
	if err := config.Save(a.Paths.Config, root); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "removed %s\n", repo)
	return nil
}
