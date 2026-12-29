package search

import (
	"context"
	"sort"
	"strings"
	"sync"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/install"
)

// Info is what a look into a repository showed: whether it has an addon for the client.
type Info struct {
	Repo       string   `json:"repo"`
	Stars      int      `json:"stars"`
	Desc       string   `json:"desc"`
	Archived   bool     `json:"archived"`
	Branch     string   `json:"branch"`
	Compat     bool     `json:"compat"`
	Interfaces []int    `json:"interfaces,omitempty"`
	Subdirs    []string `json:"subdirs,omitempty"`
	// Folder is what an addon that is the whole repository is called when it is installed, if its
	// .pkgmeta says ("package-as"): the repository "Thanks-for-the-Buff" is the folder "TFTB".
	Folder string `json:"folder,omitempty"`
	// Libs and LibsLost are the libraries its .pkgmeta lists as externals: those that ghwow can fetch
	// from GitHub when it installs from the repository, and those that it cannot.
	Libs, LibsLost int    `json:",omitempty"`
	Mode           string `json:"mode"` // release or main
	ReleaseFlavor  bool   `json:"release_flavor,omitempty"`
	Error          string `json:"error,omitempty"`
	// what the addon's own .toc says (see describe)
	Title, Author, Notes, Version string `json:",omitempty"`
	Icon                          []byte `json:",omitempty"` // a small PNG
}

// noiseDirs hold no addon of their own: libraries, tests, documentation.
var noiseDirs = map[string]bool{"libs": true, "lib": true, "libraries": true, "node_modules": true, "test": true,
	"tests": true, "docs": true, ".github": true, ".release": true, "examples": true}

const (
	maxFolders = 30 // folders with a .toc that are read, at most
	maxTocs    = 6  // .toc files read in one folder
)

// Run searches and looks into every hit, a few at a time. progress, if set, is told how many are
// done. The result is in the order of the search.
func (s *Searcher) Run(ctx context.Context, q Query, progress func(done, total int)) ([]Info, error) {
	r, err := s.RunPage(ctx, q, progress)
	return r.Infos, err
}

// Result is a page of inspected repositories; More says that there are more after it.
type Result struct {
	Infos []Info
	More  bool
}

// RunPage is Run with the knowledge of whether there is a next page to ask for.
func (s *Searcher) RunPage(ctx context.Context, q Query, progress func(done, total int)) (Result, error) {
	page, err := s.FindPage(ctx, q)
	if err != nil {
		return Result{}, err
	}
	return Result{Infos: s.InspectAll(ctx, page.Hits, q, progress), More: page.More}, ctx.Err()
}

// InspectAll looks into every hit, a few at a time, in the order of the hits. progress, if set, is
// told how many are done.
func (s *Searcher) InspectAll(ctx context.Context, hits []Hit, q Query, progress func(done, total int)) []Info {
	infos := make([]Info, len(hits))
	var mu sync.Mutex
	done := 0
	var wg sync.WaitGroup
	sem := make(chan struct{}, lookups)
	for i, h := range hits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			infos[i] = s.Inspect(ctx, h, q)
			mu.Lock()
			done++
			if progress != nil {
				progress(done, len(hits))
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return infos
}

// SortByStars puts the most starred first; repositories with as many keep the order of the search.
func SortByStars(infos []Info) {
	sort.SliceStable(infos, func(i, j int) bool { return infos[i].Stars > infos[j].Stars })
}

// Inspect looks at the .toc files and the releases of one repository. The result is cached for a
// day, as long as the repository has not been pushed to.
func (s *Searcher) Inspect(ctx context.Context, h Hit, q Query) Info {
	key := marshalKey(h.Repo, q)
	var info Info
	if !q.Fresh && s.Cache.Get("inspect", key, inspectTTL, &info) {
		return info
	}
	info = s.inspectUncached(ctx, h, q)
	if info.Error == "" {
		_ = s.Cache.Put("inspect", key, info)
	}
	return info
}

func (s *Searcher) inspectUncached(ctx context.Context, h Hit, q Query) Info {
	r := h.Repo
	info := Info{Repo: r.FullName, Stars: r.Stars, Desc: strings.TrimSpace(r.Description), Archived: r.Archived,
		Branch: r.DefaultBranch, Mode: "main"}
	tree, err := s.Src.Tree(ctx, r.FullName, r.DefaultBranch)
	if err != nil {
		info.Error = firstLine(err.Error(), 80)
		return info
	}
	folders := tocFolders(tree)
	if len(folders) == 0 {
		return info
	}
	ifaces := map[int]bool{}
	info.Subdirs = s.compatFolders(ctx, h, q, folders, ifaces)
	info.Compat = len(info.Subdirs) > 0
	if info.Compat {
		s.describe(ctx, &info, info.Subdirs[0], folders[info.Subdirs[0]], tree)
	}
	if len(info.Subdirs) == 1 && info.Subdirs[0] == "" {
		info.Subdirs = nil // an addon in the root needs no subdir
		info.Folder, info.Libs, info.LibsLost = s.pkgmeta(ctx, r, tree)
	}
	s.markRelease(ctx, &info, q.Flavor)
	for n := range ifaces {
		info.Interfaces = append(info.Interfaces, n)
	}
	sort.Ints(info.Interfaces)
	return info
}

// compatFolders are the folders of the repository that have an addon for the client. When the code
// search already proved some folders list the Interface no .toc is read again; otherwise the .toc
// files are read, the folders named for the client first. Every Interface number seen goes in ifaces.
func (s *Searcher) compatFolders(ctx context.Context, h Hit, q Query, folders map[string][]string, ifaces map[int]bool) []string {
	order := orderedFolders(folders, q.Flavor, h.Repo.FullName)
	var found []string
	if len(h.KnownTocs) > 0 {
		known := map[string]bool{}
		for _, t := range h.KnownTocs {
			known[t] = true
		}
		for _, f := range order {
			if anyIn(folders[f], known) {
				found = append(found, f)
				ifaces[q.Interface] = true
			}
		}
		return found
	}
	if len(order) > maxFolders {
		order = order[:maxFolders]
	}
	for _, f := range order {
		if s.readFolder(ctx, h.Repo.FullName, h.Repo.DefaultBranch, f, folders[f], q.Interface, ifaces) {
			found = append(found, f)
		}
	}
	return found
}

func anyIn(list []string, set map[string]bool) bool {
	for _, s := range list {
		if set[s] {
			return true
		}
	}
	return false
}

// tocFolders groups the .toc files of a tree by their folder, leaving out libraries and the like.
func tocFolders(tree []github.TreeEntry) map[string][]string {
	folders := map[string][]string{}
next:
	for _, t := range tree {
		if t.Type != "blob" || !strings.HasSuffix(strings.ToLower(t.Path), ".toc") {
			continue
		}
		parts := strings.Split(t.Path, "/")
		for _, p := range parts[:len(parts)-1] {
			if noiseDirs[strings.ToLower(p)] {
				continue next
			}
		}
		dir := strings.Join(parts[:len(parts)-1], "/")
		folders[dir] = append(folders[dir], t.Path)
	}
	return folders
}

// orderedFolders puts the folders named for the client first, then the shallow ones.
func orderedFolders(folders map[string][]string, flavor, repo string) []string {
	words := flavorWords(flavor)
	own := func(f string) bool {
		for _, w := range words {
			if strings.Contains(strings.ToLower(f), w) {
				return true
			}
		}
		return false
	}
	names := make([]string, 0, len(folders))
	for f := range folders {
		names = append(names, f)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := names[i], names[j]
		if oa, ob := own(a), own(b); oa != ob {
			return oa
		}
		if da, db := strings.Count(a, "/"), strings.Count(b, "/"); da != db {
			return da < db
		}
		return a < b
	})
	return names
}

