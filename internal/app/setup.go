package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/discover"
	"ghwow/internal/lock"
	"ghwow/internal/state"
)

// FoundClient is a WoW client that was found on this computer.
type FoundClient = discover.Found

// NeedsSetup says whether there is nothing to work on yet: no config, or one without a client.
func (s *Service) NeedsSetup() bool {
	_, err := config.Load(s.Paths.Config)
	return errors.Is(err, config.ErrNotFound) || errors.Is(err, os.ErrNotExist) || errors.Is(err, config.ErrEmpty)
}

// FindClients looks for installed clients where the game and its launchers keep them.
func (s *Service) FindClients() []FoundClient { return discover.Find(systemEnv()) }

// systemEnv is what the search looks at (tests replace it, so that a game running on the
// computer that runs the tests is not found).
var systemEnv = discover.SystemEnv

// addonsDirOf turns what a person points at (the AddOns folder, the Interface folder above it, or
// the client's own folder such as _retail_) into the AddOns folder.
func addonsDirOf(p string) string {
	p = filepath.Clean(config.ExpandUser(strings.TrimSpace(p)))
	switch base := filepath.Base(p); {
	case strings.EqualFold(base, "AddOns"):
		return p
	case strings.EqualFold(base, "Interface"):
		return filepath.Join(p, "AddOns")
	case strings.HasPrefix(base, "_") && strings.HasSuffix(base, "_"):
		return filepath.Join(p, "Interface", "AddOns")
	}
	return p
}

// AddClients puts the clients with these AddOns folders in the config (making it if there is none).
// A folder has to be inside a client's own folder (_retail_ and the like) that exists: that is how
// a wrong path is told from a right one. The AddOns folder is made if the game has not yet.
func (s *Service) AddClients(dirs []string) error {
	unlock, err := lock.Take(context.Background(), filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := config.Load(s.Paths.Config)
	if errors.Is(err, config.ErrNotFound) || errors.Is(err, os.ErrNotExist) || errors.Is(err, config.ErrEmpty) {
		if root == nil {
			root = &config.Root{Sync: config.SyncOf(s.Paths.Config)}
		}
		err = nil
	}
	if err != nil {
		return err
	}
	for _, d := range dirs {
		dir := addonsDirOf(d)
		clientDir := filepath.Dir(filepath.Dir(dir))
		if st, err := os.Stat(clientDir); err != nil || !st.IsDir() || !strings.EqualFold(filepath.Base(dir), "AddOns") {
			return fmt.Errorf("%s is not a WoW client folder: expected something like .../World of Warcraft/_retail_/Interface/AddOns", d)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		cl := &config.Client{Name: config.ClientName(dir), AddonsDir: dir}
		if err := config.AddClient(root, config.PrefixName(dir), cl); err != nil {
			return err
		}
	}
	return s.saveAdded(root, dirs)
}

// RemoveClient takes a client out of the config (see client.Remove).
func (s *Service) RemoveClient(key string) error {
	unlock, err := lock.Take(context.Background(), filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return err
	}
	defer unlock()
	return client.Remove(s.Paths.Config, state.New(s.Paths.State), key)
}

// saveAdded writes the config with the clients added to it. What is on record as installed for one
// that was there before, and whose folders are gone, is forgotten first, so that it is installed again.
func (s *Service) saveAdded(root *config.Root, dirs []string) error {
	for _, d := range dirs {
		dir := addonsDirOf(d)
		key := config.PrefixName(dir) + "/" + config.ClientName(dir)
		if err := client.Forget(state.New(s.Paths.State), key, dir); err != nil {
			return err
		}
	}
	return config.Save(s.Paths.Config, root)
}
