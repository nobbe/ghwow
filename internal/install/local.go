package install

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// safeName is what a settings name from a .toc may look like: a Lua variable name, in practice.
// The .toc can come from a repository nobody has vetted, and the name becomes a file name.
var safeName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.\- ]{0,127}$`)

// LocalFolders are the addon folders of an AddOns folder that ghwow did not put there: folders with
// a .toc file of their own, without Blizzard's (Blizzard_*) and without those in managed (compared
// without regard to case). They come in name order. Plain files and hidden folders are left out.
func LocalFolders(addonsDir string, managed []string) []string {
	entries, err := os.ReadDir(addonsDir)
	if err != nil {
		return nil
	}
	mine := map[string]bool{}
	for _, m := range managed {
		mine[strings.ToLower(m)] = true
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(strings.ToLower(name), "blizzard_") || mine[strings.ToLower(name)] {
			continue
		}
		dir := filepath.Join(addonsDir, name)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() || !hasToc(dir) { // Stat: a link to a folder counts
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// SettingsNames are the names of the settings files (without .lua) that the addons in these folders
// keep in SavedVariables: what their .toc files declare, and the folder's own name, which is what
// most of them use whether they say so or not.
func SettingsNames(addonsDir string, folders []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		if n = strings.TrimSpace(n); n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, f := range folders {
		if f == "" || f != filepath.Base(f) || f == ".." || f == "." {
			continue
		}
		add(f)
		for _, n := range declaredSettings(filepath.Join(addonsDir, f)) {
			if n = strings.TrimSpace(n); safeName.MatchString(n) && !strings.Contains(n, "..") {
				add(n)
			}
		}
	}
	sort.Strings(out)
	return out
}

// declaredSettings are the SavedVariables names the .toc files of one addon folder declare.
func declaredSettings(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".toc") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		fields := TocFields(string(data))
		for _, key := range []string{"savedvariables", "savedvariablespercharacter"} {
			out = append(out, strings.Split(fields[key], ",")...)
		}
	}
	return out
}
