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

// Name is what to call the addon: its title, else its repository.
func (f Found) Name() string {
	if f.Title != "" {
		return f.Title
	}
	return f.Repo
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

// PageSize is how many repositories one page of a search looks into.
const PageSize = 30

// Results is a page of a search. Hidden is how many of its repositories had nothing for the client;
// More says that asking for the next page (the offset after this one) can give more.
type Results struct {
	Found  []Found
	Hidden int
	More   bool
}

// Search looks for addons on GitHub for a client, the most starred first: the limit repositories
// after the first offset ones. Only what has something for the client is returned.
func (s *Service) Search(ctx context.Context, key, terms string, offset, limit int, fresh bool) (Results, error) {
	if s.Finder == nil {
		return Results{}, errNoFinder
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return Results{}, err
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return Results{}, err
	}
	v := client.Resolve(ref)
	if v.Err != nil {
		return Results{}, v.Err
	}
	sr := &search.Searcher{Src: s.Finder}
	if s.Paths.Cache != "" {
		sr.Cache = &cache.Store{Dir: s.Paths.Cache}
	}
	page, err := sr.RunPage(ctx, search.Query{Terms: terms, Limit: limit, Offset: offset, Flavor: v.Flavor, Interface: v.Interface, Fresh: fresh}, nil)
	if err != nil {
		return Results{}, err
	}
	search.SortByStars(page.Infos)
	starred := s.starredSet(ctx)
	res := Results{More: page.More}
	for _, i := range page.Infos {
		if !i.Compat {
			res.Hidden++
			continue
		}
		f := Found{Info: i, Starred: starred[strings.ToLower(i.Repo)]}
		for _, a := range ref.Prefix.Addons {
			f.Installed = f.Installed || strings.EqualFold(a.Repo, i.Repo)
		}
		res.Found = append(res.Found, f)
	}
	return res, nil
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
func (s *Service) AddFound(ctx context.Context, key string, info search.Info, approved []string) error {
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
	if _, err := install.New(s.Source).Install(ctx, sess, entry, install.Target{AddonsDir: v.AddonsDir, Interface: v.Interface, Flavor: v.Flavor, Approved: approved}, false); err != nil {
		return err
	}
	ref.Prefix.Addons = append(ref.Prefix.Addons, entry)
	return config.Save(s.Paths.Config, root)
}

// Lookup looks into one repository for a client, as a search result would, to add it. It is an
// error if the repository is not there or has nothing for the client.
func (s *Service) Lookup(ctx context.Context, key, repo string) (Found, error) {
	if s.Finder == nil {
		return Found{}, errNoFinder
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return Found{}, err
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return Found{}, err
	}
	v := client.Resolve(ref)
	if v.Err != nil {
		return Found{}, v.Err
	}
	r, err := s.Finder.GetRepo(ctx, repo)
	if err != nil {
		return Found{}, fmt.Errorf("%s: %w", repo, err)
	}
	sr := &search.Searcher{Src: s.Finder}
	if s.Paths.Cache != "" {
		sr.Cache = &cache.Store{Dir: s.Paths.Cache}
	}
	info := sr.Inspect(ctx, search.Hit{Repo: r}, search.Query{Flavor: v.Flavor, Interface: v.Interface})
	switch {
	case info.Error != "":
		return Found{}, fmt.Errorf("%s: %s", repo, info.Error)
	case !info.Compat:
		return Found{}, fmt.Errorf("%s has no addon for this client (%s)", repo, v.Flavor)
	}
	f := Found{Info: info, Starred: s.starredSet(ctx)[strings.ToLower(info.Repo)]}
	for _, a := range ref.Prefix.Addons {
		f.Installed = f.Installed || strings.EqualFold(a.Repo, info.Repo)
	}
	return f, nil
}

// ConflictError says an install would replace folders that ghwow did not put there.
type ConflictError = install.ConflictError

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

// Remove takes an addon off the addon list of the client's prefix and uninstalls it from every
// client of the prefix, as `ghwow remove --all` does: the list is shared by them all. The
// addons' saved settings are not touched.
func (s *Service) Remove(ctx context.Context, key, repo string) error {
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
	p := ref.Prefix
	i, err := p.FindAddon(repo)
	if err != nil {
		return err
	}
	repo = p.Addons[i].Repo
	for _, cl := range p.Clients {
		cref := config.ClientRef{Prefix: p, Client: cl}
		sess, err := install.OpenSession(state.New(s.Paths.State), cref.Key())
		if err != nil {
			return err
		}
		if err := sess.Remove(config.ExpandUser(cl.AddonsDir), repo); err != nil {
			return fmt.Errorf("%s: %w", cref.Key(), err)
		}
	}
	p.RemoveAddon(i)
	return config.Save(s.Paths.Config, root)
}

// RemoveLocal deletes an addon folder of the client that is not from GitHub (so ghwow has nothing to
// fetch it from again). Only this client's folder goes: the other clients have folders of their
// own, and the addon is on no list. Saved settings are kept.
func (s *Service) RemoveLocal(ctx context.Context, key, folder string) error {
	unlock, err := lock.Take(ctx, filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return err
	}
	defer unlock()
	t, err := s.target(key)
	if err != nil {
		return err
	}
	return install.RemoveLocal(t.view.AddonsDir, folder, installedFolders(t.sess))
}

func installedFolders(sess *install.Session) []string {
	var out []string
	for _, e := range sess.Entries() {
		out = append(out, e.Folders...)
	}
	return out
}
