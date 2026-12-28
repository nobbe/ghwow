package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	repoRE   = regexp.MustCompile(`^[\w\-][\w.\-]*/[\w\-][\w.\-]*$`)
	branchRE = regexp.MustCompile(`^\w[\w./\-]*$`)
	safeName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.\- ]*$`)
)

// entryKeys are the keys an addon entry may have.
var entryKeys = map[string]bool{"repo": true, "mode": true, "branch": true, "asset": true, "name": true, "subdir": true, "all_modules": true}

// ValidRepo reports whether s looks like owner/name.
func ValidRepo(s string) bool { return repoRE.MatchString(s) }

// CleanEntry validates one addon entry as it came out of a file (a TOML table or a JSON object)
// and returns a safe copy. Anything unexpected is an error: the entry may come from someone else.
func CleanEntry(raw map[string]any) (Addon, error) {
	var unknown []string
	for k := range raw {
		if !entryKeys[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return Addon{}, fmt.Errorf("%v: unknown key(s) %s", raw["repo"], strings.Join(unknown, ", "))
	}
	repo, _ := raw["repo"].(string)
	if !repoRE.MatchString(repo) {
		return Addon{}, fmt.Errorf("bad repo %v", raw["repo"])
	}
	a := Addon{Repo: repo}
	for _, step := range []func(map[string]any, *Addon) error{cleanMode, cleanBranch, cleanAsset, cleanName, cleanSubdir, cleanAllModules} {
		if err := step(raw, &a); err != nil {
			return Addon{}, fmt.Errorf("%s: %w", repo, err)
		}
	}
	return a, nil
}

func cleanMode(raw map[string]any, a *Addon) error {
	m, _ := raw["mode"].(string)
	if m != "main" && m != "release" {
		return fmt.Errorf(`mode must be "main" or "release"`)
	}
	a.Mode = m
	return nil
}

func cleanBranch(raw map[string]any, a *Addon) error {
	v, ok := raw["branch"]
	if !ok {
		return nil
	}
	s, isStr := v.(string)
	if !isStr || !branchRE.MatchString(s) || strings.Contains(s, "..") {
		return fmt.Errorf("bad branch")
	}
	a.Branch = s
	return nil
}

func cleanAsset(raw map[string]any, a *Addon) error {
	v, ok := raw["asset"]
	if !ok {
		return nil
	}
	s, isStr := v.(string)
	if !isStr {
		return fmt.Errorf("bad asset")
	}
	if _, err := regexp.Compile(s); err != nil {
		return fmt.Errorf("asset is not a valid regex")
	}
	a.Asset = s
	return nil
}

func cleanName(raw map[string]any, a *Addon) error {
	v, ok := raw["name"]
	if !ok {
		return nil
	}
	s, isStr := v.(string)
	if !isStr || !safeName.MatchString(s) {
		return fmt.Errorf("bad name")
	}
	a.Name = s
	return nil
}

// cleanSubdir takes one folder or a list of them; each must stay inside the repo.
func cleanSubdir(raw map[string]any, a *Addon) error {
	v, ok := raw["subdir"]
	if !ok {
		return nil
	}
	var items []any
	switch t := v.(type) {
	case []any:
		items = t
	case []string:
		for _, s := range t {
			items = append(items, s)
		}
	default:
		items = []any{v}
	}
	for _, it := range items {
		s, isStr := it.(string)
		if !isStr || !safeSubdir(s) {
			return fmt.Errorf("bad subdir %v", it)
		}
		a.Subdir = append(a.Subdir, s)
	}
	return nil
}

func safeSubdir(s string) bool {
	if s == "" || strings.HasPrefix(s, "/") || strings.Contains(s, `\`) {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func cleanAllModules(raw map[string]any, a *Addon) error {
	v, ok := raw["all_modules"]
	if !ok {
		return nil
	}
	b, isBool := v.(bool)
	if !isBool {
		return fmt.Errorf("all_modules must be true/false")
	}
	a.AllModules = b
	return nil
}