// readFolder reads the .toc files of a folder (the one named like the folder first) until one lists
// the Interface, and collects every Interface number it sees.
func (s *Searcher) readFolder(ctx context.Context, repo, branch, folder string, tocs []string, iface int, seen map[int]bool) bool {
	stem := folder
	if i := strings.LastIndex(folder, "/"); i >= 0 {
		stem = folder[i+1:]
	}
	if stem == "" {
		stem = repo[strings.LastIndex(repo, "/")+1:]
	}
	for _, p := range sortTocs(tocs, stem)[:min(len(tocs), maxTocs)] {
		text, err := s.Src.RawFile(ctx, repo, p, branch)
		if err != nil {
			continue
		}
		nums := install.TocInterfaces(string(text))
		for n := range nums {
			seen[n] = true
		}
		if nums[iface] {
			return true
		}
	}
	return false
}

// markRelease sees whether the latest release has zips, and whether one is made for the flavor.
func (s *Searcher) markRelease(ctx context.Context, info *Info, flavor string) {
	rel, err := s.Src.LatestRelease(ctx, info.Repo)
	if err != nil {
		return
	}
	var zips []string
	for _, a := range rel.Assets {
		if n := strings.ToLower(a.Name); strings.HasSuffix(n, ".zip") {
			zips = append(zips, n)
		}
	}
	if len(zips) == 0 {
		return
	}
	info.Mode = "release"
	for _, z := range zips {
		for _, w := range flavorWords(flavor) {
			if strings.Contains(z, w) {
				info.Compat, info.ReleaseFlavor = true, true
			}
		}
	}
}

func firstLine(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// Entry is the config entry that installs what a search found.
func (i Info) Entry() (config.Addon, error) {
	raw := map[string]any{"repo": i.Repo, "mode": i.Mode}
	if i.Mode == "main" {
		raw["branch"] = i.Branch
		if len(i.Subdirs) > 0 {
			raw["subdir"] = i.Subdirs // a release zip has its own layout, so only main mode needs this
		}
	}
	return config.CleanEntry(raw)
}

// sortTocs puts the .toc named like the folder first, then the others by name.
func sortTocs(tocs []string, stem string) []string {
	sorted := append([]string(nil), tocs...)
	sort.Slice(sorted, func(i, j int) bool {
		mi := strings.EqualFold(sorted[i][strings.LastIndex(sorted[i], "/")+1:], stem+".toc")
		mj := strings.EqualFold(sorted[j][strings.LastIndex(sorted[j], "/")+1:], stem+".toc")
		if mi != mj {
			return mi
		}
		return sorted[i] < sorted[j]
	})
	return sorted
}

// pkgmeta reads the .pkgmeta in the root of a repository, if the tree has one: the folder name it
// gives its addon ("" if none) and how many of its externals can be fetched, and how many cannot.
func (s *Searcher) pkgmeta(ctx context.Context, r github.Repo, tree []github.TreeEntry) (folder string, libs, lost int) {
	for _, e := range tree {
		if e.Path != ".pkgmeta" {
			continue
		}
		data, err := s.Src.RawFile(ctx, r.FullName, ".pkgmeta", r.DefaultBranch)
		if err != nil || len(data) > 1<<20 {
			return "", 0, 0
		}
		for _, x := range install.ParseExternals(string(data)) {
			if x.Repo != "" {
				libs++
			} else {
				lost++
			}
		}
		return install.PackageAsText(string(data)), libs, lost
	}
	return "", 0, 0
}
