package cli

import (
	"errors"
	"fmt"
	"os"

	"ghwow/internal/client"
	"ghwow/internal/config"
)

func (a *App) cmdInit(args []string) error {
	var dir, prefix, name string
	var force bool
	fs := a.newFlags("init")
	fs.StringVar(&dir, "dir", "", "path to Interface/AddOns")
	fs.StringVar(&prefix, "prefix", "", "name for its prefix (default: taken from the path)")
	fs.StringVar(&name, "name", "", "name for the client (default: taken from the path, e.g. forever)")
	fs.BoolVar(&force, "force", false, "start the config over instead of adding to it")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if dir == "" {
		return usagef("init needs --dir PATH (the client's Interface/AddOns folder)")
	}
	dir = config.ExpandUser(dir)
	cl := &config.Client{Name: name, AddonsDir: dir}
	if cl.Name == "" {
		cl.Name = config.ClientName(dir)
	}
	if prefix == "" {
		prefix = config.PrefixName(dir)
	}
	root, err := a.rootForInit(force)
	if err != nil {
		return err
	}
	if err := config.AddClient(root, prefix, cl); err != nil {
		return err
	}
	if err := client.Forget(a.store(), prefix+"/"+cl.Name, dir); err != nil {
		return err
	}
	if err := config.Save(a.Paths.Config, root); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "wrote %s: prefix %s, client %s\n", a.Paths.Config, prefix, cl.Name)
	return nil
}

// rootForInit is the config to add to: the existing one, or an empty one when there is none or
// --force asks to start over.
func (a *App) rootForInit(force bool) (*config.Root, error) {
	if force {
		return &config.Root{}, nil
	}
	root, err := config.Load(a.Paths.Config)
	if errors.Is(err, config.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return &config.Root{}, nil
	}
	if errors.Is(err, config.ErrEmpty) && root != nil {
		return root, nil
	}
	return root, err
}
