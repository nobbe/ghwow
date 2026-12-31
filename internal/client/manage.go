package client

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ghwow/internal/config"
	"ghwow/internal/state"
	"ghwow/internal/syncer"
)

// Remove takes the client "prefix/name" out of the config. No file of the game or of its addons is
// touched, and the prefix keeps its addon list, here and in the sync. It is noted that the synced
// settings are to win if the client comes back, so that the ones a fresh game writes do not
// replace them. The caller holds the lock.
func Remove(configPath string, store *state.Store, key string) error {
	root, err := config.Load(configPath)
	if err != nil {
		return err
	}
	ref, err := find(root, key)
	if err != nil {
		return err
	}
	p := ref.Prefix
	p.Clients = slices.DeleteFunc(p.Clients, func(c *config.Client) bool { return c == ref.Client })
	if err := syncedSettingsWin(store, p, Detect(ref.Client.AddonsDir).Flavor); err != nil {
		return err
	}
	if len(p.Clients) == 0 {
		setAside(root, p)
	}
	return config.Save(configPath, root)
}

func find(root *config.Root, key string) (config.ClientRef, error) {
	for _, p := range root.Prefixes {
		for _, c := range p.Clients {
			if ref := (config.ClientRef{Prefix: p, Client: c}); strings.EqualFold(ref.Key(), key) {
				return ref, nil
			}
		}
	}
	return config.ClientRef{}, fmt.Errorf("no client %q in the config", key)
}

// syncedSettingsWin notes it for the flavor, unless another client of the prefix has the same one
// and so goes on carrying its settings.
func syncedSettingsWin(store *state.Store, p *config.Prefix, flavor string) error {
	same := func(c *config.Client) bool { return Detect(c.AddonsDir).Flavor == flavor }
	if flavor == "" || slices.ContainsFunc(p.Clients, same) {
		return nil
	}
	return store.SaveSettingsBase(p.SyncKey()+"/"+flavor, map[string]string{syncer.Restore: "1"})
}

// setAside takes a prefix without a client out of the ones that are worked on; one with an addon
// list is kept for later.
func setAside(root *config.Root, p *config.Prefix) {
	root.Prefixes = slices.DeleteFunc(root.Prefixes, func(o *config.Prefix) bool { return o == p })
	if len(p.Addons) > 0 {
		root.Idle = append(root.Idle, p)
	}
}

// Forget drops what is on record as installed for a client that is being added, where the folders
// are not there any more: the game was removed and installed again, and the addons are to be too.
func Forget(store *state.Store, key, addonsDir string) error {
	entries, err := store.Client(key)
	if err != nil {
		return err
	}
	changed := false
	for repo, e := range entries {
		if slices.ContainsFunc(e.Folders, func(f string) bool {
			_, err := os.Stat(filepath.Join(addonsDir, f))
			return os.IsNotExist(err)
		}) {
			delete(entries, repo)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return store.SaveClient(key, entries)
}
