package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"ghwow/internal/cache"
	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/search"
)

const (
	moduleFolders = 4  // folders of an addon that are asked for what needs them, at most
	moduleShown   = 20 // modules handed back
)

// ModulesResult is what looking for the modules of an addon found. Note says what the search could
// not do, so that "nothing found" is not taken for "there are none".
type ModulesResult struct {
	Found    []Found // addons that need the addon, the most starred first; Installed marks the ones already on the list
	Note     string
	Complete bool // nothing was left out by GitHub or by a limit
}

// moduleClient is the client that the modules of the addon are asked for, if they can be asked for.
func (s *Service) moduleClient(key string, r Row) (config.ClientRef, client.View, error) {
	none := func(err error) (config.ClientRef, client.View, error) { return config.ClientRef{}, client.View{}, err }
	if r.Local || len(r.Folders) == 0 {
		return none(errors.New("only an addon from GitHub with installed folders is looked into"))
	}
	if s.Finder == nil {
		return none(errNoFinder)
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return none(err)
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return none(err)
	}
	v := client.Resolve(ref)
	return ref, v, v.Err
}

// moduleTTL is how long it is remembered which modules an addon has, or that it has none: GitHub
// gives searching inside files a small quota.
const moduleTTL = 7 * 24 * time.Hour

// ModuleCount is how many modules of the addon are not on the list yet. What Modules found is
// remembered for a week; a search that could not be made is not, and is an error.
func (s *Service) ModuleCount(ctx context.Context, key string, r Row) (int, error) {
	ref, v, err := s.moduleClient(key, r)
	if err != nil {
		return 0, err
	}
	var store *cache.Store
	if s.Paths.Cache != "" {
		store = &cache.Store{Dir: s.Paths.Cache}
	}
	id := fmt.Sprintf("%s|%d|%s|%s", v.Flavor, v.Interface, r.Repo, strings.Join(r.Folders, ","))
	var repos []string
	if !store.Get("modules", id, moduleTTL, &repos) {
		res, err := s.Modules(ctx, key, r)
		if err != nil {
			return 0, err
		}
		if res.Note != "" && len(res.Found) == 0 {
			return 0, errors.New(res.Note)
		}
		for _, f := range res.Found {
			repos = append(repos, f.Repo)
		}
		_ = store.Put("modules", id, repos) // not remembered only means asked again
	}
	repos = slices.DeleteFunc(repos, func(repo string) bool {
		return slices.ContainsFunc(ref.Prefix.Addons, func(a config.Addon) bool { return strings.EqualFold(a.Repo, repo) })
	})
	return len(repos), nil
}

// Modules looks on GitHub for the addons that need an installed addon: the boss modules of BigWigs,
// the plugins of an addon. It finds them by the .toc files that list one of its folders as a
// dependency (see search.FindModules). It only finds; adding one goes through AddFound.
func (s *Service) Modules(ctx context.Context, key string, r Row) (ModulesResult, error) {
	ref, v, err := s.moduleClient(key, r)
	if err != nil {
		return ModulesResult{}, err
	}
	sr := &search.Searcher{Src: s.Finder}
	if s.Paths.Cache != "" {
		sr.Cache = &cache.Store{Dir: s.Paths.Cache}
	}
	q := search.Query{Flavor: v.Flavor, Interface: v.Interface}
	hits, whole, note, err := s.moduleHits(ctx, sr, r.Folders, q)
	if err != nil || note == loginNote || note == limitNote {
		return ModulesResult{Note: note}, err
	}
	out := s.moduleFound(ctx, sr.InspectAll(ctx, dedupe(hits), q, nil), r.Repo, ref.Prefix.Addons)
	return ModulesResult{Found: out[:min(len(out), moduleShown)], Note: note, Complete: whole && note == ""}, nil
}

// moduleFound keeps what fits the client of the repositories that were looked into (not the addon
// itself), marks what is on the list and starred, and puts the most starred first.
func (s *Service) moduleFound(ctx context.Context, infos []search.Info, own string, listed []config.Addon) []Found {
	starred := s.starredSet(ctx)
	var out []Found
	for _, info := range infos {
		if !info.Compat || info.Error != "" || strings.EqualFold(info.Repo, own) {
			continue
		}
		f := Found{Info: info, Starred: starred[strings.ToLower(info.Repo)]}
		for _, a := range listed {
			f.Installed = f.Installed || strings.EqualFold(a.Repo, info.Repo)
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Stars > out[j].Stars })
	return out
}

// loginNote is what is said when GitHub will not search inside files for a user who is not logged in.
const loginNote = "GitHub only lets a logged in user search inside files, which this needs. Log in to GitHub (Settings, under Sync) and look again."

// limitNote is what is said when GitHub's small quota for searching inside files is used up.
const limitNote = "GitHub's limit for searching inside files is used up for the moment. Look again in a minute."

// isLimited reports whether GitHub refused because too much was asked, which it answers with the
// same status as a missing permission.
func isLimited(err error) bool {
	var ae *github.APIError
	return errors.As(err, &ae) && ae.Limited
}

// moduleHits asks for what needs each of the folders. The bool says that nothing was left out; the note
// says what could not be searched. It is an error only when no folder could be searched at all.
func (s *Service) moduleHits(ctx context.Context, sr *search.Searcher, folders []string, q search.Query) ([]search.Hit, bool, string, error) {
	var hits []search.Hit
	whole, worked := true, 0
	var firstErr error
	for _, f := range moduleFolderList(folders) {
		got, ok, err := sr.FindModules(ctx, f, q)
		if err != nil {
			firstErr, whole = cmpErr(firstErr, err), false
			continue
		}
		worked++
		hits, whole = append(hits, got...), whole && ok
	}
	switch {
	case worked == 0 && isLimited(firstErr):
		return nil, false, limitNote, nil
	case worked == 0 && (isStatus(firstErr, http.StatusUnauthorized) || isStatus(firstErr, http.StatusForbidden)):
		return nil, false, loginNote, nil
	case worked == 0 && firstErr != nil:
		return nil, false, "", firstErr
	case firstErr != nil:
		return hits, whole, "Not every folder could be searched: " + firstLine(firstErr), nil
	}
	return hits, whole, "", nil
}

// moduleFolderList are the folders to ask for: the ones with the shortest names, which are the
// core of a suite (BigWigs, DBM-Core) rather than its parts.
func moduleFolderList(folders []string) []string {
	list := append([]string(nil), folders...)
	sort.SliceStable(list, func(i, j int) bool { return len(list[i]) < len(list[j]) })
	return list[:min(len(list), moduleFolders)]
}
