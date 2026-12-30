package search

import (
	"context"
	"sort"
	"strings"
	"sync"

	"ghwow/internal/github"
	"ghwow/internal/install"
)

const maxModuleTocs = 4 // .toc files read in one repository to see what it depends on

// FindModules finds the repositories that have an addon which needs the addon folder dep (BigWigs:
// the boss modules, a plugin for an addon): a .toc that lists it as a dependency. GitHub's code search
// finds the .toc files that name it (and the client's Interface), and each is read to see that the name
// really is a required dependency and not just a mention. The most starred come first. The bool says
// that nothing was left out by GitHub's page size or the limits here.
func (s *Searcher) FindModules(ctx context.Context, dep string, q Query) ([]Hit, bool, error) {
	if !folderName.MatchString(dep) {
		return nil, false, nil
	}
	query := dep + " extension:toc"
	if q.Interface != 0 {
		query = dep + " " + itoa(q.Interface) + " extension:toc"
	}
	s.say("searching GitHub for addons that need " + dep + " ...")
	code, err := s.Src.SearchCode(ctx, query)
	if err != nil {
		return nil, false, err
	}
	tocs, names := groupByRepo(code)
	complete := len(code) < codePageSize && len(names) <= maxFolderRepos
	names = names[:min(len(names), maxFolderRepos)]
	s.say("looking up " + itoa(len(names)) + " repositories ...")
	repos, dropped := s.lookupRepos(ctx, names)
	proven := make([][]string, len(repos))
	var wg sync.WaitGroup
	sem := make(chan struct{}, lookups)
	for i, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			proven[i] = s.tocsRequiring(ctx, r.FullName, r.DefaultBranch, tocs[strings.ToLower(r.FullName)], dep)
		}()
	}
	wg.Wait()
	var out []Hit
	for i, r := range repos {
		if len(proven[i]) > 0 {
			out = append(out, Hit{Repo: r, KnownTocs: proven[i]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Repo.Stars > out[j].Repo.Stars })
	return out, complete && dropped == 0, nil
}

// groupByRepo gathers the .toc paths of a code search by repository (lower case), and the
// repositories in the order GitHub gave them.
func groupByRepo(code []github.CodeHit) (map[string][]string, []string) {
	tocs := map[string][]string{}
	var names []string
	for _, h := range code {
		k := strings.ToLower(h.Repo)
		if _, ok := tocs[k]; !ok {
			names = append(names, h.Repo)
		}
		tocs[k] = append(tocs[k], h.Path)
	}
	return tocs, names
}

// tocsRequiring are the .toc files among paths (the first few are read) that list dep as a
// required dependency.
func (s *Searcher) tocsRequiring(ctx context.Context, repo, branch string, paths []string, dep string) []string {
	var proven []string
	for _, p := range paths[:min(len(paths), maxModuleTocs)] {
		text, err := s.Src.RawFile(ctx, repo, p, branch)
		if err != nil {
			continue
		}
		for _, need := range install.TocRequires(install.TocFields(string(text))) {
			if strings.EqualFold(need, dep) {
				proven = append(proven, p)
				break
			}
		}
	}
	return proven
}
