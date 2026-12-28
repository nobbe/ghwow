package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"ghwow/internal/cache"
	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/install"
	"ghwow/internal/lock"
	"ghwow/internal/search"
	"ghwow/internal/state"
)

// Found is one result of a search, with what the window shows beside it.
type Found struct {
	search.Info
	Installed bool // already on the prefix's list
	Starred   bool // the user has starred the repository
}

// starPages is how many pages of 100 starred repositories are read to mark the results.
const starPages = 5

// errNoFinder is what a search or a star says in a program that has no GitHub search.
var errNoFinder = errors.New("searching is not available in this program")

// clientRef finds a client of the config by its key.
func (s *Service) clientRef(root *config.Root, key string) (config.ClientRef, error) {
	refs, err := root.Clients(config.Selector{})
	if err != nil {
		return config.ClientRef{}, err
	}
	for _, r := range refs {
		if r.Key() == key {
			return r, nil
		}
	}
	return config.ClientRef{}, fmt.Errorf("no client %q in the config", key)
}

// Search looks for addons on GitHub for a client. Only what has something for the client is
// returned; hidden says how many results had not.
func (s *Service) Search(ctx context.Context, key, terms string, fresh bool) (found []Found, hidden int, err error) {
	if s.Finder == nil {
		return nil, 0, errNoFinder
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return nil, 0, err
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return nil, 0, err
	}
	v := client.Resolve(ref)
	if v.Err != nil {
		return nil, 0, v.Err
	}
	sr := &search.Searcher{Src: s.Finder}
	if s.Paths.Cache != "" {
		sr.Cache = &cache.Store{Dir: s.Paths.Cache}
	}
	infos, err := sr.Run(ctx, search.Query{Terms: terms, Limit: 30, Flavor: v.Flavor, Interface: v.Interface, Fresh: fresh}, nil)
	if err != nil {
		return nil, 0, err
	}
	search.SortByStars(infos)
	starred := s.starredSet(ctx)
	for _, i := range infos {
		if !i.Compat {
			hidden++
			continue
		}
		f := Found{Info: i, Starred: starred[strings.ToLower(i.Repo)]}
		for _, a := range ref.Prefix.Addons {
			f.Installed = f.Installed || strings.EqualFold(a.Repo, i.Repo)
		}
		found = append(found, f)
	}
	return found, hidden, nil
}

// starredSet is what the user has starred; nothing if that cannot be read.
func (s *Service) starredSet(ctx context.Context) map[string]bool {
	if s.Starring == nil {
		return nil
	}
	set, err := s.Starring.Starred(ctx, starPages)
	if err != nil {
		return nil
	}
	return set
}

// AddFound installs what a search found in a client and puts it on the prefix's list.
func (s *Service) AddFound(ctx context.Context, key string, info search.Info) error {
	unlock, err := lock.Take(ctx, filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return err
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return err
	}
	for _, a := range ref.Prefix.Addons {
		if strings.EqualFold(a.Repo, info.Repo) {
			return fmt.Errorf("%s is already added", info.Repo)
		}
	}
	entry, err := info.Entry()
	if err != nil {
		return err
	}
	v := client.Resolve(ref)
	if v.Err != nil {
		return v.Err
	}
	sess, err := install.OpenSession(state.New(s.Paths.State), key)
	if err != nil {
		return err
	}
	if _, err := install.New(s.Source).Install(ctx, sess, entry, install.Target{AddonsDir: v.AddonsDir, Interface: v.Interface, Flavor: v.Flavor}, false); err != nil {
		return err
	}
	ref.Prefix.Addons = append(ref.Prefix.Addons, entry)
	return config.Save(s.Paths.Config, root)
}

// SetStar stars a repository for the user, or takes the star away. It is done only when the user
// asks for it, as a star shows on their GitHub profile.
func (s *Service) SetStar(ctx context.Context, repo string, on bool) error {
	if s.Starring == nil {
		return errNoFinder
	}
	if on {
		return s.Starring.Star(ctx, repo)
	}
	return s.Starring.Unstar(ctx, repo)
}
