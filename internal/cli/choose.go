package cli

import (
	"fmt"
	"strings"

	"ghwow/internal/client"
	"ghwow/internal/config"
)

// readViews returns every client the selector matches, for the commands that only read.
func readViews(root *config.Root, sel config.Selector) ([]client.View, error) {
	return client.ResolveAll(root, sel)
}

func keys(refs []config.ClientRef) string {
	k := make([]string, len(refs))
	for i, r := range refs {
		k[i] = r.Key()
	}
	return strings.Join(k, ", ")
}

// chooseRefs picks the clients a command that changes things is to work on: the one that matches,
// or all that match if all is set. Several matches without --all is an error, never a guess.
func chooseRefs(root *config.Root, sel config.Selector, all bool) ([]config.ClientRef, error) {
	refs, err := root.Clients(sel)
	if err != nil {
		return nil, err
	}
	if len(refs) > 1 && !all {
		return nil, usagef("several clients (%s); choose one with --client NAME (and --prefix NAME), or use --all for every one", keys(refs))
	}
	return refs, nil
}

// chooseViews is chooseRefs with the clients resolved.
func chooseViews(root *config.Root, sel config.Selector, all bool) ([]client.View, error) {
	refs, err := chooseRefs(root, sel, all)
	if err != nil {
		return nil, err
	}
	views := make([]client.View, len(refs))
	for i, r := range refs {
		views[i] = client.Resolve(r)
	}
	return views, nil
}

// prefixClients is what add and remove work on: one prefix (its addon list is shared by its
// clients) and the clients of it that were chosen.
func prefixClients(root *config.Root, sel config.Selector, all bool) (*config.Prefix, []config.ClientRef, error) {
	p, err := root.OnePrefix(sel)
	if err != nil {
		return nil, nil, usagef("%v (an addon belongs to one prefix's list)", err)
	}
	refs, err := chooseRefs(root, config.Selector{Prefix: p.Name, Client: sel.Client}, all)
	if err != nil {
		return nil, nil, err
	}
	return p, refs, nil
}

func clientNames(p *config.Prefix) string {
	n := make([]string, len(p.Clients))
	for i, c := range p.Clients {
		n[i] = c.Name
	}
	return fmt.Sprint(strings.Join(n, ", "))
}
