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
