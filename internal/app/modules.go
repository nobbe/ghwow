package app

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"

	"ghwow/internal/cache"
	"ghwow/internal/client"
	"ghwow/internal/config"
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

// Modules looks on GitHub for the addons that need an installed addon: the boss modules of BigWigs,
// the plugins of an addon. It finds them by the .toc files that list one of its folders as a
// dependency (see search.FindModules). It only finds; adding one goes through AddFound.
func (s *Service) Modules(ctx context.Context, key string, r Row) (ModulesResult, error) {
	if r.Local || len(r.Folders) == 0 {
		return ModulesResult{}, errors.New("only an addon from GitHub with installed folders is looked into")
	}
	if s.Finder == nil {
		return ModulesResult{}, errNoFinder
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return ModulesResult{}, err
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return ModulesResult{}, err
	}
	v := client.Resolve(ref)
	if v.Err != nil {
		return ModulesResult{}, v.Err
	}
	sr := &search.Searcher{Src: s.Finder}
	if s.Paths.Cache != "" {
		sr.Cache = &cache.Store{Dir: s.Paths.Cache}
	}
	q := search.Query{Flavor: v.Flavor, Interface: v.Interface}
	hits, whole, note, err := s.moduleHits(ctx, sr, r.Folders, q)
	if err != nil || note == loginNote {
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
