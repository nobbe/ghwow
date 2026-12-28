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
	Cache  string // folder for what GitHub answered lately
}

// DefaultPaths honours GHWOW_CONFIG and GHWOW_STATE (the old WOW_ADDONS_* names still work).
func DefaultPaths() (Paths, error) {
	p := Paths{
		Config: firstEnv("GHWOW_CONFIG", "WOW_ADDONS_CONFIG"),
		State:  firstEnv("GHWOW_STATE", "WOW_ADDONS_STATE"),
		Cache:  firstEnv("GHWOW_CACHE", "WOW_ADDONS_CACHE"),
	}
	if p.Config != "" && p.State != "" && p.Cache != "" {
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
	if p.Cache == "" {
		base := os.Getenv("XDG_CACHE_HOME")
		if base == "" {
			base = filepath.Join(home, ".cache")
		}
		p.Cache = filepath.Join(base, "ghwow")
	}
	return p, nil
}
