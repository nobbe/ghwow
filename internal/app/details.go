package app

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ghwow/internal/cache"
	"ghwow/internal/icon"
	"ghwow/internal/install"
)

const (
	iconSide  = 48 // pixels of the longest side of an icon
	starsWide = 8  // repositories asked about at once
	starsTTL  = time.Hour
)

// Details is what an addon's own .toc file says about it. Each part can be empty.
type Details struct {
	Title, Author, Notes, Version string
	Icon                          []byte // a small PNG
}

// localDetails reads the details of an installed addon from its folders in the client's AddOns
// folder: the first folder that has a .toc file saying something. The .toc named like the folder
// is read first.
func localDetails(addonsDir string, folders []string) Details {
	for _, f := range folders {
		if f == "" || f != filepath.Base(f) || f == ".." || f == "." {
			continue // folders of the state are plain names; anything else is left alone
		}
		dir := filepath.Join(addonsDir, f)
		toc := tocOf(dir, f)
		if toc == "" {
			continue
		}
		data, err := icon.ReadLocal(toc)
		if err != nil {
			continue
		}
		fields := install.TocFields(string(data))
		d := Details{Title: fields["title"], Author: fields["author"], Notes: fields["notes"], Version: fields["version"]}
		d.Icon = localIcon(addonsDir, fields["icontexture"])
		if d.Title != "" || d.Author != "" || d.Notes != "" || d.Icon != nil {
			return d
		}
	}
	return Details{}
}

// guessOf is the GitHub repository that the .toc of an addon folder points to ("" if none).
func guessOf(addonsDir, folder string) string {
	toc := tocOf(filepath.Join(addonsDir, folder), folder)
	if toc == "" {
		return ""
	}
	data, err := icon.ReadLocal(toc)
	if err != nil {
		return ""
	}
	return install.GuessRepo(install.TocFields(string(data)))
}

// localIcon is the small picture of an IconTexture inside the AddOns folder; nil if there is none.
func localIcon(addonsDir, texture string) []byte {
	p := icon.FindLocal(addonsDir, texture)
	if p == "" {
		return nil
	}
	b, err := icon.ReadLocal(p)
	if err != nil {
		return nil
	}
	return icon.Thumb(p, b, iconSide)
}

// tocOf is the .toc file of a folder that is read for the details: the one named like the folder,
// else the first by name.
func tocOf(dir, folder string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var tocs []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".toc") {
			tocs = append(tocs, e.Name())
		}
	}
	if len(tocs) == 0 {
		return ""
	}
	sort.Strings(tocs)
	for _, t := range tocs {
		if strings.EqualFold(t, folder+".toc") {
			return filepath.Join(dir, t)
		}
	}
	return filepath.Join(dir, tocs[0])
}

// RepoStars is a repository's star count and whether the user has starred it.
type RepoStars struct {
	Count   int
	Starred bool
}

// Stars looks up the star count of repositories (kept for an hour) and which of them the user has
// starred. A repository that cannot be looked up is left out; without a GitHub finder the result
// is empty.
func (s *Service) Stars(ctx context.Context, repos []string) map[string]RepoStars {
	out := map[string]RepoStars{}
	if s.Finder == nil {
		return out
	}
	store := &cache.Store{Dir: s.Paths.Cache}
	starred := s.starredSet(ctx)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, starsWide)
	for _, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var n int
			if !store.Get("stars", r, starsTTL, &n) {
				repo, err := s.Finder.GetRepo(ctx, r)
				if err != nil {
					return
				}
				n = repo.Stars
				_ = store.Put("stars", r, n)
			}
			mu.Lock()
			out[r] = RepoStars{Count: n, Starred: starred[strings.ToLower(r)]}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// fillNeeds finds, for every addon, which other addons of the list it cannot work without: the
// ones that have installed a folder its .toc files require. A sub-addon such as DBM-Vanilla, which
// is useless without DBM-Core, is then known as one. What an addon's own folders need from each
// other does not count.
func fillNeeds(rows []Row, addonsDir string) {
	owner := map[string]string{} // lower case folder name -> repo
	for _, r := range rows {
		for _, f := range r.Folders {
			owner[strings.ToLower(f)] = r.Repo
		}
	}
	for i, r := range rows {
		seen := map[string]bool{}
		for _, name := range requiredNames(addonsDir, r.Folders) {
			if repo, ok := owner[name]; ok && repo != r.Repo && !seen[repo] {
				seen[repo] = true
				rows[i].Needs = append(rows[i].Needs, repo)
			}
		}
		sort.Strings(rows[i].Needs)
	}
}

// requiredNames are the addons the .toc files of some installed folders require.
func requiredNames(addonsDir string, folders []string) []string {
	var out []string
	for _, f := range folders {
		if f == "" || f != filepath.Base(f) || f == ".." || f == "." {
			continue
		}
		toc := tocOf(filepath.Join(addonsDir, f), f)
		if toc == "" {
			continue
		}
		if data, err := icon.ReadLocal(toc); err == nil {
			out = append(out, install.TocRequires(install.TocFields(string(data)))...)
		}
	}
	return out
}

// Group puts every addon that needs another of the list straight after the one it needs, so that
// a sub-addon stands under its parent. The others keep their order. Every row comes out once, also
// when addons need each other.
func Group(rows []Row) []Row {
	here := map[string]bool{}
	for _, r := range rows {
		here[r.Repo] = true
	}
	var top []Row
	kids := map[string][]Row{}
	for _, r := range rows {
		parent := parentOf(r, here)
		if parent == "" {
			top = append(top, r)
		} else {
			kids[parent] = append(kids[parent], r)
		}
	}
	out := make([]Row, 0, len(rows))
	done := map[string]bool{}
	var emit func(Row)
	emit = func(r Row) {
		if done[r.Repo] {
			return
		}
		done[r.Repo] = true
		out = append(out, r)
		for _, k := range kids[r.Repo] {
			emit(k)
		}
	}
	for _, r := range top {
		emit(r)
	}
	for _, r := range rows { // what is left needs each other round and round
		emit(r)
	}
	return out
}

// parentOf is the first addon of the list that r needs, "" if there is none.
func parentOf(r Row, here map[string]bool) string {
	for _, n := range r.Needs {
		if here[n] {
			return n
		}
	}
	return ""
}
