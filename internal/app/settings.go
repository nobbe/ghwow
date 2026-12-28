package app

import (
	"context"
	"errors"
	"path/filepath"

	"ghwow/internal/config"
	"ghwow/internal/lock"
)

// Settings are what the window's settings dialog shows and changes.
type Settings struct {
	Config string // the config file
	State  string // the folder of the state
	Sync   string // where the addon lists are synced to; "" when no sync is set up
	// SyncSettings says that the addons' own settings (SavedVariables) are synced too.
	SyncSettings bool
	// AutoUpdate says that the window installs the updates it finds when it opens.
	AutoUpdate bool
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
	return Settings{Config: s.Paths.Config, State: filepath.Dir(s.Paths.State), Sync: sync,
		SyncSettings: root.Sync.SyncsSettings(), AutoUpdate: s.loadPrefs().AutoUpdate}, nil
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
