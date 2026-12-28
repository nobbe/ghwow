// Package config reads and writes ghwow's config file (addons.toml): the prefixes (a Wine/Proton
// prefix, i.e. one Battle.net install), the WoW clients inside each, the addon list each prefix
// shares, and the optional Lutris hook and sync settings.
package config

import (
	"fmt"
	"strings"
)

// Root is the whole config file.
type Root struct {
	Sync     Sync
	Prefixes []*Prefix
}

// Sync says where the addon lists are kept: a GitHub repo (owner/name) or a plain folder.
type Sync struct {
	Repo     string
	Dir      string
	Branch   string
	ClientID string
	// Settings says whether the addons' saved settings (SavedVariables) are synced too. Nil means
	// yes: that is what makes the sync worth having.
	Settings *bool
}

// SyncsSettings says whether SavedVariables are synced.
func (s Sync) SyncsSettings() bool { return s.Settings == nil || *s.Settings }

// IsZero reports whether no sync is set up.
func (s Sync) IsZero() bool { return s == Sync{} }

// Prefix is one Wine/Proton prefix. Its addon list is shared by all of its clients.
type Prefix struct {
	Name    string
	Lutris  Lutris
	Clients []*Client
	Addons  []Addon
}

// Lutris holds the settings of the Lutris pre-launch hook. A nil pointer means "not set".
type Lutris struct {
	Hook         *bool
	Timeout      *float64
	ReleasesOnly *bool
	Game         string
}

// IsZero reports whether nothing is set.
func (l Lutris) IsZero() bool {
	return l.Hook == nil && l.Timeout == nil && l.ReleasesOnly == nil && l.Game == ""
}

// Client is one WoW client (_retail_, _classic_era_, _forever_ ...) of a prefix.
type Client struct {
	Name      string
	AddonsDir string
	// Interface overrides the TOC number that is otherwise read from the client's own files.
	Interface *int
	// Account is the account folder (under WTF/Account) whose settings the sync takes, for a client
	// that has several. It belongs to this computer: the account folders are named for the logins.
	Account string
}

// ValidAccount says whether a name can be the name of an account folder: one name, not a path.
func ValidAccount(name string) bool {
	return name != "" && len(name) <= 100 && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\:\x00\n\r\"") && name != "SavedVariables"
}

// Addon is one entry of a prefix's addon list. The JSON tags are for the sync files and the
// state's sync base; they are in alphabetical order, which is how those files are written.
type Addon struct {
	AllModules bool     `json:"all_modules,omitempty"`
	Asset      string   `json:"asset,omitempty"`
	Branch     string   `json:"branch,omitempty"`
	Mode       string   `json:"mode"`
	Name       string   `json:"name,omitempty"`
	Repo       string   `json:"repo"`
	Subdir     []string `json:"subdir,omitempty"`
}

// FindAddon finds an addon of the prefix by "owner/name" or by just "name" (any case) and returns
// its index in p.Addons.
func (p *Prefix) FindAddon(name string) (int, error) {
	for i, a := range p.Addons {
		short := a.Repo[strings.LastIndex(a.Repo, "/")+1:]
		if strings.EqualFold(a.Repo, name) || strings.EqualFold(short, name) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("%s: not in config", name)
}

// RemoveAddon takes the addon at index i out of the list.
func (p *Prefix) RemoveAddon(i int) {
	p.Addons = append(p.Addons[:i], p.Addons[i+1:]...)
}
