package config

import (
	"fmt"
	"strings"
)

// AddClient puts cl in the prefix of that name, making the prefix if there is none.
func AddClient(root *Root, prefix string, cl *Client) error {
	for _, p := range root.Prefixes {
		if !strings.EqualFold(p.Name, prefix) {
			continue
		}
		for _, c := range p.Clients {
			if c.AddonsDir == cl.AddonsDir {
				return fmt.Errorf("%s is already configured in prefix %q", cl.AddonsDir, prefix)
			}
			if strings.EqualFold(c.Name, cl.Name) {
				return fmt.Errorf("prefix %q already has a client named %q (init: pass --name)", prefix, cl.Name)
			}
		}
		p.Clients = append(p.Clients, cl)
		return nil
	}
	for i, p := range root.Idle {
		if strings.EqualFold(p.Name, prefix) {
			p.Clients = []*Client{cl}
			root.Idle = append(root.Idle[:i], root.Idle[i+1:]...)
			root.Prefixes = append(root.Prefixes, p)
			return nil
		}
	}
	root.Prefixes = append(root.Prefixes, &Prefix{Name: prefix, Clients: []*Client{cl}})
	return nil
}
