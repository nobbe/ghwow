package app

import (
	"ghwow/internal/config"
	"ghwow/internal/install"
)

// Verify compares the files of the addons of a client (only those installed by ghwow, and only the
// ones in their folders: SavedVariables are elsewhere) with what the installs recorded. It changes
// nothing. repos limits it to some addons.
func (s *Service) Verify(key string, repos ...string) ([]install.Verified, error) {
	t, err := s.target(key)
	if err != nil {
		return nil, err
	}
	addons := t.view.Ref.Prefix.Addons
	if len(repos) > 0 {
		want := map[string]bool{}
		for _, r := range repos {
			want[r] = true
		}
		var some []config.Addon
		for _, a := range addons {
			if want[a.Repo] {
				some = append(some, a)
			}
		}
		addons = some
	}
	return t.sess.VerifyAddons(t.view.AddonsDir, addons), nil
}
