package config

import (
	"fmt"
	"os"
	"strings"
)

// Selector narrows a command to some prefix and/or client (--prefix, --client). Empty = all.
type Selector struct {
	Prefix string
	Client string
}

// SelectorFromEnv reads GHWOW_PREFIX and GHWOW_CLIENT.
func SelectorFromEnv() Selector {
	return Selector{Prefix: os.Getenv("GHWOW_PREFIX"), Client: os.Getenv("GHWOW_CLIENT")}
}

// ClientRef is one client together with the prefix it lives in.
type ClientRef struct {
	Prefix *Prefix
	Client *Client
}

// Key is the name state is filed under: "prefix/client".
func (r ClientRef) Key() string { return r.Prefix.Name + "/" + r.Client.Name }

func (s Selector) prefixOK(p *Prefix) bool {
	return s.Prefix == "" || strings.EqualFold(p.Name, s.Prefix)
}

func (s Selector) clientOK(c *Client) bool {
	return s.Client == "" || strings.EqualFold(c.Name, s.Client)
}

func orStar(s string) string {
	if s == "" {
		return "*"
	}
	return s
}

// Clients returns every client matching the selector (all of them when it is empty).
func (r *Root) Clients(sel Selector) ([]ClientRef, error) {
	var out, have []ClientRef
	for _, p := range r.Prefixes {
		for _, c := range p.Clients {
			ref := ClientRef{p, c}
			have = append(have, ref)
			if sel.prefixOK(p) && sel.clientOK(c) {
				out = append(out, ref)
			}
		}
	}
	if len(out) == 0 {
		keys := make([]string, len(have))
		for i, h := range have {
			keys[i] = h.Key()
		}
		return nil, fmt.Errorf("no client matches --prefix %s --client %s (have: %s)",
			orStar(sel.Prefix), orStar(sel.Client), strings.Join(keys, ", "))
	}
	return out, nil
}

// OneClient is for the commands that work on exactly one client.
func (r *Root) OneClient(sel Selector) (ClientRef, error) {
	refs, err := r.Clients(sel)
	if err != nil {
		return ClientRef{}, err
	}
	if len(refs) > 1 {
		keys := make([]string, len(refs))
		for i, h := range refs {
			keys[i] = h.Key()
		}
		return ClientRef{}, fmt.Errorf("several clients (%s); pass --prefix NAME and/or --client NAME", strings.Join(keys, ", "))
	}
	return refs[0], nil
}

// OnePrefix is for the commands that work on a whole prefix (the Lutris hook, sync).
func (r *Root) OnePrefix(sel Selector) (*Prefix, error) {
	var ps []*Prefix
	names := make([]string, len(r.Prefixes))
	for i, p := range r.Prefixes {
		names[i] = p.Name
		if sel.prefixOK(p) {
			ps = append(ps, p)
		}
	}
	switch {
	case len(ps) == 1:
		return ps[0], nil
	case len(ps) == 0:
		return nil, fmt.Errorf("no prefix named %q", sel.Prefix)
	}
	return nil, fmt.Errorf("several prefixes (%s); pass --prefix NAME", strings.Join(names, ", "))
}
