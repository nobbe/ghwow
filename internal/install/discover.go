package install

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ghwow/internal/config"
)

// safeFolder is what a folder name in AddOns may look like. It rules out slashes, a leading dot and a
// dot or a space at the end (Windows drops those, so "Foo." would be "Foo" there, past every check
// that compares names).
var safeFolder = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.\- ]*[A-Za-z0-9_\-])?$`)

// reservedNames are what Windows keeps for devices, with or without an extension.
var reservedNames = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// folderOK says whether name can be the name of an addon's folder.
func folderOK(name string) bool {
	return safeFolder.MatchString(name) && !reservedNames.MatchString(name)
}

// Folder is one addon folder found in an unpacked repo.
type Folder struct {
	Name string // what it will be called in AddOns
	Path string // where it is now
}

// AddonDirs finds the addon folders under root: the entry's subdirs if it names any, else root
// itself if it holds a .toc, else every folder directly below root that does.
func AddonDirs(root string, entry config.Addon) ([]Folder, error) {
	var found []Folder
	var err error
	switch {
	case len(entry.Subdir) > 0:
		found, err = fromSubdirs(root, entry)
	case hasToc(root):
		name := entry.Name
		if name == "" {
			name = PackageAs(root)
		}
		if name == "" {
			name = entry.Repo[strings.LastIndex(entry.Repo, "/")+1:]
		}
		found = []Folder{{name, root}}
	default:
		found, err = fromChildren(root)
	}
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("no addon folders (with a .toc) found in %s", entry.Repo)
	}
	for _, f := range found {
		if !folderOK(f.Name) {
			return nil, fmt.Errorf("refusing unsafe folder name %q", f.Name)
		}
	}
	return found, nil
}

func fromSubdirs(root string, entry config.Addon) ([]Folder, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	var found []Folder
	for _, sd := range entry.Subdir {
		real, err := filepath.EvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(sd)))
		if err != nil || !strings.HasPrefix(real, realRoot+string(filepath.Separator)) || !isDir(real) {
			return nil, fmt.Errorf("subdir %q not found in %s", sd, entry.Repo)
		}
		found = appendFolder(found, Folder{filepath.Base(real), real})
	}
	return found, nil
}

// appendFolder adds f, replacing an earlier folder of the same name.
func appendFolder(list []Folder, f Folder) []Folder {
	for i := range list {
		if list[i].Name == f.Name {
			list[i] = f
			return list
		}
	}
	return append(list, f)
}

func fromChildren(root string) ([]Folder, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var found []Folder
	for _, e := range entries { // ReadDir is sorted by name
		p := filepath.Join(root, e.Name())
		if e.IsDir() && hasToc(p) {
			found = append(found, Folder{e.Name(), p})
		}
	}
	return found, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// FilterCompatible keeps the folders whose .toc lists the client's Interface number (or lists no
// number at all), together with every folder they depend on.
func FilterCompatible(found []Folder, iface int) []Folder {
	nums := make([]map[int]bool, len(found))
	deps := make([]map[string]bool, len(found))
	byLower := map[string]int{}
	keep := map[int]bool{}
	var todo []int
	for i, f := range found {
		nums[i], deps[i] = tocMeta(f.Path)
		byLower[strings.ToLower(f.Name)] = i
		if nums[i][iface] || len(nums[i]) == 0 {
			keep[i] = true
			todo = append(todo, i)
		}
	}
	for len(todo) > 0 {
		i := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for d := range deps[i] {
			if k, ok := byLower[strings.ToLower(d)]; ok && !keep[k] {
				keep[k] = true
				todo = append(todo, k)
			}
		}
	}
	var out []Folder
	for i, f := range found {
		if keep[i] {
			out = append(out, f)
		}
	}
	return out
}

// Names returns the folder names, sorted.
func Names(folders []Folder) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f.Name
	}
	sort.Strings(out)
	return out
}

// PackageAs is the folder name a repository that is itself an addon says it has when it is
// packaged: `package-as:` in its .pkgmeta (the repo "Magic-Eraser" is the addon folder
// "MagicEraser", and WoW wants the folder to be named like the .toc files). "" if it says none, or a
// name that cannot be a folder here.
func PackageAs(root string) string {
	data, err := os.ReadFile(filepath.Join(root, ".pkgmeta"))
	if err != nil || len(data) > 1<<20 {
		return ""
	}
	return PackageAsText(string(data))
}

// PackageAsText is PackageAs for the text of a .pkgmeta file.
func PackageAsText(text string) string {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		v, ok := strings.CutPrefix(line, "package-as:")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if folderOK(v) {
			return v
		}
		return ""
	}
	return ""
}
