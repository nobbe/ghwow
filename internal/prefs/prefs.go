// Package prefs is the program's own settings: what the window remembers in ui.json, next to the
// state. Shared is the part that is kept in step between machines by the sync; the rest belongs to
// this machine.
package prefs

import (
	"encoding/json"
	"os"
	"path/filepath"

	"ghwow/internal/atomicfile"
)

// Shared is what the sync carries from one machine to the next.
type Shared struct {
	// AutoUpdate installs the updates a check finds when the window opens.
	AutoUpdate bool `json:"auto_update"`
	// SkipLaunchUpdate leaves the addons alone when Battle.net or the game starts. It is the
	// opposite way round so that a file without it means what ghwow always did: update.
	SkipLaunchUpdate bool `json:"skip_launch_update"`
}

// UpdatesOnLaunch says that the addons are updated when Battle.net or the game starts.
func (s Shared) UpdatesOnLaunch() bool { return !s.SkipLaunchUpdate }

// Prefs is the whole file.
type Prefs struct {
	Client string `json:"client,omitempty"` // the client the window had open; each machine has its own
	// NoVersionCheck turns off the look for a newer ghwow. It is per machine: it is the
	// version of this machine that is looked at.
	NoVersionCheck bool `json:"no_version_check,omitempty"`
	// LastCheck (unix seconds) and LatestSeen are the answer of the last look, so that the window
	// does not ask GitHub every time it opens.
	LastCheck  int64  `json:"last_check,omitempty"`
	LatestSeen string `json:"latest_seen,omitempty"`
	// Told is the newest version that a desktop message has been shown for: it says so once.
	Told string `json:"told,omitempty"`
	// Matched is when (unix seconds) ghwow last looked on GitHub for the source of an addon that is
	// not from GitHub, by "client|folder": it does not ask again every time the window opens.
	Matched map[string]int64 `json:"matched,omitempty"`
	Shared
}

// Path is where the file is, given the path of the state file.
func Path(statePath string) string { return filepath.Join(filepath.Dir(statePath), "ui.json") }

// Load reads the file; a missing or damaged file is the same as an empty one.
func Load(path string) Prefs {
	var p Prefs
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

// Save writes the file.
func Save(path string, p Prefs) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(b, '\n'), 0o644)
}
