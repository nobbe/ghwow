package config

import (
	"os"
	"path/filepath"
)

// firstEnv returns the first of the variables that is set and not empty.
func firstEnv(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

// Paths are the files ghwow reads and writes.
type Paths struct {
	Config string // addons.toml
	State  string // state.json
}

// DefaultPaths honours GHWOW_CONFIG and GHWOW_STATE (the old WOW_ADDONS_* names still work).
func DefaultPaths() (Paths, error) {
	p := Paths{
		Config: firstEnv("GHWOW_CONFIG", "WOW_ADDONS_CONFIG"),
		State:  firstEnv("GHWOW_STATE", "WOW_ADDONS_STATE"),
	}
	if p.Config != "" && p.State != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	if p.Config == "" {
		p.Config = filepath.Join(home, ".config", "ghwow", "addons.toml")
	}
	if p.State == "" {
		p.State = filepath.Join(home, ".local", "share", "ghwow", "state.json")
	}
	return p, nil
}
