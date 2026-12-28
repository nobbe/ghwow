package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/lock"
	"ghwow/internal/syncer"
)

// Settings are what the window's settings dialog shows and changes.
type Settings struct {
	Sync string // where the addon lists are synced to; "" when no sync is set up
	// SyncSettings says that the addons' own settings (SavedVariables) are synced too.
	SyncSettings bool
	// AutoUpdate says that the window installs the updates it finds when it opens.
	AutoUpdate bool
	// UpdateOnLaunch says that the addons are updated when Battle.net or the game starts.
	UpdateOnLaunch bool
	// VersionCheck says that ghwow looks once a day for a newer ghwow and tells.
	VersionCheck bool
	// Accounts are the clients that have several account folders: the sync of the addons' settings
	// needs to be told which one to use.
	Accounts []AccountChoice
}

// AccountChoice is a client with several account folders, and the one it uses (""  if none is
// chosen yet, and the settings are not synced until one is).
type AccountChoice struct {
	Client  string // the key of the client, like "default/forever"
	Folders []string
	Chosen  string
}

// accounts reads which clients have to choose an account folder.
func accounts(root *config.Root) []AccountChoice {
	refs, err := root.Clients(config.Selector{})
	if err != nil {
		return nil
	}
	var out []AccountChoice
	for _, r := range refs {
		v := client.Resolve(r)
		if v.Err != nil {
			continue
		}
		if dirs := syncer.AccountFolders(wtfOf(v.AddonsDir)); len(dirs) > 1 {
			out = append(out, AccountChoice{Client: r.Key(), Folders: dirs, Chosen: r.Client.Account})
		}
	}
	return out
}

// wtfOf is the WTF folder of the client whose AddOns folder this is.
func wtfOf(addonsDir string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(addonsDir)), "WTF")
}

// SetAccount chooses the account folder whose settings the sync takes for a client. It must be one
// that is there.
func (s *Service) SetAccount(key, name string) error {
	unlock, err := lock.Take(context.Background(), filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return err
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return err
	}
	v := client.Resolve(ref)
	if v.Err != nil {
		return v.Err
	}
	if !slices.Contains(syncer.AccountFolders(wtfOf(v.AddonsDir)), name) || !config.ValidAccount(name) {
		return fmt.Errorf("%s has no account folder %q", key, name)
	}
	ref.Client.Account = name
	return config.Save(s.Paths.Config, root)
}

// Settings reads the settings.
func (s *Service) Settings() (Settings, error) {
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return Settings{}, err
	}
	sync := root.Sync.Repo
	if sync == "" {
		sync = root.Sync.Dir
	}
	p := s.loadPrefs()
	return Settings{Sync: sync, SyncSettings: root.Sync.SyncsSettings(), AutoUpdate: p.AutoUpdate, UpdateOnLaunch: p.UpdatesOnLaunch(), VersionCheck: !p.NoVersionCheck, Accounts: accounts(root)}, nil
}

// errNoSync is what turning on the sync of settings says when there is no sync.
var errNoSync = errors.New("no sync is set up: run `ghwow sync setup --repo owner/name` first")

// SetSyncSettings turns the sync of the addons' own settings on or off. It only changes the
// config; the next sync does what it says.
func (s *Service) SetSyncSettings(on bool) error {
	unlock, err := lock.Take(context.Background(), filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return err
	}
	if root.Sync.IsZero() {
		return errNoSync
	}
	root.Sync.Settings = &on
	return config.Save(s.Paths.Config, root)
}

// SetAutoUpdate says whether the window installs the updates it finds when it opens.
func (s *Service) SetAutoUpdate(on bool) error {
	p := s.loadPrefs()
	p.AutoUpdate = on
	return s.savePrefs(p)
}

// SetUpdateOnLaunch says whether the addons are updated when Battle.net or the game starts.
func (s *Service) SetUpdateOnLaunch(on bool) error {
	p := s.loadPrefs()
	p.SkipLaunchUpdate = !on
	return s.savePrefs(p)
}
