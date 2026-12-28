// Package discover looks for installed World of Warcraft clients, so that a new user does not have
// to know where the AddOns folder is: it looks in the places Wine, Lutris, Bottles, Proton, Windows
// and macOS keep the game.
package discover

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ghwow/internal/config"
)

// Env is where to look. The zero value of a field means "nothing there".
type Env struct {
	Home string
	// ProgramFiles are the Windows folders for programs ("C:\Program Files (x86)" ...).
	ProgramFiles []string
	// Roots are the tops of the Windows drives ("D:\"): the game is often kept right under one.
	Roots []string
	// Running are paths of running game processes (their program and working folder): wherever the
	// game is installed, a running game gives it away.
	Running []string
	// Prefixes are Wine prefixes of running game or Battle.net processes.
	Prefixes []string
}

// Found is one client that was found.
type Found struct {
	Prefix    string // the Wine prefix it lives in, or "default"
	Name      string // the client: retail, classic_era, forever ...
	AddonsDir string // .../_forever_/Interface/AddOns (it may not exist yet)
}

// Key tells two finds apart.
func (f Found) Key() string { return f.AddonsDir }

var lutrisPrefix = regexp.MustCompile(`(?m)^\s*prefix:\s*['"]?([^'"\n]+?)['"]?\s*$`)

// Find lists the clients it can see, in a steady order.
func Find(env Env) []Found {
	var out []Found
	seen := map[string]bool{}
	for _, install := range installs(env) {
		for _, f := range clientsIn(install) {
			// the client folder is there; the AddOns folder inside it may not be yet
			clientDir := filepath.Dir(filepath.Dir(f.AddonsDir))
			real, err := filepath.EvalSymlinks(clientDir)
			if err != nil {
				real = clientDir
			}
			if seen[real] {
				continue
			}
			seen[real] = true
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Prefix != out[j].Prefix {
			return out[i].Prefix < out[j].Prefix
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// installs are the World of Warcraft folders that exist.
func installs(env Env) []string {
	var out []string
	add := func(dir string) {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			out = append(out, dir)
		}
	}
	for _, p := range append(winePrefixes(env.Home), env.Prefixes...) {
		for _, pf := range []string{"Program Files (x86)", "Program Files"} {
			add(filepath.Join(p, "drive_c", pf, "World of Warcraft"))
		}
	}
	for _, pf := range env.ProgramFiles {
		add(filepath.Join(pf, "World of Warcraft"))
	}
	for _, root := range env.Roots {
		for _, sub := range rootPlaces {
			add(filepath.Join(root, sub, "World of Warcraft"))
		}
	}
	for _, path := range env.Running {
		if dir := installOf(path); dir != "" {
			add(dir)
		}
	}
	if env.Home != "" {
		add("/Applications/World of Warcraft")
		add(filepath.Join(env.Home, "Applications", "World of Warcraft"))
	}
	return out
}

// rootPlaces are the folders on a drive where the game is usually put.
var rootPlaces = []string{"", "Games", "Program Files (x86)", "Program Files", filepath.Join("Games", "Blizzard")}

// installOf finds the World of Warcraft folder a path belongs to (the program, a client folder or
// a file in it): the nearest folder above it that has clients in it.
func installOf(path string) string {
	for dir := filepath.Clean(path); ; {
		if len(clientsIn(dir)) > 0 {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

// winePrefixes are the places a Wine prefix is kept by the common tools.
func winePrefixes(home string) []string {
	if home == "" {
		return nil
	}
	var out []string
	out = append(out, filepath.Join(home, ".wine"))
	for _, pattern := range []string{
		filepath.Join(home, "Games", "*"),
		filepath.Join(home, ".local", "share", "bottles", "bottles", "*"),
		filepath.Join(home, ".var", "app", "com.usebottles.bottles", "data", "bottles", "bottles", "*"),
		filepath.Join(home, ".local", "share", "Steam", "steamapps", "compatdata", "*", "pfx"),
		filepath.Join(home, ".steam", "steam", "steamapps", "compatdata", "*", "pfx"),
		filepath.Join(home, ".local", "share", "lutris", "prefixes", "*"),
	} {
		m, _ := filepath.Glob(pattern)
		out = append(out, m...)
	}
	games, _ := filepath.Glob(filepath.Join(home, ".config", "lutris", "games", "*.yml"))
	for _, g := range games {
		if data, err := os.ReadFile(g); err == nil {
			for _, m := range lutrisPrefix.FindAllStringSubmatch(string(data), -1) {
				out = append(out, config.ExpandUser(strings.TrimSpace(m[1])))
			}
		}
	}
	return out
}

// clientsIn finds the client folders (_retail_, _classic_era_, _forever_ ...) of one install.
func clientsIn(install string) []Found {
	entries, err := os.ReadDir(install)
	if err != nil {
		return nil
	}
	var out []Found
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() || len(n) < 3 || n[0] != '_' || n[len(n)-1] != '_' {
			continue
		}
		dir := filepath.Join(install, n)
		if !looksLikeAClient(dir) {
			continue
		}
		addons := filepath.Join(dir, "Interface", "AddOns")
		out = append(out, Found{
			Prefix: config.PrefixName(addons), Name: config.ClientName(addons), AddonsDir: addons,
		})
	}
	return out
}

// looksLikeAClient: a client folder has the game's own folders in it (the AddOns folder itself
// is made by the game, so it may be missing on a client that was never started).
func looksLikeAClient(dir string) bool {
	for _, name := range []string{"Interface", "WTF", "Cache", "Logs", "Errors"} {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.IsDir() {
			return true
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "Wow*.exe"))
	return len(files) > 0
}
